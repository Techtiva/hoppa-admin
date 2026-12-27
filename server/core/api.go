package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"hoppa-admin/libs/proto"
)

var pinRe = regexp.MustCompile(`^[0-9]{4,8}$`)

// handleRegister enrolls a new agent, authenticated by the shared enroll key.
// With agent certificates on, a certificate request is signed too; with them
// required, it must be there.
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req proto.RegisterRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	ip := clientIP(r, s.cfg.TrustProxy)
	sys := s.sys.get(r.Context())
	groupID, ok, err := s.enrollment(r.Context(), req.EnrollKey, sys)
	if err != nil {
		log.Printf("register device: %v", err)
		writeError(w, http.StatusInternalServerError, "registration failed")
		return
	}
	if !ok {
		log.Printf("agent registration with wrong enroll key from %s (%s)", ip, req.Info.Hostname)
		writeError(w, http.StatusForbidden, "invalid enroll key")
		return
	}
	certs := sys.AgentCerts
	if certs.Mode == certsRequired && req.CSR == "" {
		log.Printf("agent registration without certificate request from %s (%s) refused: certificates are required", ip, req.Info.Hostname)
		writeError(w, http.StatusForbidden, "this server requires agent certificates; update the agent")
		return
	}
	token := randToken(32)
	id, err := s.db.CreateDevice(r.Context(), req.Info, hashToken(token), ip)
	if err == nil && groupID != nil {
		err = s.db.SetDeviceGroup(r.Context(), id, groupID)
	}
	if err != nil {
		log.Printf("register device: %v", err)
		writeError(w, http.StatusInternalServerError, "registration failed")
		return
	}
	resp := proto.RegisterResponse{DeviceID: id, DeviceToken: token}
	if certs.Mode != certsOff && req.CSR != "" {
		if resp.Certificate, err = s.pki.issue(r.Context(), id, req.CSR, certLifetime(certs)); err != nil {
			_ = s.db.DeleteDevice(r.Context(), id)
			log.Printf("register device %s: certificate: %v", id, err)
			writeError(w, http.StatusBadRequest, "bad certificate request")
			return
		}
		resp.CA = s.pki.caPEM(r.Context())
	}
	log.Printf("agent registered: %s %s (%s)%s", id, req.Info.Hostname, ip, map[bool]string{true: " with certificate"}[resp.Certificate != ""])
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	sys := s.sys.get(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"id": u.ID, "name": u.Name, "email": u.Email, "role": u.RoleKey, "role_name": u.RoleName,
		"label": u.Label(), "auth_method": u.Method, "permissions": s.reportedPermissions(sys.AI, u),
		"version": proto.Version, "pin_reveal": sys.PINReveal,
		"setup": u.Setup, "local": u.Local, "username": u.Username, "roles": u.Roles,
		"ai_enabled": sys.AI.Enabled, "ai_screenshots": sys.AI.Enabled && sys.AI.Screenshots,
	})
}

// visibleDevice loads a device the user is allowed to see; it answers 404
// for devices outside the user's client groups so their IDs do not leak.
func (s *Server) visibleDevice(w http.ResponseWriter, r *http.Request, id string) (*Device, bool) {
	d, err := s.db.GetDevice(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !UserFrom(r.Context()).CanSee(d.GroupID)) {
		writeError(w, http.StatusNotFound, tr(r, "device.notFoundId"))
		return nil, false
	}
	if err != nil {
		s.internalError(w, "get device", err)
		return nil, false
	}
	return d, true
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	devs, err := s.db.ListDevices(r.Context())
	if err != nil {
		s.internalError(w, "list devices", err)
		return
	}
	u := UserFrom(r.Context())
	online := s.onlineIDs(r.Context())
	favorites, err := s.db.FavoriteIDs(r.Context(), u.ID)
	if err != nil {
		s.internalError(w, "list favorites", err)
		return
	}
	visible := devs[:0]
	for _, d := range devs {
		if u.CanSee(d.GroupID) {
			d.Online = online[d.ID]
			d.Favorite = favorites[d.ID]
			visible = append(visible, d)
		}
	}
	if r.URL.Query().Has("limit") {
		writeJSON(w, http.StatusOK, pageDevices(visible, r.URL.Query()))
		return
	}
	writeJSON(w, http.StatusOK, visible)
}

