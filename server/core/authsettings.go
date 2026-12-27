package core

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Sign-in methods are configured in Administration > Sign-in and stored as
// one JSON document in the settings table. Secrets (LDAP bind password, OIDC
// client secrets) are encrypted with a key derived from INTERNAL_KEY and are
// never sent back to the browser: the API returns "<field>_set" instead.

// AuthSettings is every sign-in method's configuration.
type AuthSettings struct {
	Password PasswordMethod `json:"password"`
	LDAP     LDAPMethod     `json:"ldap"`
	SAML     SAMLMethod     `json:"saml"`
	OIDC     []OIDCProvider `json:"oidc"`
}

type PasswordMethod struct {
	Enabled bool `json:"enabled"`
}

type LDAPMethod struct {
	Enabled            bool     `json:"enabled"`
	Label              string   `json:"label"` // tab title on the sign-in page, e.g. "Exempelstad account"
	URL                string   `json:"url"`   // ldap://host:389 or ldaps://host:636
	StartTLS           bool     `json:"start_tls"`
	InsecureSkipVerify bool     `json:"insecure_skip_verify"`
	CACert             string   `json:"ca_cert"` // PEM, for a private CA
	BindDN             string   `json:"bind_dn"`
	BindPassword       string   `json:"bind_password,omitempty"`
	BindPasswordSet    bool     `json:"bind_password_set"`
	BaseDN             string   `json:"base_dn"`
	UserFilter         string   `json:"user_filter"`   // {username} is replaced, escaped
	UsernameAttr       string   `json:"username_attr"` // matched against the account's username
	NameAttr           string   `json:"name_attr"`
	EmailAttr          string   `json:"email_attr"`
	GroupAttr          string   `json:"group_attr"`    // on the user, e.g. memberOf; empty: not used
	GroupBaseDN        string   `json:"group_base_dn"` // group search; empty: not used
	GroupFilter        string   `json:"group_filter"`  // {dn} and {username} are replaced, escaped
	GroupNameAttr      string   `json:"group_name_attr"`
	Sync               LDAPSync `json:"sync"`
}

// LDAPSync creates and maintains accounts from the directory (ldapsync.go).
type LDAPSync struct {
	Enabled      bool     `json:"enabled"`
	Interval     int      `json:"interval_minutes"`
	Mode         string   `json:"mode"`        // "ous": every user under UserOUs; "groups": members of UserGroups
	UserOUs      []string `json:"user_ous"`    // base DNs
	UserGroups   []string `json:"user_groups"` // group DNs
	LoginMethods []string `json:"login_methods"`
	// A synced account the directory no longer has: "none", "disable" or
	// "delete", MissingDays after the first sync that missed it.
	MissingAction string `json:"missing_action"`
	MissingDays   int    `json:"missing_days"`
}

type SAMLMethod struct {
	Enabled      bool   `json:"enabled"`
	Label        string `json:"label"`
	MetadataURL  string `json:"metadata_url"`
	MetadataXML  string `json:"metadata_xml"`
	EntityID     string `json:"entity_id"` // empty: <PUBLIC_URL>/saml/metadata
	NameIDFormat string `json:"nameid_format"`
	AttrEmail    string `json:"attr_email"` // comma separated attribute names
	AttrName     string `json:"attr_name"`
	AttrGroups   string `json:"attr_groups"`
	// Accounts are matched by MatchAttribute ("email" or "username") against
	// the MatchClaim attribute; empty means the e-mail attributes above
	// (email) or the NameID (username).
	MatchAttribute string `json:"match_attribute"`
	MatchClaim     string `json:"match_claim"`
}

