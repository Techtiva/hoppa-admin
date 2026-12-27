// Package core implements the Hoppa central server: agent rendezvous,
// session relay, address book API and sign-in (local, LDAP, SAML, OIDC). The management web UI is
// the separate Next.js app in web/.
package core

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"
)

// Server bundles all server components.
type Server struct {
	cfg      *Config
	db       *DB
	hub      *Hub
	relay    *Relay
	auth     *Auth
	pinLimit *Limiter
	cluster  *Cluster // nil on a single node
	sys      *systemStore
	pki      *agentPKI

	installerCache installerCache
}

func New(ctx context.Context, cfg *Config) (*Server, error) {
	LoadTranslations(cfg.BrandDir)
	db, err := OpenDB(ctx, cfg.DBDSN)
	if err != nil {
		return nil, err
	}
	var cluster *Cluster
	if cfg.NodeID != "" {
		// Only this node's sessions: the others are still running.
		if cluster, err = NewCluster(ctx, cfg, db); err != nil {
			return nil, err
		}
	} else if n, err := db.CloseInterruptedSessions(ctx); err != nil {
		log.Printf("close interrupted sessions: %v", err)
	} else if n > 0 {
		log.Printf("marked %d session(s) from before the restart as interrupted", n)
	}
	auth, err := NewAuth(ctx, cfg, db)
	if err != nil {
		return nil, err
	}
	go auth.purgeLoop(ctx)
	go auth.syncLoop(ctx)
	sys := newSystemStore(db, cfg.InternalKey)
	go db.deviceRetentionLoop(ctx, func() int { return sys.get(ctx).DeviceRetentionDays })
	go db.aiRetentionLoop(ctx, func() int { return sys.get(ctx).AI.RetentionDays })
	pki := newAgentPKI(db, cfg.InternalKey, cfg.BrandDir)
	hub := NewHub(db, cfg.TrustProxy)
	hub.cluster, hub.sys, hub.pki = cluster, sys, pki
	return &Server{
		cfg:      cfg,
		db:       db,
		hub:      hub,
		relay:    NewRelay(db, cfg),
		auth:     auth,
		pinLimit: NewLimiter(5, 15*time.Minute, 15*time.Minute),
		cluster:  cluster,
		sys:      sys,
		pki:      pki,
	}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	a := s.auth

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.PingContext(r.Context()); err != nil {
			writeError(w, http.StatusServiceUnavailable, "database unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok", "agents_online": len(s.hub.OnlineIDs()), "sessions": s.relay.ActiveCount(),
		})
	})

	// Agent endpoints (device token / enroll key / per-session key).
	mux.HandleFunc("POST /api/agent/register", s.handleRegister)
	mux.HandleFunc("GET /ws/agent", s.hub.HandleAgentWS)
	mux.HandleFunc("GET /ws/agent/session", s.onSessionNode(s.relay.HandleAgent))

	// Sign-in. The sign-in page itself (/login) is part of the Next.js console.
	mux.HandleFunc("GET /logout", a.HandleLogout)
	mux.HandleFunc("GET /api/core/auth/methods", a.HandleMethods)
	mux.HandleFunc("POST /api/core/auth/password", a.HandlePasswordLogin)
	mux.HandleFunc("POST /api/core/auth/ldap", a.HandleLDAPLogin)
	mux.HandleFunc("GET /saml/login", a.HandleSAMLLogin)
	mux.HandleFunc("GET /saml/", a.ServeSAML)
	mux.HandleFunc("POST /saml/", a.ServeSAML)
	// Reached only from the console container (Caddy does not route /internal).
	mux.HandleFunc("POST /internal/login", a.HandleInternalLogin)
	mux.HandleFunc("GET /internal/auth/oidc", a.HandleInternalOIDC)
	mux.HandleFunc("GET /internal/ai", s.handleInternalAI)
	if s.cluster != nil {
		mux.HandleFunc("POST /internal/cluster/notices/{id}/send", s.handleClusterNotice)
		mux.HandleFunc("POST /internal/cluster/notices/{id}/revoke", s.handleClusterNoticeRevoke)
	}

	// Technician API used by the Next.js console. /api/* outside /api/core
	// and /api/agent belongs to Next.js route handlers.
	mux.Handle("GET /api/core/me", a.API(s.handleMe))
	mux.Handle("POST /api/core/setup", a.API(s.HandleSetup))
	mux.Handle("POST /api/core/me/password", a.API(s.handleChangeOwnPassword))
	mux.Handle("GET /api/core/me/prefs", a.API(s.handleGetPrefs))
	mux.Handle("PUT /api/core/me/prefs", a.API(s.handleSavePrefs))
	mux.Handle("PUT /api/core/me/favorites/{id}", a.API(s.handleAddFavorite))
	mux.Handle("DELETE /api/core/me/favorites/{id}", a.API(s.handleRemoveFavorite))
	mux.Handle("GET /api/core/devices", a.API(s.handleListDevices))
	mux.Handle("PATCH /api/core/devices/{id}", a.API(s.handleUpdateDevice))
	mux.Handle("PUT /api/core/devices/{id}/group", a.Admin(s.handleSetDeviceGroup))
	mux.Handle("DELETE /api/core/devices/{id}", a.Admin(s.onAgentNode(pathDeviceID, s.handleDeleteDevice)))
	mux.Handle("GET /api/core/groups", a.API(s.handleListGroups))
	mux.Handle("POST /api/core/groups", a.Admin(s.handleCreateGroup))
	mux.Handle("PATCH /api/core/groups/{id}", a.Admin(s.handleRenameGroup))
	mux.Handle("DELETE /api/core/groups/{id}", a.Admin(s.handleDeleteGroup))
	mux.Handle("POST /api/core/connect", a.API(s.onAgentNode(bodyDeviceID, s.handleConnect)))
	mux.Handle("POST /api/core/devices/{id}/pin", a.API(s.onAgentNode(pathDeviceID, s.handleRevealPIN)))
	mux.Handle("GET /api/core/sessions", a.API(s.handleSessionLog))
	mux.Handle("GET /api/core/users", a.API(s.handleListUsers))

	// Driftinformation (administrators only).
	mux.Handle("GET /api/core/notices", a.Admin(s.handleListNotices))
	mux.Handle("POST /api/core/notices", a.Admin(s.handleCreateNotice))
	mux.Handle("POST /api/core/notices/{id}/revoke", a.Admin(s.handleRevokeNotice))

	// Administration.
	mux.Handle("GET /api/core/admin/roles", a.Admin(s.handleListRoles))
	mux.Handle("POST /api/core/admin/roles", a.Admin(s.handleSaveRole))
	mux.Handle("PUT /api/core/admin/roles/{id}", a.Admin(s.handleSaveRole))
	mux.Handle("DELETE /api/core/admin/roles/{id}", a.Admin(s.handleDeleteRole))
	mux.Handle("POST /api/core/admin/users", a.Admin(s.handleCreateUser))
	mux.Handle("PUT /api/core/admin/users/{id}/password", a.Admin(s.handleResetPassword))
	mux.Handle("GET /api/core/admin/system", a.Admin(s.handleGetSystemSettings))
	mux.Handle("GET /api/core/admin/agent-security", a.Admin(s.handleAgentSecurity))
	mux.Handle("GET /api/core/admin/enroll-key", a.Admin(s.handleRevealEnrollKey))
	mux.Handle("GET /api/core/admin/installers", a.Admin(s.handleListInstallers))
	mux.Handle("POST /api/core/admin/installers", a.Admin(s.handleSaveInstaller))
	mux.Handle("PUT /api/core/admin/installers/{id}", a.Admin(s.handleSaveInstaller))
	mux.Handle("DELETE /api/core/admin/installers/{id}", a.Admin(s.handleDeleteInstaller))
	mux.Handle("POST /api/core/admin/installers/{id}/token", a.Admin(s.handleNewInstallerToken))
	mux.Handle("GET /api/core/admin/installers/{id}/download", a.Admin(s.handleDownloadInstaller))
	mux.Handle("POST /api/core/admin/agent-release", a.Admin(s.handleUploadRelease))
	mux.Handle("GET /api/core/admin/agent-ca.pem", a.Admin(s.handleDownloadCA))
	mux.Handle("POST /api/core/devices/{id}/revoke-cert", a.Admin(s.onAgentNode(pathDeviceID, s.handleRevokeDeviceCert)))
	mux.Handle("PUT /api/core/admin/system", a.Admin(s.handleSaveSystemSettings))
	mux.Handle("GET /api/core/admin/auth", a.Admin(a.HandleGetAuthSettings))
	mux.Handle("PUT /api/core/admin/auth", a.Admin(a.HandleSaveAuthSettings))
	mux.Handle("POST /api/core/admin/auth/ldap/test", a.Admin(a.HandleTestLDAP))
	mux.Handle("POST /api/core/admin/auth/ldap/sync/preview", a.Admin(a.HandleSyncPreview))
	mux.Handle("POST /api/core/admin/auth/ldap/sync", a.Admin(a.HandleSyncNow))
	mux.Handle("POST /api/core/admin/auth/saml/test", a.Admin(a.HandleTestSAML))
	mux.Handle("PUT /api/core/admin/users/{id}", a.Admin(s.handleUpdateUser))
	mux.Handle("DELETE /api/core/admin/users/{id}", a.Admin(s.handleDeleteUser))
	mux.Handle("GET /ws/viewer", a.API(s.onSessionNode(s.relay.HandleViewer)))

	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// Run serves HTTP(S) until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:              s.cfg.ListenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		var err error
		if s.cfg.TLSCertFile != "" {
			log.Printf("listening on %s (TLS), public URL %s", s.cfg.ListenAddr, s.cfg.PublicURL)
			err = srv.ListenAndServeTLS(s.cfg.TLSCertFile, s.cfg.TLSKeyFile)
		} else {
			log.Printf("listening on %s (plain HTTP), public URL %s", s.cfg.ListenAddr, s.cfg.PublicURL)
			err = srv.ListenAndServe()
		}
		if !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
		close(errc)
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	return s.db.Close()
}
