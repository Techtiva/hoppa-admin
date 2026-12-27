package core

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

// accountInput is the Add/Edit user form (Administration > User accounts).
type accountInput struct {
	Username     string   `json:"username"`
	Name         string   `json:"name"`
	Email        string   `json:"email"`
	Methods      []string `json:"login_methods"`
	Password     string   `json:"password"` // required with "local" when no password is set yet
	Roles        []int64  `json:"roles"`    // the roles an administrator sets (source "manual")
	DeviceGroups []int64  `json:"device_groups"`
	Disabled     bool     `json:"disabled"`
}

func (in *accountInput) normalise() {
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	in.Name, in.Email = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Email))
	in.Methods = splitMethods(strings.Join(in.Methods, ","))
}

// check validates the form; it writes the error response itself. hasPassword
// tells whether the account already has one (editing).
func (in *accountInput) check(w http.ResponseWriter, r *http.Request, hasPassword bool) bool {
	in.normalise()
	_, mailErr := mail.ParseAddress(in.Email)
	switch {
	case !usernameRe.MatchString(in.Username):
		writeError(w, http.StatusBadRequest, tr(r, "user.badUsername"))
	case in.Name == "":
		writeError(w, http.StatusBadRequest, tr(r, "user.nameRequired"))
	case in.Email == "" || mailErr != nil || !strings.Contains(in.Email, "@"):
		writeError(w, http.StatusBadRequest, tr(r, "user.emailRequired"))
	case len(in.Methods) == 0:
		writeError(w, http.StatusBadRequest, tr(r, "user.methodRequired"))
	case slices.Contains(in.Methods, methodLocal) && in.Password == "" && !hasPassword:
		writeError(w, http.StatusBadRequest, tr(r, "user.passwordRequired"))
	case in.Password != "" && (!validPassword(in.Password) || strings.EqualFold(in.Password, in.Username) || in.Password == setupPassword):
		writeError(w, http.StatusBadRequest, tr(r, "user.weakPassword", "min", minPassword))
	default:
		return true
	}
	return false
}

// emailTaken reports whether another account has the address; sign-in
// methods match on it, so it must be unique.
func emailTaken(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, email string, exceptID int64) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE LOWER(email)=? AND id<>?`, email, exceptID).Scan(&n)
	return n > 0, err
}

// ldapLink is what LDAP sync stores about the directory entry of an account.
type ldapLink struct {
	GUID string
	DN   string
}

// createAccount inserts an account with its manual roles and client groups.
func (db *DB) createAccount(ctx context.Context, tx *sql.Tx, in accountInput, link *ldapLink) (int64, error) {
	if taken, err := emailTaken(ctx, tx, in.Email, 0); err != nil || taken {
		if err == nil {
			err = errEmailTaken
		}
		return 0, err
	}
	var hash any
	if in.Password != "" && slices.Contains(in.Methods, methodLocal) {
		h, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
		if err != nil {
			return 0, err
		}
		hash = string(h)
	}
	var guid any
	dn, synced := "", false
	if link != nil {
		dn, synced = trunc(link.DN, 512), true
		if link.GUID != "" {
			guid = link.GUID
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO users (subject, username, email, display_name, login_methods, password_hash,
		ldap_guid, ldap_dn, ldap_synced, disabled, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP())`,
		"u:"+in.Username, in.Username, trunc(in.Email, 255), trunc(in.Name, 255), strings.Join(in.Methods, ","), hash,
		guid, dn, synced, in.Disabled)
	if err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 {
			return 0, errUserExists
		}
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := replaceRoles(ctx, tx, id, roleManual, in.Roles); err != nil {
		return 0, err
	}
	return id, replaceUserGroups(ctx, tx, id, in.DeviceGroups)
}

var errEmailTaken = errors.New("another account has this e-mail address")

func (s *Server) accountError(w http.ResponseWriter, r *http.Request, what string, err error) {
	var me *mysql.MySQLError
	switch {
	case errors.Is(err, errUserExists):
		writeError(w, http.StatusConflict, tr(r, "user.exists"))
	case errors.Is(err, errEmailTaken):
		writeError(w, http.StatusConflict, tr(r, "user.emailTaken"))
	case errors.As(err, &me) && me.Number == 1452:
		writeError(w, http.StatusBadRequest, tr(r, "user.unknownRoleOrGroup"))
	default:
		s.internalError(w, what, err)
	}
}

