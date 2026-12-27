package core

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	dsig "github.com/russellhaering/goxmldsig"
)

// SAML is configured in Administration > Sign-in. The service provider is
// built from those settings when first needed and rebuilt when they change
// (on any server of a cluster). The SP signing certificate is generated once
// in DATA_DIR; IdPs only need its public part, published in /saml/metadata.

type samlState struct {
	mu      sync.Mutex
	mw      *samlsp.Middleware
	version int
	err     error
	failed  time.Time
}

func (a *Auth) samlEntityID(s SAMLMethod) string {
	if s.EntityID != "" {
		return s.EntityID
	}
	return a.cfg.PublicURL.String() + "/saml/metadata"
}

// samlMiddleware returns the service provider for the current settings, or
// nil when SAML is off or the IdP metadata cannot be loaded.
func (a *Auth) samlMiddleware(ctx context.Context) *samlsp.Middleware {
	s := a.settings(ctx)
	if !s.SAML.Enabled {
		return nil
	}
	a.cache.mu.Lock()
	version := a.cache.version
	a.cache.mu.Unlock()

	a.samlState.mu.Lock()
	defer a.samlState.mu.Unlock()
	st := &a.samlState
	if st.mw != nil && st.version == version {
		return st.mw
	}
	if st.err != nil && st.version == version && time.Since(st.failed) < time.Minute {
		return nil // do not fetch a broken metadata URL on every request
	}
	mw, err := a.buildSAML(ctx, s.SAML)
	st.version = version
	if err != nil {
		st.mw, st.err, st.failed = nil, err, time.Now()
		log.Printf("SAML: %v", err)
		return nil
	}
	st.mw, st.err = mw, nil
	return mw
}

func (a *Auth) buildSAML(ctx context.Context, s SAMLMethod) (*samlsp.Middleware, error) {
	keyPair, err := loadOrCreateSPCert(a.cfg)
	if err != nil {
		return nil, fmt.Errorf("SP certificate: %w", err)
	}
	key, ok := keyPair.PrivateKey.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("SP key must be an RSA key")
	}
	md, err := loadIDPMetadata(ctx, s)
	if err != nil {
		return nil, err
	}
	opts := samlsp.Options{
		EntityID:          a.samlEntityID(s),
		URL:               *a.cfg.PublicURL,
		Key:               key,
		Certificate:       keyPair.Leaf,
		IDPMetadata:       md,
		AllowIDPInitiated: true,
		SignRequest:       true,
	}
	if a.cfg.SecureCookies() {
		// The IdP POSTs the response cross-site, so the request tracking
		// cookie has to be SameSite=None to be sent along.
		opts.CookieSameSite = http.SameSiteNoneMode
	}
	m, err := samlsp.New(opts)
	if err != nil {
		return nil, err
	}
	if s.NameIDFormat != "" {
		m.ServiceProvider.AuthnNameIDFormat = saml.NameIDFormat(s.NameIDFormat)
	}
	m.ServiceProvider.SignatureMethod = dsig.RSASHA256SignatureMethod // library default is SHA-1
	m.Session = samlSessions{a}
	m.OnError = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("SAML login failed from %s: %v", clientIP(r, a.cfg.TrustProxy), describeSAMLError(err))
		http.Redirect(w, r, "/login?error="+loginErrorCode(err), http.StatusFound)
	}
	log.Printf("SAML SP ready: entity ID %s, ACS %s", opts.EntityID, m.ServiceProvider.AcsURL.String())
	return m, nil
}

func describeSAMLError(err error) string {
	var ie *saml.InvalidResponseError
	if errors.As(err, &ie) {
		return fmt.Sprintf("%v (%v)", ie.PrivateErr, ie)
	}
	return err.Error()
}

