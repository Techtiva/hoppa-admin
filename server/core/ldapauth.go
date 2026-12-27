package core

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// LDAP sign-in: bind with the service account, find the user with the
// filter, bind as the user to check the password, then read name, e-mail
// and groups (from an attribute such as memberOf and/or a group search).

const ldapTimeout = 10 * time.Second

var errLDAPCredentials = errors.New("wrong username or password")

func ldapConnect(m LDAPMethod) (*ldap.Conn, error) {
	u, err := url.Parse(m.URL)
	if err != nil || (u.Scheme != "ldap" && u.Scheme != "ldaps") || u.Host == "" {
		return nil, fmt.Errorf("URL must be ldap://host:389 or ldaps://host:636")
	}
	tc := &tls.Config{ServerName: u.Hostname(), InsecureSkipVerify: m.InsecureSkipVerify, MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(m.CACert) != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(m.CACert)) {
			return nil, errors.New("the CA certificate is not valid PEM")
		}
		tc.RootCAs = pool
	}
	conn, err := ldap.DialURL(m.URL, ldap.DialWithDialer(&net.Dialer{Timeout: ldapTimeout}), ldap.DialWithTLSConfig(tc))
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(ldapTimeout)
	if m.StartTLS && u.Scheme == "ldap" {
		if err := conn.StartTLS(tc); err != nil {
			conn.Close()
			return nil, fmt.Errorf("StartTLS: %w", err)
		}
	}
	return conn, nil
}

func ldapServiceBind(conn *ldap.Conn, m LDAPMethod) error {
	if m.BindDN == "" {
		return conn.UnauthenticatedBind("")
	}
	return conn.Bind(m.BindDN, m.BindPassword)
}

func replaceFilter(filter string, vars map[string]string) string {
	for k, v := range vars {
		filter = strings.ReplaceAll(filter, "{"+k+"}", ldap.EscapeFilter(v))
	}
	return filter
}

// ldapResult is what a sign-in or a test found.
type ldapResult struct {
	DN       string   `json:"dn"`
	Username string   `json:"username"`
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Groups   []string `json:"groups"`
	UUID     string   `json:"-"`
}

// newLDAPResult reads an entry's attributes (its groups are added by the caller).
func newLDAPResult(e *ldap.Entry, m LDAPMethod) *ldapResult {
	r := &ldapResult{DN: e.DN, Name: e.GetAttributeValue(m.NameAttr), Email: e.GetAttributeValue(m.EmailAttr)}
	// The username attribute may list fallbacks for mixed schemas ("uid,sAMAccountName").
	for _, a := range splitList(m.UsernameAttr) {
		if v := e.GetAttributeValue(a); v != "" {
			r.Username = strings.ToLower(v)
			break
		}
	}
	if v := e.GetAttributeValue("entryUUID"); v != "" {
		r.UUID = v
	} else if raw := e.GetRawAttributeValue("objectGUID"); len(raw) == 16 {
		r.UUID = fmt.Sprintf("%x", raw)
	}
	return r
}

// userAttrs are the attributes read for a directory user.
func userAttrs(m LDAPMethod) []string {
	attrs := append([]string{"entryUUID", "objectGUID", m.NameAttr, m.EmailAttr}, splitList(m.UsernameAttr)...)
	if m.GroupAttr != "" {
		attrs = append(attrs, m.GroupAttr)
	}
	return attrs
}

// ldapFindUser looks the user up (service bind) and returns the entry.
func ldapFindUser(conn *ldap.Conn, m LDAPMethod, username string) (*ldap.Entry, error) {
	res, err := conn.Search(ldap.NewSearchRequest(m.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, int(ldapTimeout.Seconds()), false,
		replaceFilter(m.UserFilter, map[string]string{"username": username}), userAttrs(m), nil))
	if err != nil {
		return nil, fmt.Errorf("user search: %w", err)
	}
	switch len(res.Entries) {
	case 0:
		return nil, errLDAPCredentials
	case 1:
		return res.Entries[0], nil
	}
	return nil, errors.New("the user filter matches more than one entry")
}

