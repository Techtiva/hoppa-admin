package core

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// Accounts exist in Hoppa before anyone signs in: an administrator creates
// them (Administration > User accounts) or LDAP sync does. A sign-in method
// only proves who the person is; it lets them in when a matching account
// exists, is enabled and allows that method. Roles come from three sources
// (user_roles.source): set by an administrator, from LDAP groups (sync and
// LDAP sign-in) and from SAML/OIDC group claims (each sign-in).

const (
	methodLocal = "local"
	methodLDAP  = "ldap"
	methodSAML  = "saml"
	methodOIDC  = "oidc"

	roleManual = "manual"
	roleLDAP   = "ldap"
	roleSSO    = "sso"
)

var allMethods = []string{methodLocal, methodLDAP, methodSAML, methodOIDC}

var errNoAccount = errors.New("no account matches the sign-in")

// Account is a user row as the sign-in code needs it.
type Account struct {
	ID             int64
	Username       string
	Email          string
	Name           string
	Methods        []string
	Disabled       bool
	LDAPSynced     bool
	DisabledBySync bool
	Setup          bool
	LDAPGUID       string
	LDAPDN         string
	PasswordHash   string
}

func (a *Account) allows(method string) bool { return slices.Contains(a.Methods, method) }

func splitMethods(s string) []string {
	out := []string{}
	for _, m := range strings.Split(s, ",") {
		if m = strings.TrimSpace(m); slices.Contains(allMethods, m) && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

const accountCols = `id, COALESCE(username, ''), email, display_name, login_methods, disabled, ldap_synced,
	disabled_by_sync, setup_account, COALESCE(ldap_guid, ''), ldap_dn, COALESCE(password_hash, '')`

func scanAccount(row interface{ Scan(...any) error }) (*Account, error) {
	var a Account
	var methods string
	if err := row.Scan(&a.ID, &a.Username, &a.Email, &a.Name, &methods, &a.Disabled, &a.LDAPSynced,
		&a.DisabledBySync, &a.Setup, &a.LDAPGUID, &a.LDAPDN, &a.PasswordHash); err != nil {
		return nil, err
	}
	a.Methods = splitMethods(methods)
	return &a, nil
}

// accountWhere returns the single account matching the condition, nil when
// there is none, and errNoAccount when it is ambiguous (two accounts with the
// same e-mail address must not let either sign in).
func (db *DB) accountWhere(ctx context.Context, where string, args ...any) (*Account, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+accountCols+` FROM users WHERE `+where+` LIMIT 2`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []*Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return found[0], nil
	}
	log.Printf("sign-in refused: more than one account matches (%s %v)", where, args)
	return nil, errNoAccount
}

// findAccount looks an account up by the attribute a sign-in method matches
// on ("email" or "username"), case-insensitively.
func (db *DB) findAccount(ctx context.Context, attr, value string) (*Account, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return nil, nil
	}
	if attr == "username" {
		return db.accountWhere(ctx, `username=?`, value)
	}
	return db.accountWhere(ctx, `LOWER(email)=?`, value)
}