// OIDCProvider is one OpenID Connect sign-in button. The Next.js console
// runs the flow (next-auth); type "entra" also reads groups from Microsoft Graph.
type OIDCProvider struct {
	ID              string `json:"id"` // also next-auth's provider ID: /api/auth/callback/<id>
	Type            string `json:"type"`
	Name            string `json:"name"`
	Enabled         bool   `json:"enabled"`
	Issuer          string `json:"issuer"`
	TenantID        string `json:"tenant_id"`
	ClientID        string `json:"client_id"`
	ClientSecret    string `json:"client_secret,omitempty"`
	ClientSecretSet bool   `json:"client_secret_set"`
	Scopes          string `json:"scopes"`
	GroupsClaim     string `json:"groups_claim"`
	MatchAttribute  string `json:"match_attribute"` // "email" or "username"
	MatchClaim      string `json:"match_claim"`     // the token claim matched against it
}

func defaultAuthSettings() AuthSettings {
	return AuthSettings{
		Password: PasswordMethod{Enabled: true},
		LDAP: LDAPMethod{
			UserFilter: "(&(objectClass=person)(|(uid={username})(sAMAccountName={username})))",
			NameAttr:   "displayName", EmailAttr: "mail", GroupAttr: "memberOf",
			GroupFilter:   "(|(&(objectClass=groupOfNames)(member={dn}))(&(objectClass=groupOfUniqueNames)(uniqueMember={dn}))(&(objectClass=posixGroup)(memberUid={username})))",
			GroupNameAttr: "cn", UsernameAttr: "uid",
			Sync: LDAPSync{Interval: 60, Mode: "ous", UserOUs: []string{}, UserGroups: []string{}, LoginMethods: []string{methodLDAP},
				MissingAction: missingDisable},
		},
		SAML: SAMLMethod{
			NameIDFormat:   "urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified",
			AttrEmail:      "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress,email,mail,http://schemas.xmlsoap.org/ws/2005/05/identity/claims/upn",
			AttrName:       "http://schemas.microsoft.com/identity/claims/displayname,displayName,http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name,cn,name",
			AttrGroups:     "http://schemas.microsoft.com/ws/2008/06/identity/claims/groups,http://schemas.xmlsoap.org/claims/Group,http://schemas.microsoft.com/ws/2008/06/identity/claims/role,groups,memberOf",
			MatchAttribute: "email",
		},
		OIDC: []OIDCProvider{},
	}
}

// external reports whether any method other than local accounts is enabled.
func (s AuthSettings) external() bool {
	if s.LDAP.Enabled || s.SAML.Enabled {
		return true
	}
	for _, p := range s.OIDC {
		if p.Enabled {
			return true
		}
	}
	return false
}

// ---- storage -------------------------------------------------------------------

const settingsKey = "auth"

func (db *DB) loadAuthSettings(ctx context.Context, key []byte) (AuthSettings, error) {
	s := defaultAuthSettings()
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, settingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return defaultAuthSettings(), fmt.Errorf("stored sign-in settings: %w", err)
	}
	if s.LDAP.BindPassword, err = decryptSecret(key, s.LDAP.BindPassword); err != nil {
		return s, err
	}
	for i := range s.OIDC {
		if s.OIDC[i].ClientSecret, err = decryptSecret(key, s.OIDC[i].ClientSecret); err != nil {
			return s, err
		}
	}
	return s, nil
}