func (s *Server) handleUpdateDevice(w http.ResponseWriter, r *http.Request) {
	if !UserFrom(r.Context()).Perm.EditDevices {
		writeError(w, http.StatusForbidden, tr(r, "device.noEditPermission"))
		return
	}
	var req struct {
		Alias string `json:"alias"`
		Notes string `json:"notes"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if _, ok := s.visibleDevice(w, r, r.PathValue("id")); !ok {
		return
	}
	found, err := s.db.UpdateDevice(r.Context(), r.PathValue("id"), strings.TrimSpace(req.Alias), strings.TrimSpace(req.Notes))
	if err != nil {
		s.internalError(w, "update device", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, tr(r, "device.notFound"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSetDeviceGroup moves a device to a client group (administrators only).
func (s *Server) handleSetDeviceGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GroupID *int64 `json:"group_id"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if err := s.db.SetDeviceGroup(r.Context(), r.PathValue("id"), req.GroupID); err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1452 {
			writeError(w, http.StatusBadRequest, tr(r, "group.unknown"))
			return
		}
		s.internalError(w, "set device group", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.db.DeleteDevice(r.Context(), id); err != nil {
		s.internalError(w, "delete device", err)
		return
	}
	s.hub.Disconnect(id)
	log.Printf("device %s deleted by %s", id, UserFrom(r.Context()).Label())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	gs, err := s.db.ListGroups(r.Context())
	if err != nil {
		s.internalError(w, "list groups", err)
		return
	}
	if u := UserFrom(r.Context()); !u.Perm.AllDevices {
		visible := gs[:0]
		for _, g := range gs {
			if u.CanSee(&g.ID) {
				visible = append(visible, g)
			}
		}
		gs = visible
	}
	writeJSON(w, http.StatusOK, gs)
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, tr(r, "group.nameRequired"))
		return
	}
	id, err := s.db.CreateGroup(r.Context(), strings.TrimSpace(req.Name))
	if err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 {
			writeError(w, http.StatusConflict, tr(r, "group.nameTaken"))
			return
		}
		s.internalError(w, "create group", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) handleRenameGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		Name string `json:"name"`
	}
	if err != nil || readJSON(r, &req) != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, tr(r, "group.nameRequired"))
		return
	}
	if err := s.db.RenameGroup(r.Context(), id, strings.TrimSpace(req.Name)); err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 {
			writeError(w, http.StatusConflict, tr(r, "group.nameTaken"))
			return
		}
		s.internalError(w, "rename group", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "group.invalidId"))
		return
	}
	if err := s.db.DeleteGroup(r.Context(), id); err != nil {
		s.internalError(w, "delete group", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleConnect asks an agent to accept a session with the given PIN.
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	var req struct {
		DeviceID string `json:"device_id"`
		PIN      string `json:"pin"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	id := digitsOnly(req.DeviceID)
	pin := strings.TrimSpace(req.PIN)
	if len(id) != 9 {
		writeError(w, http.StatusBadRequest, tr(r, "connect.idDigits"))
		return
	}
	if !pinRe.MatchString(pin) {
		writeError(w, http.StatusBadRequest, tr(r, "connect.pinDigits"))
		return
	}
	userKey := fmt.Sprintf("user:%d", u.ID)
	for _, key := range []string{"dev:" + id, userKey} {
		if ok, wait := s.pinLimit.Allowed(key); !ok {
			writeError(w, http.StatusTooManyRequests, tr(r, "connect.locked", "minutes", int(math.Ceil(wait.Minutes()))))
			return
		}
	}
	if !u.Perm.Connect {
		writeError(w, http.StatusForbidden, tr(r, "connect.noPermission"))
		return
	}
	if _, ok := s.visibleDevice(w, r, id); !ok {
		return
	}
	if !s.hub.Online(id) {
		writeError(w, http.StatusConflict, tr(r, "device.offline"))
		return
	}

	sid := randHex(16)
	ip := clientIP(r, s.cfg.TrustProxy)
	if err := s.db.LogSessionStart(r.Context(), sid, id, u, ip); err != nil {
		s.internalError(w, "log session", err)
		return
	}
	if err := s.cluster.ClaimSession(r.Context(), sid); err != nil {
		s.internalError(w, "claim session", err)
		return
	}
	agentKey := randToken(32)
	s.relay.Create(sid, id, agentKey, u.ID)

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	resp, err := s.hub.RequestSession(ctx, id, proto.Control{
		SID: sid, PIN: pin, AgentKey: agentKey, Technician: u.Label(),
	})
	switch {
	case errors.Is(err, ErrOffline):
		s.relay.Cancel(sid, "offline")
		writeError(w, http.StatusConflict, tr(r, "connect.disconnected"))
		return
	case err != nil:
		s.relay.Cancel(sid, "no_answer")
		writeError(w, http.StatusGatewayTimeout, tr(r, "connect.noAnswer"))
		return
	case !resp.OK && resp.Error == proto.ErrBadPIN:
		s.pinLimit.Fail("dev:" + id)
		s.pinLimit.Fail(userKey)
		s.relay.Cancel(sid, "wrong_pin")
		log.Printf("wrong PIN for %s by %s from %s", id, u.Label(), ip)
		writeError(w, http.StatusForbidden, tr(r, "connect.wrongPin"))
		return
	case !resp.OK:
		s.relay.Cancel(sid, "rejected")
		msg := tr(r, "connect.failed")
		if resp.Error == proto.ErrNoDesktop {
			msg = tr(r, "connect.noDesktop")
		}
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	s.pinLimit.Reset("dev:" + id)
	s.pinLimit.Reset(userKey)
	log.Printf("session %s: %s -> %s accepted", sid, u.Label(), id)
	writeJSON(w, http.StatusOK, map[string]string{"sid": sid})
}

func (s *Server) handleSessionLog(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	var userID int64
	if !u.Perm.ViewAllSessions || r.URL.Query().Get("mine") == "1" {
		userID = u.ID
	}
	q := r.URL.Query()
	f := SessionLogFilter{UserID: userID, DeviceID: digitsOnly(q.Get("device"))}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	if f.Offset, _ = strconv.Atoi(q.Get("offset")); f.Offset < 0 {
		f.Offset = 0
	}
	for _, st := range strings.Split(q.Get("status"), ",") {
		if st = strings.TrimSpace(st); st != "" && len(f.Statuses) < 20 {
			f.Statuses = append(f.Statuses, st)
		}
	}
	entries, total, err := s.db.ListSessionLog(r.Context(), f)
	if err != nil {
		s.internalError(w, "session log", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "total": total})
}

func (s *Server) internalError(w http.ResponseWriter, what string, err error) {
	log.Printf("%s: %v", what, err)
	// No request here (29 callers); the generic message uses the organisation's default language.
	writeError(w, http.StatusInternalServerError, trLang(defaultLanguage, "request.internal"))
}

// handleRevealPIN returns the current PIN of an online device, so a
// technician can connect when the user cannot find it. Every lookup is
// written to the session log.
func (s *Server) handleRevealPIN(w http.ResponseWriter, r *http.Request) {
	if !s.sys.get(r.Context()).PINReveal {
		writeError(w, http.StatusForbidden, tr(r, "pin.revealDisabled"))
		return
	}
	u := UserFrom(r.Context())
	id := r.PathValue("id")
	if !u.Perm.RevealPIN {
		writeError(w, http.StatusForbidden, tr(r, "pin.noPermission"))
		return
	}
	if _, ok := s.visibleDevice(w, r, id); !ok {
		return
	}
	pin, ok := s.hub.PIN(id)
	if !ok {
		writeError(w, http.StatusConflict, tr(r, "device.offline"))
		return
	}
	ip := clientIP(r, s.cfg.TrustProxy)
	if err := s.db.LogPINReveal(r.Context(), id, u, ip); err != nil {
		s.internalError(w, "log pin reveal", err)
		return
	}
	log.Printf("PIN of %s revealed to %s from %s", id, u.Label(), ip)
	writeJSON(w, http.StatusOK, map[string]string{"pin": pin})
}
