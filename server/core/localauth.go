package core

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// Local sign-in: accounts with the "local" method and a bcrypt password
// hash. On a fresh installation (no administrator can sign in locally and no
// other method is set up) a setup account admin/admin is created. It can only
// create the first real administrator; that deletes it.

const (
	setupUsername = "admin"
	setupPassword = "admin"
	bcryptCost    = 12
	minPassword   = 10
)

var usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{1,63}$`)

// dummyHash makes a login for an unknown username take as long as a real one.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-password"), bcryptCost)

func (db *DB) setupAccountExists(ctx context.Context) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE setup_account=1`).Scan(&n)
	return n > 0, err
}

// ensureSetupAccount creates admin/admin when nobody could administer the
// installation otherwise.
func (a *Auth) ensureSetupAccount(ctx context.Context) error {
	if exists, err := a.db.setupAccountExists(ctx); err != nil || exists {
		return err
	}
	var admins int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT u.id) FROM users u
		JOIN user_roles ur ON ur.user_id = u.id JOIN roles r ON r.id = ur.role_id
		WHERE r.is_admin=1 AND u.disabled=0 AND u.password_hash IS NOT NULL AND FIND_IN_SET('local', u.login_methods) > 0`).
		Scan(&admins); err != nil {
		return err
	}
	if admins > 0 || a.settings(ctx).external() {
		return nil
	}
	var adminRole int64
	if err := a.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE is_admin=1 ORDER BY id LIMIT 1`).Scan(&adminRole); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(setupPassword), bcryptCost)
	if err != nil {
		return err
	}
	// A leftover account with the username "admin" becomes the setup account.
	if _, err := a.db.ExecContext(ctx, `INSERT INTO users (subject, username, email, display_name, login_methods, auth_method,
		password_hash, setup_account, created_at) VALUES (?, ?, '', 'Setup', 'local', 'password', ?, 1, UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE setup_account=1, password_hash=VALUES(password_hash), login_methods='local', disabled=0`,
		"u:"+setupUsername, setupUsername, string(hash)); err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, `INSERT IGNORE INTO user_roles (user_id, role_id, source)
		SELECT id, ?, ? FROM users WHERE setup_account=1`, adminRole, roleManual); err != nil {
		return err
	}
	log.Printf("SETUP: no administrator can sign in yet. Sign in with %s / %s and create the first administrator.", setupUsername, setupPassword)
	return nil
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// readCredentials parses a sign-in form and applies the brute-force limits.
// It writes the response itself when it returns false.
func (a *Auth) readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var c credentials
	if r.Header.Get("X-Requested-With") != "hoppa" {
		writeError(w, http.StatusForbidden, "missing X-Requested-With header")
		return c, false
	}
	if err := readJSON(r, &c); err != nil || c.Username == "" || c.Password == "" {
		writeError(w, http.StatusBadRequest, tr(r, "login.missing"))
		return c, false
	}
	c.Username = strings.ToLower(strings.TrimSpace(c.Username))
	for _, key := range []string{"user:" + c.Username, "ip:" + clientIP(r, a.cfg.TrustProxy)} {
		if ok, wait := a.loginLimit.Allowed(key); !ok {
			writeError(w, http.StatusTooManyRequests, tr(r, "login.locked", "minutes", int(wait.Minutes())+1))
			return c, false
		}
	}
	return c, true
}

func (a *Auth) loginFailed(w http.ResponseWriter, r *http.Request, c credentials, method string) {
	a.loginLimit.Fail("user:" + c.Username)
	a.loginLimit.Fail("ip:" + clientIP(r, a.cfg.TrustProxy))
	log.Printf("%s sign-in failed for %q from %s", method, c.Username, clientIP(r, a.cfg.TrustProxy))
	writeError(w, http.StatusUnauthorized, tr(r, "login.wrong"))
}

// signInError answers a refused sign-in after the credentials were right.
func signInError(w http.ResponseWriter, r *http.Request, err error) {
	code := loginErrorCode(err)
	if code == "failed" {
		log.Printf("sign-in: %v", err)
		writeError(w, http.StatusInternalServerError, tr(r, "request.internal"))
		return
	}
	writeError(w, http.StatusForbidden, tr(r, "login."+code))
}