func (db *DB) saveAuthSettings(ctx context.Context, key []byte, s AuthSettings) error {
	var err error
	if s.LDAP.BindPassword, err = encryptSecret(key, s.LDAP.BindPassword); err != nil {
		return err
	}
	oidc := make([]OIDCProvider, len(s.OIDC))
	copy(oidc, s.OIDC)
	for i := range oidc {
		if oidc[i].ClientSecret, err = encryptSecret(key, oidc[i].ClientSecret); err != nil {
			return err
		}
	}
	s.OIDC = oidc
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO settings (name, value, updated_at) VALUES (?,?,UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE value=VALUES(value), updated_at=VALUES(updated_at)`, settingsKey, string(raw))
	return err
}

func settingsKeyFrom(internalKey string) []byte {
	k := sha256.Sum256([]byte("hoppa-settings:" + internalKey))
	return k[:]
}

func encryptSecret(key []byte, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return "enc:" + base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil)), nil
}

var errSecretKey = errors.New("a stored secret cannot be decrypted: INTERNAL_KEY changed since it was saved; enter the secret again")

func decryptSecret(key []byte, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, "enc:"))
	if err != nil || !strings.HasPrefix(stored, "enc:") {
		return "", errSecretKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errSecretKey
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return "", errSecretKey
	}
	return string(plain), nil
}

// ---- cache ---------------------------------------------------------------------

// settingsCache re-reads the database every few seconds, so a change made on
// another server (cluster) applies here too.
type settingsCache struct {
	mu      sync.Mutex
	value   AuthSettings
	loaded  time.Time
	version int // bumped on every change seen, so dependants (SAML) rebuild
	raw     string
}

const settingsTTL = 10 * time.Second

// settings returns the current sign-in settings (with secrets).
func (a *Auth) settings(ctx context.Context) AuthSettings {
	a.cache.mu.Lock()
	defer a.cache.mu.Unlock()
	if time.Since(a.cache.loaded) < settingsTTL {
		return a.cache.value
	}
	s, err := a.db.loadAuthSettings(ctx, a.key)
	if err != nil {
		log.Printf("sign-in settings: %v", err)
	}
	if raw, _ := json.Marshal(s); string(raw) != a.cache.raw {
		a.cache.raw = string(raw)
		a.cache.version++
	}
	a.cache.value, a.cache.loaded = s, time.Now()
	return s
}

func (a *Auth) invalidateSettings() {
	a.cache.mu.Lock()
	a.cache.loaded = time.Time{}
	a.cache.mu.Unlock()
}

// ---- API -----------------------------------------------------------------------

// masked is the settings as the administration page sees them: secrets removed.
func masked(s AuthSettings) AuthSettings {
	s.LDAP.BindPasswordSet, s.LDAP.BindPassword = s.LDAP.BindPassword != "", ""
	oidc := make([]OIDCProvider, len(s.OIDC))
	for i, p := range s.OIDC {
		p.ClientSecretSet, p.ClientSecret = p.ClientSecret != "", ""
		oidc[i] = p
	}
	s.OIDC = oidc
	return s
}

// HandleGetAuthSettings returns the configuration with secrets masked, plus
// what an administrator needs to register this service at an IdP.
func (a *Auth) HandleGetAuthSettings(w http.ResponseWriter, r *http.Request) {
	s := a.settings(r.Context())
	base := a.cfg.PublicURL.String()
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": masked(s),
		"saml": map[string]string{
			"entity_id": a.samlEntityID(s.SAML), "acs_url": base + "/saml/acs", "metadata_url": base + "/saml/metadata",
			"certificate": a.SPCertificatePEM(),
		},
		"oidc_callback": base + "/api/auth/callback/",
		"ldap_sync":     syncStatusOrNil(a.db.syncStatus(r.Context())),
	})
}

var providerIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)

// HandleSaveAuthSettings replaces the configuration. An empty secret keeps
// the stored one; providers are matched by ID.
func (a *Auth) HandleSaveAuthSettings(w http.ResponseWriter, r *http.Request) {
	var in AuthSettings
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	cur := a.settings(r.Context())
	if in.LDAP.BindPassword == "" {
		in.LDAP.BindPassword = cur.LDAP.BindPassword
	}
	seen := map[string]bool{}
	for i := range in.OIDC {
		p := &in.OIDC[i]
		p.ID = strings.ToLower(strings.TrimSpace(p.ID))
		if p.ID == "" {
			p.ID = slug(p.Name)
		}
		if !providerIDRe.MatchString(p.ID) || seen[p.ID] {
			writeError(w, http.StatusBadRequest, tr(r, "authSettings.badProviderID", "id", p.ID))
			return
		}
		seen[p.ID] = true
		if p.Type != "entra" {
			p.Type = "oidc"
		}
		p.MatchAttribute, p.MatchClaim = matchAttribute(p.MatchAttribute), strings.TrimSpace(p.MatchClaim)
		if p.MatchClaim == "" {
			p.MatchClaim = defaultOIDCClaim(p.MatchAttribute)
		}
		if p.ClientSecret == "" {
			for _, old := range cur.OIDC {
				if old.ID == p.ID {
					p.ClientSecret = old.ClientSecret
				}
			}
		}
		if p.Enabled && (p.ClientID == "" || p.ClientSecret == "" || (p.Type == "oidc" && !validURL(p.Issuer)) || (p.Type == "entra" && p.TenantID == "")) {
			writeError(w, http.StatusBadRequest, tr(r, "authSettings.providerIncomplete", "name", p.Name))
			return
		}
	}
	in.SAML.MatchAttribute, in.SAML.MatchClaim = matchAttribute(in.SAML.MatchAttribute), strings.TrimSpace(in.SAML.MatchClaim)
	if in.LDAP.UsernameAttr = strings.TrimSpace(in.LDAP.UsernameAttr); in.LDAP.UsernameAttr == "" {
		in.LDAP.UsernameAttr = "uid"
	}
	if !normaliseSync(&in.LDAP.Sync) {
		writeError(w, http.StatusBadRequest, tr(r, "authSettings.syncIncomplete"))
		return
	}
	if in.LDAP.Enabled && (in.LDAP.URL == "" || in.LDAP.BaseDN == "" || !strings.Contains(in.LDAP.UserFilter, "{username}")) {
		writeError(w, http.StatusBadRequest, tr(r, "authSettings.ldapIncomplete"))
		return
	}
	if in.SAML.Enabled && in.SAML.MetadataURL == "" && strings.TrimSpace(in.SAML.MetadataXML) == "" {
		writeError(w, http.StatusBadRequest, tr(r, "authSettings.samlIncomplete"))
		return
	}
	if !in.Password.Enabled && !in.external() {
		writeError(w, http.StatusBadRequest, tr(r, "authSettings.noMethod"))
		return
	}
	if err := a.db.saveAuthSettings(r.Context(), a.key, in); err != nil {
		writeError(w, http.StatusInternalServerError, tr(r, "request.internal"))
		log.Printf("save sign-in settings: %v", err)
		return
	}
	a.invalidateSettings()
	log.Printf("sign-in settings changed by %s", UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusOK, masked(a.settings(r.Context())))
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func slug(name string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) < 2 {
		s = "oidc-" + randHex(3)
	}
	if len(s) > 31 {
		s = s[:31]
	}
	return s
}

// HandleMethods tells the sign-in page which methods to offer.
func (a *Auth) HandleMethods(w http.ResponseWriter, r *http.Request) {
	s := a.settings(r.Context())
	type button struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Type string `json:"type"`
	}
	oidc := []button{}
	for _, p := range s.OIDC {
		if p.Enabled {
			oidc = append(oidc, button{p.ID, p.Name, p.Type})
		}
	}
	setup, _ := a.db.setupAccountExists(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"password": s.Password.Enabled || setup,
		"ldap":     map[string]any{"enabled": s.LDAP.Enabled, "label": s.LDAP.Label},
		"saml":     map[string]any{"enabled": s.SAML.Enabled, "label": s.SAML.Label},
		"oidc":     oidc,
		"setup":    setup,
	})
}

// HandleInternalOIDC gives the Next.js console the enabled OIDC providers,
// with secrets, so next-auth can run them. INTERNAL_KEY only.
func (a *Auth) HandleInternalOIDC(w http.ResponseWriter, r *http.Request) {
	if !constantTimeEqual(r.Header.Get("X-Internal-Key"), a.cfg.InternalKey) {
		writeError(w, http.StatusUnauthorized, "invalid internal key")
		return
	}
	out := []OIDCProvider{}
	for _, p := range a.settings(r.Context()).OIDC {
		if p.Enabled {
			out = append(out, p)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func matchAttribute(a string) string {
	if a == "username" {
		return a
	}
	return "email"
}

func defaultOIDCClaim(attr string) string {
	if attr == "username" {
		return "preferred_username"
	}
	return "email"
}

func syncStatusOrNil(st *SyncStatus, err error) *SyncStatus {
	if err != nil {
		log.Printf("LDAP sync status: %v", err)
		return nil
	}
	return st
}
