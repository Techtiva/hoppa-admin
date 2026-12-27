package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
)

const sessionCookie = "hoppa_session"

type ctxKey struct{}

// UserFrom returns the authenticated user stored in the request context.
func UserFrom(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}

var (
	errAccessDenied = errors.New("user has no role")
	errUserDisabled = errors.New("user is disabled")
)

// loginErrorCode maps a login failure to the code shown on /login.
func loginErrorCode(err error) string {
	switch {
	case errors.Is(err, errAccessDenied):
		return "denied"
	case errors.Is(err, errUserDisabled):
		return "disabled"
	case errors.Is(err, errNoAccount):
		return "noaccount"
	}
	return "failed"
}

// Auth handles web console sign-in and sessions. The methods (local
// accounts, LDAP, SAML, OIDC through the Next.js console) are configured in
// Administration > Sign-in (authsettings.go).
type Auth struct {
	cfg        *Config
	db         *DB
	key        []byte // encrypts secrets in the stored settings
	cache      settingsCache
	samlState  samlState
	loginLimit *Limiter

	seenMu sync.Mutex
	seen   map[int64]time.Time
}

func NewAuth(ctx context.Context, cfg *Config, db *DB) (*Auth, error) {
	a := &Auth{
		cfg: cfg, db: db, key: settingsKeyFrom(cfg.InternalKey), seen: map[int64]time.Time{},
		loginLimit: NewLimiter(10, 15*time.Minute, 15*time.Minute),
	}
	if err := db.SeedRoles(ctx, defaultRoles(cfg)); err != nil {
		return nil, fmt.Errorf("seed roles: %w", err)
	}
	if err := db.migrateAccounts(ctx); err != nil {
		return nil, fmt.Errorf("migrate accounts: %w", err)
	}
	if err := a.ensureSetupAccount(ctx); err != nil {
		return nil, fmt.Errorf("setup account: %w", err)
	}
	return a, nil
}

func defaultRoles(cfg *Config) []Role {
	return []Role{
		// Named in the organisation's default language when the database is first set up.
		{Key: "admin", Name: trLang(defaultLanguage, "role.default.admin"), IsAdmin: true, AllDevices: true,
			Connect: true, RevealPIN: true, EditDevices: true, ViewAllSessions: true},
		{Key: "it", Name: trLang(defaultLanguage, "role.default.it"), AllDevices: true,
			Connect: true, RevealPIN: true, EditDevices: true},
		{Key: "voo", Name: trLang(defaultLanguage, "role.default.voo"), Connect: true},
	}
}

func (a *Auth) userFromRequest(r *http.Request) *User {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	u, err := a.db.GetWebSession(r.Context(), hashToken(c.Value))
	if err != nil {
		return nil
	}
	return u
}

func (a *Auth) newSession(ctx context.Context, u *User) (string, error) {
	token := randToken(32)
	if err := a.db.CreateWebSession(ctx, hashToken(token), u.ID, a.cfg.SessionTTL); err != nil {
		return "", err
	}
	return token, nil
}

func (a *Auth) issueSession(w http.ResponseWriter, r *http.Request, u *User) error {
	token, err := a.newSession(r.Context(), u)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(a.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   a.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (a *Auth) clearSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		_ = a.db.DeleteWebSession(r.Context(), hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: a.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
}

// touch updates last_seen at most once a minute per user.
func (a *Auth) touch(u *User) {
	a.seenMu.Lock()
	last := a.seen[u.ID]
	due := time.Since(last) > time.Minute
	if due {
		a.seen[u.ID] = time.Now()
	}
	a.seenMu.Unlock()
	if due {
		if err := a.db.TouchUser(context.Background(), u.ID); err != nil {
			log.Printf("touch user %d: %v", u.ID, err)
		}
	}
}

// API protects JSON endpoints. State-changing requests must carry the
// X-Requested-With header, which a cross-site form or image cannot send.
func (a *Auth) API(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := a.userFromRequest(r)
		if u == nil {
			writeError(w, http.StatusUnauthorized, tr(r, "auth.notSignedIn"))
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Requested-With") != "hoppa" {
			writeError(w, http.StatusForbidden, "missing X-Requested-With header")
			return
		}
		// The setup account exists only to create the first administrator.
		if u.Setup && !setupAllowed[r.URL.Path] {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": tr(r, "auth.setupRequired"), "code": "setup_required"})
			return
		}
		a.touch(u)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// Admin is API() plus an administrator role check.
func (a *Auth) Admin(next http.HandlerFunc) http.Handler {
	return a.API(func(w http.ResponseWriter, r *http.Request) {
		if !UserFrom(r.Context()).IsAdmin() {
			writeError(w, http.StatusForbidden, tr(r, "auth.adminOnly"))
			return
		}
		next(w, r)
	})
}

// HandleInternalLogin is called by the Next.js console after an OIDC
// sign-in (next-auth; Entra ID groups from Microsoft Graph). It is only
// reachable inside the Docker network and requires INTERNAL_KEY. The console
// sets the returned session token as the hoppa_session cookie. The account is
// the one whose e-mail or username (the provider's match attribute) equals
// match_value, the provider's match claim.
func (a *Auth) HandleInternalLogin(w http.ResponseWriter, r *http.Request) {
	if !constantTimeEqual(r.Header.Get("X-Internal-Key"), a.cfg.InternalKey) {
		writeError(w, http.StatusUnauthorized, "invalid internal key")
		return
	}
	var in struct {
		Provider   string   `json:"provider"`
		MatchValue string   `json:"match_value"`
		Groups     []string `json:"groups"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad identity")
		return
	}
	// Only a provider that is still enabled may sign anyone in.
	var p *OIDCProvider
	for _, cand := range a.settings(r.Context()).OIDC {
		if cand.ID == in.Provider && cand.Enabled {
			p = &cand
			break
		}
	}
	if p == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "failed"})
		return
	}
	via := "oidc"
	if p.Type == "entra" {
		via = "entra"
	}
	attr := matchAttribute(p.MatchAttribute)
	acc, err := a.db.findAccount(r.Context(), attr, in.MatchValue)
	if err == nil && acc == nil {
		log.Printf("%s sign-in via %s: no account with %s %q", via, p.ID, attr, in.MatchValue)
	}
	var u *User
	if err == nil {
		u, err = a.signIn(r.Context(), acc, methodOIDC, via, in.Groups, roleSSO)
	}
	if err != nil {
		code := loginErrorCode(err)
		if code == "failed" {
			log.Printf("%s login via %s: %v", via, p.ID, err)
		}
		writeJSON(w, http.StatusForbidden, map[string]string{"error": code})
		return
	}
	token, err := a.newSession(r.Context(), u)
	if err != nil {
		log.Printf("%s login: %v", via, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token, "max_age": int(a.cfg.SessionTTL.Seconds()), "secure": a.cfg.SecureCookies(),
	})
}

func (a *Auth) HandleLogout(w http.ResponseWriter, r *http.Request) {
	a.clearSession(w, r)
	http.Redirect(w, r, "/signed-out", http.StatusFound)
}

func (a *Auth) purgeLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := a.db.PurgeExpiredSessions(ctx); err != nil {
				log.Printf("purge sessions: %v", err)
			}
		}
	}
}