func loadIDPMetadata(ctx context.Context, s SAMLMethod) (*saml.EntityDescriptor, error) {
	if strings.TrimSpace(s.MetadataXML) != "" {
		md, err := samlsp.ParseMetadata([]byte(s.MetadataXML))
		if err != nil {
			return nil, fmt.Errorf("IdP metadata: %w", err)
		}
		return md, nil
	}
	u, err := url.Parse(s.MetadataURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("IdP metadata URL %q is not valid", s.MetadataURL)
	}
	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	md, err := samlsp.FetchMetadata(fctx, http.DefaultClient, *u)
	if err != nil {
		return nil, fmt.Errorf("fetch IdP metadata: %w", err)
	}
	return md, nil
}

func spCertPaths(cfg *Config) (string, string) {
	return filepath.Join(cfg.DataDir, "saml-sp.crt"), filepath.Join(cfg.DataDir, "saml-sp.key")
}

// loadOrCreateSPCert loads the SP signing certificate, generating a
// self-signed one the first time.
func loadOrCreateSPCert(cfg *Config) (tls.Certificate, error) {
	certFile, keyFile := spCertPaths(cfg)
	if _, err := os.Stat(certFile); errors.Is(err, os.ErrNotExist) {
		log.Printf("generating self-signed SAML SP certificate in %s", certFile)
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return tls.Certificate{}, err
		}
		serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
		tmpl := &x509.Certificate{
			SerialNumber:          serial,
			Subject:               pkix.Name{CommonName: cfg.PublicURL.Hostname(), Organization: []string{"Hoppa"}},
			NotBefore:             time.Now().Add(-time.Hour),
			NotAfter:              time.Now().AddDate(10, 0, 0),
			KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
			BasicConstraintsValid: true,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			return tls.Certificate{}, err
		}
		if err := os.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
			return tls.Certificate{}, err
		}
		if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600); err != nil {
			return tls.Certificate{}, err
		}
		if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
			return tls.Certificate{}, err
		}
	}
	kp, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return kp, err
	}
	kp.Leaf, err = x509.ParseCertificate(kp.Certificate[0])
	return kp, err
}

// ServeSAML handles /saml/* (metadata, ACS) while SAML is on.
func (a *Auth) ServeSAML(w http.ResponseWriter, r *http.Request) {
	m := a.samlMiddleware(r.Context())
	if m == nil && r.Method == http.MethodGet && r.URL.Path == "/saml/metadata" {
		a.serveSPMetadata(w, r)
		return
	}
	if m == nil {
		http.NotFound(w, r)
		return
	}
	m.ServeHTTP(w, r)
}

// serveSPMetadata publishes the SP metadata while SAML is off or the IdP
// metadata is missing: the IdP needs it (e.g. uploaded to Entra ID) before it
// hands out its own metadata. Same values as buildSAML.
func (a *Auth) serveSPMetadata(w http.ResponseWriter, r *http.Request) {
	keyPair, err := loadOrCreateSPCert(a.cfg)
	if err != nil {
		log.Printf("SAML SP certificate: %v", err)
		http.Error(w, "SP certificate unavailable", http.StatusInternalServerError)
		return
	}
	key, ok := keyPair.PrivateKey.(*rsa.PrivateKey)
	if !ok {
		http.Error(w, "SP key must be an RSA key", http.StatusInternalServerError)
		return
	}
	s := a.settings(r.Context()).SAML
	sp := samlsp.DefaultServiceProvider(samlsp.Options{
		EntityID:    a.samlEntityID(s),
		URL:         *a.cfg.PublicURL,
		Key:         key,
		Certificate: keyPair.Leaf,
		SignRequest: true,
	})
	if s.NameIDFormat != "" {
		sp.AuthnNameIDFormat = saml.NameIDFormat(s.NameIDFormat)
	}
	sp.SignatureMethod = dsig.RSASHA256SignatureMethod
	buf, err := xml.MarshalIndent(sp.Metadata(), "", "  ")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	_, _ = w.Write(buf)
}

// HandleSAMLLogin starts the SAML flow. The IdP round trip ends with this
// URL being requested again, now with a session, which goes to the console.
func (a *Auth) HandleSAMLLogin(w http.ResponseWriter, r *http.Request) {
	if a.userFromRequest(r) != nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	m := a.samlMiddleware(r.Context())
	if m == nil {
		http.Redirect(w, r, "/login?error=failed", http.StatusFound)
		return
	}
	m.HandleStartAuthFlow(w, r)
}