// findLDAPAccount finds the account of a directory user: by its stable ID,
// then its DN, then its username.
func (db *DB) findLDAPAccount(ctx context.Context, guid, dn, username string) (*Account, error) {
	if guid != "" {
		if a, err := db.accountWhere(ctx, `ldap_guid=?`, guid); a != nil || err != nil {
			return a, err
		}
	}
	if dn != "" {
		if a, err := db.accountWhere(ctx, `LOWER(ldap_dn)=?`, strings.ToLower(dn)); a != nil || err != nil {
			return a, err
		}
	}
	return db.findAccount(ctx, "username", username)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// replaceRoles sets the roles one source gives a user.
func replaceRoles(ctx context.Context, ex execer, userID int64, source string, roleIDs []int64) error {
	if _, err := ex.ExecContext(ctx, `DELETE FROM user_roles WHERE user_id=? AND source=?`, userID, source); err != nil {
		return err
	}
	for _, id := range roleIDs {
		if _, err := ex.ExecContext(ctx, `INSERT IGNORE INTO user_roles (user_id, role_id, source) VALUES (?,?,?)`,
			userID, id, source); err != nil {
			return err
		}
	}
	return nil
}

// matchingRoles are the roles whose directory groups contain one of groups.
func matchingRoles(roles []*Role, groups []string) []int64 {
	out := []int64{}
	for _, r := range roles {
		if r.matches(groups) {
			out = append(out, r.ID)
		}
	}
	return out
}

// signIn is the common end of every sign-in method: acc is the account the
// method matched (nil: none). With a groupSource, the groups the method
// reported replace that source's roles.
func (a *Auth) signIn(ctx context.Context, acc *Account, method, via string, groups []string, groupSource string) (*User, error) {
	if acc == nil {
		return nil, errNoAccount
	}
	if acc.Disabled {
		log.Printf("sign-in refused for disabled account %q", acc.Username)
		return nil, errUserDisabled
	}
	if !acc.allows(method) && !acc.Setup {
		log.Printf("sign-in refused for %q: %s is not one of its sign-in methods %v", acc.Username, method, acc.Methods)
		return nil, errNoAccount
	}
	if groupSource != "" {
		roles, err := a.db.ListRoles(ctx)
		if err != nil {
			return nil, err
		}
		if err := replaceRoles(ctx, a.db, acc.ID, groupSource, matchingRoles(roles, groups)); err != nil {
			return nil, err
		}
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE users SET auth_method=?, last_login=UTC_TIMESTAMP(),
		last_seen=UTC_TIMESTAMP() WHERE id=?`, via, acc.ID); err != nil {
		return nil, err
	}
	u := &User{ID: acc.ID, Username: acc.Username, Email: acc.Email, Name: acc.Name, Method: via, Setup: acc.Setup,
		Local: acc.allows(methodLocal) && acc.PasswordHash != ""}
	if err := a.db.loadPermissions(ctx, u); err != nil {
		return nil, err
	}
	if len(u.Roles) == 0 {
		log.Printf("sign-in refused for %q via %s: no role (groups %v)", acc.Username, via, groups)
		return nil, errAccessDenied
	}
	log.Printf("login: %s via %s (roles %s)", u.Label(), via, u.RoleName)
	return u, nil
}

// combinePermissions adds up the permissions of all of a user's roles; any
// administrator role makes the user an administrator. extraGroups are client
// groups granted to the user directly.
func combinePermissions(roles []*Role, extraGroups []int64) Permissions {
	p := Permissions{DeviceGroups: []int64{}}
	for _, r := range roles {
		if r.IsAdmin {
			return Permissions{Admin: true, Connect: true, RevealPIN: true, EditDevices: true,
				ViewAllSessions: true, AllDevices: true, UseAI: true, AIScreenshot: true, DeviceGroups: []int64{}}
		}
		p.Connect = p.Connect || r.Connect
		p.RevealPIN = p.RevealPIN || r.RevealPIN
		p.EditDevices = p.EditDevices || r.EditDevices
		p.ViewAllSessions = p.ViewAllSessions || r.ViewAllSessions
		p.AllDevices = p.AllDevices || r.AllDevices
		p.UseAI = p.UseAI || r.UseAI
		p.AIScreenshot = p.AIScreenshot || (r.UseAI && r.AIScreenshot)
	}
	if p.AllDevices || len(roles) == 0 {
		return p
	}
	add := func(g int64) {
		if !slices.Contains(p.DeviceGroups, g) {
			p.DeviceGroups = append(p.DeviceGroups, g)
		}
	}
	for _, r := range roles {
		for _, g := range r.DeviceGroups {
			add(g)
		}
	}
	for _, g := range extraGroups {
		add(g)
	}
	slices.Sort(p.DeviceGroups)
	return p
}

// RoleRef is one of a user's roles and where it comes from.
type RoleRef struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

// migrateAccounts converts users from before accounts had sign-in methods
// (one subject per sign-in method). It only touches rows without methods.
func (db *DB) migrateAccounts(ctx context.Context) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE login_methods=''`).Scan(&n); err != nil || n == 0 {
		return err
	}
	for _, q := range []string{
		`INSERT IGNORE INTO user_roles (user_id, role_id, source)
			SELECT id, role_id, IF(role_manual=1 OR subject LIKE 'local:%', 'manual', IF(auth_method='ldap', 'ldap', 'sso'))
			FROM users WHERE login_methods='' AND role_id IS NOT NULL`,
		`UPDATE users SET username=LOWER(SUBSTRING(subject, 7)), login_methods='local'
			WHERE login_methods='' AND subject LIKE 'local:%'`,
		`UPDATE users SET ldap_guid=IF(LOCATE('=', subject)=0, SUBSTRING(subject, 6), NULL),
			ldap_dn=IF(LOCATE('=', subject)>0, SUBSTRING(subject, 6), ''), login_methods='ldap'
			WHERE login_methods='' AND subject LIKE 'ldap:%'`,
		`UPDATE users SET login_methods='saml' WHERE login_methods='' AND auth_method='saml'`,
		// Entra (object ID), other OIDC providers, and users added from the Entra directory search.
		`UPDATE users SET login_methods='oidc' WHERE login_methods=''`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	// Usernames for the others: the e-mail address, when no one else has it.
	rows, err := db.QueryContext(ctx, `SELECT id, LOWER(email) FROM users WHERE username IS NULL AND email<>''`)
	if err != nil {
		return err
	}
	type pending struct {
		id    int64
		email string
	}
	var todo []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.email); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, p)
	}
	rows.Close()
	for _, p := range todo {
		if _, err := db.ExecContext(ctx, `UPDATE users SET username=? WHERE id=?`, trunc(p.email, 128), p.id); err != nil {
			var me *mysql.MySQLError
			if !errors.As(err, &me) || me.Number != 1062 { // duplicate: leave it for the administrator
				return err
			}
		}
	}
	log.Printf("migrated %d user(s) to accounts with sign-in methods", n)
	return nil
}