// ldapGroups returns group names (and DNs, so roles can use either).
func ldapGroups(conn *ldap.Conn, m LDAPMethod, e *ldap.Entry, username string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(dn string) {
		for _, v := range []string{dn, cnOf(dn)} {
			if v != "" && !seen[strings.ToLower(v)] {
				seen[strings.ToLower(v)] = true
				out = append(out, v)
			}
		}
	}
	if m.GroupAttr != "" {
		for _, dn := range e.GetAttributeValues(m.GroupAttr) {
			add(dn)
		}
	}
	if m.GroupBaseDN != "" && m.GroupFilter != "" {
		nameAttr := m.GroupNameAttr
		if nameAttr == "" {
			nameAttr = "cn"
		}
		res, err := conn.Search(ldap.NewSearchRequest(m.GroupBaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 500, int(ldapTimeout.Seconds()), false,
			replaceFilter(m.GroupFilter, map[string]string{"dn": e.DN, "username": username}), []string{nameAttr}, nil))
		if err != nil {
			return out, fmt.Errorf("group search: %w", err)
		}
		for _, g := range res.Entries {
			add(g.DN)
			if n := g.GetAttributeValue(nameAttr); n != "" && !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				out = append(out, n)
			}
		}
	}
	return out, nil
}

// cnOf returns the first RDN value of a DN ("cn=IT,ou=Groups,..." -> "IT").
func cnOf(dn string) string {
	parsed, err := ldap.ParseDN(dn)
	if err != nil || len(parsed.RDNs) == 0 || len(parsed.RDNs[0].Attributes) == 0 {
		return ""
	}
	return parsed.RDNs[0].Attributes[0].Value
}

// ldapAuthenticate checks the password and reads the user.
func ldapAuthenticate(m LDAPMethod, username, password string) (*ldapResult, error) {
	if password == "" {
		return nil, errLDAPCredentials // an empty password would be an anonymous bind
	}
	conn, err := ldapConnect(m)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := ldapServiceBind(conn, m); err != nil {
		return nil, fmt.Errorf("service account bind: %w", err)
	}
	e, err := ldapFindUser(conn, m, username)
	if err != nil {
		return nil, err
	}
	if err := conn.Bind(e.DN, password); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return nil, errLDAPCredentials
		}
		return nil, fmt.Errorf("user bind: %w", err)
	}
	// Groups are read with the service account; the user may not see them.
	if err := ldapServiceBind(conn, m); err != nil {
		return nil, fmt.Errorf("service account bind: %w", err)
	}
	groups, err := ldapGroups(conn, m, e, username)
	if err != nil {
		return nil, err
	}
	r := newLDAPResult(e, m)
	r.Groups = groups
	if r.Username == "" {
		r.Username = username
	}
	return r, nil
}

// HandleLDAPLogin signs in with a directory account.
func (a *Auth) HandleLDAPLogin(w http.ResponseWriter, r *http.Request) {
	m := a.settings(r.Context()).LDAP
	if !m.Enabled {
		http.NotFound(w, r)
		return
	}
	c, ok := a.readCredentials(w, r)
	if !ok {
		return
	}
	res, err := ldapAuthenticate(m, c.Username, c.Password)
	if errors.Is(err, errLDAPCredentials) {
		a.loginFailed(w, r, c, "LDAP")
		return
	}
	if err != nil {
		log.Printf("LDAP sign-in for %q: %v", c.Username, err)
		writeError(w, http.StatusBadGateway, tr(r, "login.directoryUnavailable"))
		return
	}
	acc, err := a.db.findLDAPAccount(r.Context(), res.UUID, res.DN, res.Username)
	if err == nil && acc == nil {
		log.Printf("LDAP sign-in for %q: no account in Hoppa", res.Username)
	}
	if err == nil && acc != nil && acc.LDAPGUID == "" && res.UUID != "" {
		// Link the account to the directory entry, so a rename keeps it.
		_, err = a.db.ExecContext(r.Context(), `UPDATE users SET ldap_guid=?, ldap_dn=? WHERE id=?`, res.UUID, trunc(res.DN, 512), acc.ID)
	}
	var u *User
	if err == nil {
		u, err = a.signIn(r.Context(), acc, methodLDAP, "ldap", res.Groups, roleLDAP)
	}
	if err == nil {
		err = a.issueSession(w, r, u)
	}
	if err != nil {
		signInError(w, r, err)
		return
	}
	a.loginLimit.Reset("user:" + c.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"setup": false})
}

