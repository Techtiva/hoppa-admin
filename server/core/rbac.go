package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Permissions are what a signed-in user may do. They add up over all of the
// user's roles, plus any extra client groups an administrator granted.
type Permissions struct {
	Admin           bool    `json:"admin"`
	Connect         bool    `json:"connect"`
	RevealPIN       bool    `json:"reveal_pin"`
	EditDevices     bool    `json:"edit_devices"`
	ViewAllSessions bool    `json:"view_all_sessions"`
	AllDevices      bool    `json:"all_devices"`
	UseAI           bool    `json:"use_ai"`        // only reported while AI_ENABLED is on
	AIScreenshot    bool    `json:"ai_screenshot"` // only reported while AI_SCREENSHOTS is on too
	DeviceGroups    []int64 `json:"device_groups"`
}

// User is an authenticated technician.
type User struct {
	ID       int64       `json:"id"`
	Username string      `json:"username"`
	Email    string      `json:"email"`
	Name     string      `json:"name"`
	Roles    []RoleRef   `json:"roles"`
	RoleKey  string      `json:"role"`      // the first role's key
	RoleName string      `json:"role_name"` // all role names, comma separated
	Method   string      `json:"auth_method"`
	Perm     Permissions `json:"permissions"`
	Setup    bool        `json:"setup"` // the first-run admin/admin account
	Local    bool        `json:"local"` // may sign in with a password (can change it)
}

func (u *User) IsAdmin() bool { return u.Perm.Admin }

// CanSee reports whether the user may see a device in the given client group.
func (u *User) CanSee(groupID *int64) bool {
	if u.Perm.AllDevices {
		return true
	}
	return groupID != nil && slices.Contains(u.Perm.DeviceGroups, *groupID)
}

// Label is a human readable identity for logs and the agent's tray.
func (u *User) Label() string {
	switch {
	case u.Name != "" && u.Email != "" && u.Name != u.Email:
		return u.Name + " <" + u.Email + ">"
	case u.Name != "":
		return u.Name
	case u.Email != "":
		return u.Email
	}
	return u.Username
}

// Role is a set of permissions, assigned through identity provider groups
// or manually by an administrator.
type Role struct {
	ID              int64   `json:"id"`
	Key             string  `json:"key"`
	Name            string  `json:"name"`
	IDPGroups       string  `json:"idp_groups"` // comma separated group names, DNs or object IDs
	IsAdmin         bool    `json:"is_admin"`
	AllDevices      bool    `json:"all_devices"`
	Connect         bool    `json:"can_connect"`
	RevealPIN       bool    `json:"can_reveal_pin"`
	EditDevices     bool    `json:"can_edit_devices"`
	ViewAllSessions bool    `json:"can_view_all_sessions"`
	UseAI           bool    `json:"can_use_ai"`
	AIScreenshot    bool    `json:"can_ai_screenshot"`
	DeviceGroups    []int64 `json:"device_groups"`
	Users           int     `json:"users"`
}