// HandlePasswordLogin signs in a local account.
func (a *Auth) HandlePasswordLogin(w http.ResponseWriter, r *http.Request) {
	c, ok := a.readCredentials(w, r)
	if !ok {
		return
	}
	acc, err := a.db.findAccount(r.Context(), "username", c.Username)
	if err != nil && !errors.Is(err, errNoAccount) {
		writeError(w, http.StatusInternalServerError, tr(r, "request.internal"))
		return
	}
	// The setup account always works (it is how a fresh installation is
	// reached); other accounts need the method switched on and allowed.
	usable := acc != nil && acc.PasswordHash != "" && (acc.Setup || (a.settings(r.Context()).Password.Enabled && acc.allows(methodLocal)))
	if !usable {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(c.Password))
		a.loginFailed(w, r, c, "password")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(acc.PasswordHash), []byte(c.Password)) != nil {
		a.loginFailed(w, r, c, "password")
		return
	}
	u, err := a.signIn(r.Context(), acc, methodLocal, "password", nil, "")
	if err == nil {
		err = a.issueSession(w, r, u)
	}
	if err != nil {
		signInError(w, r, err)
		return
	}
	a.loginLimit.Reset("user:" + c.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"setup": u.Setup})
}

func validPassword(p string) bool { return len([]rune(p)) >= minPassword && len(p) <= 200 }

// HandleSetup creates the first administrator, as the setup account, and
// deletes the setup account (its sessions go with it).
func (s *Server) HandleSetup(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	if !u.Setup {
		writeError(w, http.StatusForbidden, tr(r, "auth.adminOnly"))
		return
	}
	var in accountInput
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	in.Methods, in.Roles, in.DeviceGroups, in.Disabled = []string{methodLocal}, nil, nil, false
	for _, role := range u.Roles {
		in.Roles = append(in.Roles, role.ID)
	}
	if !in.check(w, r, false) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.internalError(w, "setup", err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM users WHERE setup_account=1`); err != nil {
		s.internalError(w, "setup", err)
		return
	}
	_, err = s.db.createAccount(r.Context(), tx, in, nil)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.accountError(w, r, "setup", err)
		return
	}
	s.auth.clearSession(w, r)
	log.Printf("SETUP: first administrator %q created; the setup account was deleted", in.Username)
	w.WriteHeader(http.StatusNoContent)
}

func (db *DB) setPassword(ctx context.Context, id int64, password string) (bool, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return false, err
	}
	res, err := db.ExecContext(ctx, `UPDATE users SET password_hash=? WHERE id=? AND FIND_IN_SET('local', login_methods) > 0
		AND setup_account=0`, string(hash), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		_, err = db.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id=?`, id)
	}
	return n > 0, err
}

// handleResetPassword sets a local account's password (administrators); the
// user's sessions end.
func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var in struct {
		Password string `json:"password"`
	}
	if !ok || readJSON(r, &in) != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if !validPassword(in.Password) {
		writeError(w, http.StatusBadRequest, tr(r, "user.weakPassword", "min", minPassword))
		return
	}
	changed, err := s.db.setPassword(r.Context(), id, in.Password)
	if err != nil {
		s.internalError(w, "reset password", err)
		return
	}
	if !changed {
		writeError(w, http.StatusBadRequest, tr(r, "user.notLocal"))
		return
	}
	log.Printf("password of user %d reset by %s", id, UserFrom(r.Context()).Label())
	w.WriteHeader(http.StatusNoContent)
}

// handleChangeOwnPassword lets a local user change their password; other
// sessions end, this one is renewed.
func (s *Server) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if readJSON(r, &in) != nil || !u.Local {
		writeError(w, http.StatusBadRequest, tr(r, "user.notLocal"))
		return
	}
	acc, err := s.db.accountWhere(r.Context(), `id=?`, u.ID)
	if err != nil || acc == nil {
		s.internalError(w, "change password", err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(acc.PasswordHash), []byte(in.Current)) != nil {
		writeError(w, http.StatusForbidden, tr(r, "user.wrongCurrentPassword"))
		return
	}
	if !validPassword(in.New) || in.New == in.Current {
		writeError(w, http.StatusBadRequest, tr(r, "user.weakPassword", "min", minPassword))
		return
	}
	if _, err := s.db.setPassword(r.Context(), u.ID, in.New); err != nil {
		s.internalError(w, "change password", err)
		return
	}
	if err := s.auth.issueSession(w, r, u); err != nil {
		s.internalError(w, "change password", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setupAllowed lists what the setup account may call.
var setupAllowed = map[string]bool{"/api/core/me": true, "/api/core/setup": true}