// handleCreateUser adds an account (administrators).
func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var in accountInput
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if !in.check(w, r, false) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.internalError(w, "create user", err)
		return
	}
	defer tx.Rollback()
	id, err := s.db.createAccount(r.Context(), tx, in, nil)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.accountError(w, r, "create user", err)
		return
	}
	log.Printf("user %q (%v) created by %s", in.Username, in.Methods, UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// handleUpdateUser changes an account. Name, e-mail and username of an
// account LDAP sync maintains come from the directory and are kept.
func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var in accountInput
	if !ok || readJSON(r, &in) != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	cur, err := s.db.accountWhere(r.Context(), `id=?`, id)
	if err != nil || cur == nil || cur.Setup {
		writeError(w, http.StatusNotFound, tr(r, "user.invalidId"))
		return
	}
	if cur.LDAPSynced {
		in.Username, in.Name, in.Email = cur.Username, cur.Name, cur.Email
	}
	if !in.check(w, r, cur.PasswordHash != "") {
		return
	}
	me := UserFrom(r.Context())
	if id == me.ID {
		// Protect against locking oneself out.
		if in.Disabled {
			writeError(w, http.StatusConflict, tr(r, "user.cannotDisableSelf"))
			return
		}
		if !s.keepsAdmin(r, id, in.Roles) {
			writeError(w, http.StatusConflict, tr(r, "user.cannotRemoveOwnAdmin"))
			return
		}
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.internalError(w, "update user", err)
		return
	}
	defer tx.Rollback()
	if taken, err := emailTaken(r.Context(), tx, in.Email, id); err != nil || taken {
		if err == nil {
			err = errEmailTaken
		}
		s.accountError(w, r, "update user", err)
		return
	}
	// A password only exists with the local method; removing it removes the password.
	hashSQL, args := "password_hash", []any{}
	switch {
	case !slices.Contains(in.Methods, methodLocal):
		hashSQL = "NULL"
	case in.Password != "":
		h, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
		if err != nil {
			s.internalError(w, "update user", err)
			return
		}
		hashSQL, args = "?", []any{string(h)}
	}
	// An administrator enabling an account also clears "disabled by LDAP sync".
	args = append(args, in.Username, trunc(in.Email, 255), trunc(in.Name, 255), strings.Join(in.Methods, ","), in.Disabled, in.Disabled, id)
	_, err = tx.ExecContext(r.Context(), `UPDATE users SET password_hash=`+hashSQL+`, username=?, email=?, display_name=?,
		login_methods=?, disabled=?, disabled_by_sync=IF(?, disabled_by_sync, 0) WHERE id=?`, args...)
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) && myErr.Number == 1062 {
		err = errUserExists
	}
	// The sessions end when the account is disabled or its password changes.
	if err == nil && (in.Disabled || in.Password != "") {
		_, err = tx.ExecContext(r.Context(), `DELETE FROM web_sessions WHERE user_id=?`, id)
	}
	if err == nil {
		err = replaceRoles(r.Context(), tx, id, roleManual, in.Roles)
	}
	if err == nil {
		err = replaceUserGroups(r.Context(), tx, id, in.DeviceGroups)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.accountError(w, r, "update user", err)
		return
	}
	log.Printf("user %q changed by %s", in.Username, me.Label())
	w.WriteHeader(http.StatusNoContent)
}

// keepsAdmin reports whether the user is still an administrator with these
// manual roles plus the roles directory groups give them.
func (s *Server) keepsAdmin(r *http.Request, userID int64, manual []int64) bool {
	roles, err := s.db.ListRoles(r.Context())
	if err != nil {
		return false
	}
	admin := map[int64]bool{}
	for _, role := range roles {
		admin[role.ID] = role.IsAdmin
	}
	for _, id := range manual {
		if admin[id] {
			return true
		}
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT role_id FROM user_roles WHERE user_id=? AND source<>?`, userID, roleManual)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil && admin[id] {
			return true
		}
	}
	return false
}