// HandleTestSAML loads the IdP metadata from the posted settings and
// reports what it found (administration page).
func (a *Auth) HandleTestSAML(w http.ResponseWriter, r *http.Request) {
	var s SAMLMethod
	if err := readJSON(r, &s); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	md, err := loadIDPMetadata(r.Context(), s)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var sso []string
	certs := 0
	for _, d := range md.IDPSSODescriptors {
		for _, s := range d.SingleSignOnServices {
			sso = append(sso, s.Location)
		}
		certs += len(d.KeyDescriptors)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": len(sso) > 0, "entity_id": md.EntityID, "sso_urls": sso, "certificates": certs})
}

// SPCertificatePEM is the public SP certificate, for IdPs set up by hand.
func (a *Auth) SPCertificatePEM() string {
	kp, err := loadOrCreateSPCert(a.cfg)
	if err != nil || kp.Leaf == nil {
		return ""
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kp.Leaf.Raw}))
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// samlSessions plugs our database-backed sessions into samlsp. The default
// JWT cookie would overflow with large group claims (e.g. Entra ID).
type samlSessions struct{ a *Auth }

func (s samlSessions) CreateSession(w http.ResponseWriter, r *http.Request, assertion *saml.Assertion) error {
	cfg := s.a.settings(r.Context()).SAML
	if assertion.Subject == nil || assertion.Subject.NameID == nil || assertion.Subject.NameID.Value == "" {
		return errors.New("assertion has no NameID")
	}
	attrs := map[string][]string{}
	for _, st := range assertion.AttributeStatements {
		for _, at := range st.Attributes {
			for _, v := range at.Values {
				for _, k := range []string{at.Name, at.FriendlyName} {
					if k != "" {
						k = strings.ToLower(k)
						attrs[k] = append(attrs[k], v.Value)
					}
				}
			}
		}
	}
	first := func(names []string) string {
		for _, n := range names {
			if v := attrs[strings.ToLower(n)]; len(v) > 0 && v[0] != "" {
				return v[0]
			}
		}
		return ""
	}
	var groups []string
	for _, n := range splitList(cfg.AttrGroups) {
		groups = append(groups, attrs[strings.ToLower(n)]...)
	}
	attr := matchAttribute(cfg.MatchAttribute)
	value := samlMatchValue(cfg, attr, assertion.Subject.NameID.Value, first)
	acc, err := s.a.db.findAccount(r.Context(), attr, value)
	if err != nil {
		return err
	}
	if acc == nil {
		log.Printf("SAML sign-in: no account with %s %q", attr, value)
	}
	u, err := s.a.signIn(r.Context(), acc, methodSAML, "saml", groups, roleSSO)
	if err != nil {
		return err
	}
	return s.a.issueSession(w, r, u)
}

func (s samlSessions) DeleteSession(w http.ResponseWriter, r *http.Request) error {
	s.a.clearSession(w, r)
	return nil
}

func (s samlSessions) GetSession(r *http.Request) (samlsp.Session, error) {
	if u := s.a.userFromRequest(r); u != nil {
		return u, nil
	}
	return nil, samlsp.ErrNoSession
}

// samlMatchValue is the assertion value accounts are matched against: the
// configured attribute, "NameID", or by default the e-mail attributes
// (matching e-mail) or the NameID (matching username).
func samlMatchValue(cfg SAMLMethod, attr, nameID string, first func([]string) string) string {
	claim := strings.TrimSpace(cfg.MatchClaim)
	switch {
	case strings.EqualFold(claim, "nameid"), claim == "" && attr == "username":
		return nameID
	case claim != "":
		return first([]string{claim})
	}
	if v := first(splitList(cfg.AttrEmail)); v != "" {
		return v
	}
	if strings.Contains(nameID, "@") {
		return nameID
	}
	return ""
}