// groupList splits a role's directory groups: entries are separated by ";"
// or new lines, and plain names also by ",". An entry with "=" is a DN, whose
// commas belong to it ("cn=IT,ou=Groups,dc=corp" is one group).
func groupList(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(c rune) bool { return c == ';' || c == '\n' || c == '\r' }) {
		if strings.Contains(part, "=") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
			continue
		}
		for _, name := range strings.Split(part, ",") {
			if name = strings.TrimSpace(name); name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

func (r *Role) matches(groups []string) bool {
	for _, want := range groupList(r.IDPGroups) {
		for _, g := range groups {
			if strings.EqualFold(want, strings.TrimSpace(g)) {
				return true
			}
		}
	}
	return false
}

var errLastAdmin = errors.New("there must be at least one administrator role")

// SeedRoles creates the default roles the first time the server starts.
func (db *DB) SeedRoles(ctx context.Context, roles []Role) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM roles`).Scan(&n); err != nil || n > 0 {
		return err
	}
	for i := range roles {
		if err := db.SaveRole(ctx, &roles[i]); err != nil {
			return err
		}
	}
	return nil
}

const roleCols = `r.id, r.rkey, r.name, r.idp_groups, r.is_admin, r.all_devices, r.can_connect,
	r.can_reveal_pin, r.can_edit_devices, r.can_view_all_sessions, r.can_use_ai, r.can_ai_screenshot`

func scanRole(row interface{ Scan(...any) error }, extra ...any) (*Role, error) {
	var r Role
	dest := append([]any{&r.ID, &r.Key, &r.Name, &r.IDPGroups, &r.IsAdmin, &r.AllDevices, &r.Connect,
		&r.RevealPIN, &r.EditDevices, &r.ViewAllSessions, &r.UseAI, &r.AIScreenshot}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	r.DeviceGroups = []int64{}
	return &r, nil
}

// ListRoles returns all roles with their client groups and user counts.
func (db *DB) ListRoles(ctx context.Context) ([]*Role, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+roleCols+`, (SELECT COUNT(DISTINCT ur.user_id) FROM user_roles ur WHERE ur.role_id = r.id)
		FROM roles r ORDER BY r.is_admin DESC, r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Role{}
	byID := map[int64]*Role{}
	for rows.Next() {
		var users int
		r, err := scanRole(rows, &users)
		if err != nil {
			return nil, err
		}
		r.Users = users
		out = append(out, r)
		byID[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	gr, err := db.QueryContext(ctx, `SELECT role_id, group_id FROM role_device_groups ORDER BY group_id`)
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	for gr.Next() {
		var rid, gid int64
		if err := gr.Scan(&rid, &gid); err != nil {
			return nil, err
		}
		if r := byID[rid]; r != nil {
			r.DeviceGroups = append(r.DeviceGroups, gid)
		}
	}
	return out, gr.Err()
}

func roleKey(name string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		case c == 'å' || c == 'ä':
			b.WriteRune('a')
		case c == 'ö':
			b.WriteRune('o')
		default:
			if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
				b.WriteRune('-')
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// SaveRole inserts (ID 0) or updates a role and replaces its client groups.
func (db *DB) SaveRole(ctx context.Context, r *Role) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if r.ID == 0 {
		if r.Key == "" {
			r.Key = fmt.Sprintf("%s-%s", roleKey(r.Name), randHex(3))
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO roles (rkey, name, idp_groups, is_admin, all_devices, can_connect,
			can_reveal_pin, can_edit_devices, can_view_all_sessions, can_use_ai, can_ai_screenshot, created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP())`,
			trunc(r.Key, 64), trunc(r.Name, 128), trunc(r.IDPGroups, 1000), r.IsAdmin, r.AllDevices, r.Connect,
			r.RevealPIN, r.EditDevices, r.ViewAllSessions, r.UseAI, r.AIScreenshot)
		if err != nil {
			return err
		}
		if r.ID, err = res.LastInsertId(); err != nil {
			return err
		}
	} else {
		if !r.IsAdmin {
			var others int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM roles WHERE is_admin=1 AND id<>?`, r.ID).Scan(&others); err != nil {
				return err
			}
			if others == 0 {
				return errLastAdmin
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE roles SET name=?, idp_groups=?, is_admin=?, all_devices=?, can_connect=?,
			can_reveal_pin=?, can_edit_devices=?, can_view_all_sessions=?, can_use_ai=?, can_ai_screenshot=? WHERE id=?`,
			trunc(r.Name, 128), trunc(r.IDPGroups, 1000), r.IsAdmin, r.AllDevices, r.Connect,
			r.RevealPIN, r.EditDevices, r.ViewAllSessions, r.UseAI, r.AIScreenshot, r.ID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM role_device_groups WHERE role_id=?`, r.ID); err != nil {
		return err
	}
	for _, g := range r.DeviceGroups {
		if _, err := tx.ExecContext(ctx, `INSERT INTO role_device_groups (role_id, group_id) VALUES (?,?)`, r.ID, g); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteRole removes a role; its users lose access until they get a new one.
func (db *DB) DeleteRole(ctx context.Context, id int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var others int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM roles WHERE is_admin=1 AND id<>?`, id).Scan(&others); err != nil {
		return err
	}
	var isAdmin bool
	if err := tx.QueryRowContext(ctx, `SELECT is_admin FROM roles WHERE id=?`, id).Scan(&isAdmin); err != nil {
		return err
	}
	if isAdmin && others == 0 {
		return errLastAdmin
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM roles WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// loadPermissions fills u.Roles, u.RoleKey, u.RoleName and u.Perm from the
// user's roles (every source) and extra client groups.
func (db *DB) loadPermissions(ctx context.Context, u *User) error {
	u.Perm, u.Roles = Permissions{DeviceGroups: []int64{}}, []RoleRef{}
	rows, err := db.QueryContext(ctx, `SELECT `+roleCols+`, ur.source FROM user_roles ur JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id=? ORDER BY r.is_admin DESC, r.name, ur.source`, u.ID)
	if err != nil {
		return err
	}
	var roles []*Role
	byID := map[int64]*Role{}
	var names []string
	for rows.Next() {
		var source string
		r, err := scanRole(rows, &source)
		if err != nil {
			rows.Close()
			return err
		}
		u.Roles = append(u.Roles, RoleRef{ID: r.ID, Name: r.Name, Source: source})
		if byID[r.ID] == nil {
			byID[r.ID] = r
			roles = append(roles, r)
			names = append(names, r.Name)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(roles) == 0 {
		return nil
	}
	u.RoleKey, u.RoleName = roles[0].Key, strings.Join(names, ", ")
	gr, err := db.QueryContext(ctx, `SELECT rdg.role_id, rdg.group_id FROM role_device_groups rdg
		JOIN user_roles ur ON ur.role_id = rdg.role_id WHERE ur.user_id=?`, u.ID)
	if err != nil {
		return err
	}
	for gr.Next() {
		var rid, gid int64
		if err := gr.Scan(&rid, &gid); err != nil {
			gr.Close()
			return err
		}
		if r := byID[rid]; r != nil && !slices.Contains(r.DeviceGroups, gid) {
			r.DeviceGroups = append(r.DeviceGroups, gid)
		}
	}
	gr.Close()
	extra, err := db.userGroups(ctx, u.ID)
	if err != nil {
		return err
	}
	u.Perm = combinePermissions(roles, extra)
	return nil
}

func (db *DB) userGroups(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT group_id FROM user_device_groups WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var g int64
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ---- Web sessions -----------------------------------------------------------

func (db *DB) CreateWebSession(ctx context.Context, tokenHash string, userID int64, ttl time.Duration) error {
	_, err := db.ExecContext(ctx, `INSERT INTO web_sessions (token_hash, user_id, created_at, expires_at)
		VALUES (?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP() + INTERVAL ? SECOND)`, tokenHash, userID, int64(ttl.Seconds()))
	return err
}

// GetWebSession returns the user of a valid session, with permissions.
// Permissions are read on every request, so role changes apply at once.
func (db *DB) GetWebSession(ctx context.Context, tokenHash string) (*User, error) {
	var u User
	err := db.QueryRowContext(ctx, `SELECT u.id, COALESCE(u.username, ''), u.email, u.display_name, u.auth_method, u.setup_account,
		FIND_IN_SET('local', u.login_methods) > 0 AND u.password_hash IS NOT NULL
		FROM web_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash=? AND s.expires_at > UTC_TIMESTAMP() AND u.disabled = 0`, tokenHash).
		Scan(&u.ID, &u.Username, &u.Email, &u.Name, &u.Method, &u.Setup, &u.Local)
	if err != nil {
		return nil, err
	}
	if err := db.loadPermissions(ctx, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (db *DB) DeleteWebSession(ctx context.Context, tokenHash string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM web_sessions WHERE token_hash=?`, tokenHash)
	return err
}

func (db *DB) PurgeExpiredSessions(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `DELETE FROM web_sessions WHERE expires_at <= UTC_TIMESTAMP()`)
	return err
}

// ---- Users --------------------------------------------------------------------

// UserRow is a user as shown on the user and administration pages.
type UserRow struct {
	ID             int64      `json:"id"`
	Username       string     `json:"username"`
	Email          string     `json:"email"`
	Name           string     `json:"name"`
	Roles          []RoleRef  `json:"roles"`
	RoleName       string     `json:"role_name"` // all role names, comma separated
	LoginMethods   []string   `json:"login_methods"`
	HasPassword    bool       `json:"has_password"`
	LDAPSynced     bool       `json:"ldap_synced"`
	LDAPMissing    *time.Time `json:"ldap_missing_since"` // not found by LDAP sync since then
	Method         string     `json:"auth_method"`        // the method used last
	Disabled       bool       `json:"disabled"`
	CreatedAt      time.Time  `json:"created_at"`
	LastLogin      *time.Time `json:"last_login"`
	LastSeen       *time.Time `json:"last_seen"`
	SignedIn       bool       `json:"signed_in"`
	Active         bool       `json:"active"` // used the console in the last 5 minutes
	ActiveSessions int        `json:"active_sessions"`
	DeviceGroups   []int64    `json:"device_groups"`
}

func (db *DB) ListUsers(ctx context.Context) ([]*UserRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT u.id, COALESCE(u.username, ''), u.email, u.display_name, u.login_methods,
		u.password_hash IS NOT NULL, u.ldap_synced, u.ldap_missing_since, u.auth_method, u.disabled, u.created_at, u.last_login, u.last_seen,
		EXISTS(SELECT 1 FROM web_sessions s WHERE s.user_id = u.id AND s.expires_at > UTC_TIMESTAMP()),
		COALESCE(u.last_seen > UTC_TIMESTAMP() - INTERVAL 5 MINUTE, 0)
		FROM users u WHERE u.setup_account=0 ORDER BY u.display_name, u.email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*UserRow{}
	byID := map[int64]*UserRow{}
	for rows.Next() {
		var u UserRow
		var methods string
		var login, seen, missing sql.NullTime
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.Name, &methods, &u.HasPassword, &u.LDAPSynced, &missing, &u.Method,
			&u.Disabled, &u.CreatedAt, &login, &seen, &u.SignedIn, &u.Active); err != nil {
			return nil, err
		}
		u.LoginMethods, u.Roles = splitMethods(methods), []RoleRef{}
		if missing.Valid {
			u.LDAPMissing = &missing.Time
		}
		if login.Valid {
			u.LastLogin = &login.Time
		}
		if seen.Valid {
			u.LastSeen = &seen.Time
		}
		u.DeviceGroups = []int64{}
		out = append(out, &u)
		byID[u.ID] = &u
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	gr, err := db.QueryContext(ctx, `SELECT user_id, group_id FROM user_device_groups`)
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	for gr.Next() {
		var uid, gid int64
		if err := gr.Scan(&uid, &gid); err != nil {
			return nil, err
		}
		if u := byID[uid]; u != nil {
			u.DeviceGroups = append(u.DeviceGroups, gid)
		}
	}
	if err := gr.Err(); err != nil {
		return nil, err
	}
	rr, err := db.QueryContext(ctx, `SELECT ur.user_id, r.id, r.name, ur.source FROM user_roles ur JOIN roles r ON r.id = ur.role_id
		ORDER BY r.is_admin DESC, r.name, ur.source`)
	if err != nil {
		return nil, err
	}
	defer rr.Close()
	for rr.Next() {
		var uid int64
		var ref RoleRef
		if err := rr.Scan(&uid, &ref.ID, &ref.Name, &ref.Source); err != nil {
			return nil, err
		}
		if u := byID[uid]; u != nil {
			u.Roles = append(u.Roles, ref)
			if !strings.Contains(", "+u.RoleName+", ", ", "+ref.Name+", ") {
				u.RoleName = strings.TrimPrefix(u.RoleName+", "+ref.Name, ", ")
			}
		}
	}
	return out, rr.Err()
}

var errUserExists = errors.New("the user already exists")

func replaceUserGroups(ctx context.Context, tx *sql.Tx, userID int64, groups []int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_device_groups WHERE user_id=?`, userID); err != nil {
		return err
	}
	for _, g := range groups {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_device_groups (user_id, group_id) VALUES (?,?)`, userID, g); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) DeleteUser(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
	return err
}

// TouchUser updates last_seen (throttled by the caller).
func (db *DB) TouchUser(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `UPDATE users SET last_seen=UTC_TIMESTAMP() WHERE id=?`, id)
	return err
}