// ldapTestRequest is the form on the administration page; an empty bind
// password means the stored one.
type ldapTestRequest struct {
	LDAP     LDAPMethod `json:"ldap"`
	Username string     `json:"username"`
	Password string     `json:"password"`
}

type testStep struct {
	Step  string `json:"step"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// HandleTestLDAP checks connection, service bind and base DN; with a
// username (and password) it also runs a full sign-in and shows the role
// the user would get.
func (a *Auth) HandleTestLDAP(w http.ResponseWriter, r *http.Request) {
	var in ldapTestRequest
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	m := in.LDAP
	if m.BindPassword == "" {
		m.BindPassword = a.settings(r.Context()).LDAP.BindPassword
	}
	var steps []testStep
	out := map[string]any{}
	fail := func(step string, err error) {
		steps = append(steps, testStep{Step: step, Error: err.Error()})
		out["ok"], out["steps"] = false, steps
		writeJSON(w, http.StatusOK, out)
	}
	conn, err := ldapConnect(m)
	if err != nil {
		fail("connect", err)
		return
	}
	defer conn.Close()
	steps = append(steps, testStep{Step: "connect", OK: true})
	if err := ldapServiceBind(conn, m); err != nil {
		fail("bind", err)
		return
	}
	steps = append(steps, testStep{Step: "bind", OK: true})
	// A wildcard (deliberately not escaped) counts the users the filter can find.
	res, err := conn.Search(ldap.NewSearchRequest(m.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 1000, 10, false,
		strings.ReplaceAll(m.UserFilter, "{username}", "*"), []string{"dn"}, nil))
	if err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
		fail("search", err)
		return
	}
	steps = append(steps, testStep{Step: "search", OK: true})
	if res != nil {
		out["users_found"] = len(res.Entries)
	}
	if in.Username != "" {
		username := strings.ToLower(strings.TrimSpace(in.Username))
		var found *ldapResult
		if in.Password != "" {
			found, err = ldapAuthenticate(m, username, in.Password)
		} else {
			// Without a password only the lookup is tested.
			var e *ldap.Entry
			if e, err = ldapFindUser(conn, m, username); err == nil {
				var groups []string
				groups, err = ldapGroups(conn, m, e, username)
				found = newLDAPResult(e, m)
				found.Groups = groups
			}
		}
		if errors.Is(err, errLDAPCredentials) {
			err = errors.New(tr(r, "login.wrong"))
		}
		if err != nil {
			fail("user", err)
			return
		}
		steps = append(steps, testStep{Step: "user", OK: true})
		out["user"] = found
		if roles, err := a.rolesForGroups(r, found.Groups); err == nil {
			out["roles"] = roles
		}
		if acc, err := a.db.findLDAPAccount(r.Context(), found.UUID, found.DN, found.Username); err == nil && acc != nil {
			out["account"] = map[string]any{"username": acc.Username, "ldap_allowed": acc.allows(methodLDAP), "disabled": acc.Disabled}
		}
	}
	out["ok"], out["steps"] = true, steps
	writeJSON(w, http.StatusOK, out)
}

// rolesForGroups are the roles directory groups give.
func (a *Auth) rolesForGroups(r *http.Request, groups []string) ([]string, error) {
	roles, err := a.db.ListRoles(r.Context())
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, role := range roles {
		if role.matches(groups) {
			out = append(out, role.Name)
		}
	}
	return out, nil
}
