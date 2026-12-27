package core

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// handleListUsers backs the "Användare" page: everyone who has signed in or
// was added by an administrator, with sign-in state and running sessions.
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.db.ListUsers(r.Context())
	if err != nil {
		s.internalError(w, "list users", err)
		return
	}
	active := s.activeByUser(r.Context())
	for _, u := range users {
		u.ActiveSessions = active[u.ID]
	}
	writeJSON(w, http.StatusOK, users)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

func (s *Server) handleListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.db.ListRoles(r.Context())
	if err != nil {
		s.internalError(w, "list roles", err)
		return
	}
	writeJSON(w, http.StatusOK, roles)
}

func (s *Server) handleSaveRole(w http.ResponseWriter, r *http.Request) {
	var role Role
	if err := readJSON(r, &role); err != nil || strings.TrimSpace(role.Name) == "" {
		writeError(w, http.StatusBadRequest, tr(r, "role.nameRequired"))
		return
	}
	role.Name = strings.TrimSpace(role.Name)
	role.ID, role.Key = 0, ""
	if r.Method == http.MethodPut {
		id, ok := pathID(r)
		if !ok {
			writeError(w, http.StatusBadRequest, tr(r, "role.invalidId"))
			return
		}
		role.ID = id
	}
	if err := s.db.SaveRole(r.Context(), &role); err != nil {
		var me *mysql.MySQLError
		switch {
		case errors.Is(err, errLastAdmin):
			writeError(w, http.StatusConflict, tr(r, "role.lastAdmin"))
		case errors.As(err, &me) && me.Number == 1452:
			writeError(w, http.StatusBadRequest, tr(r, "group.unknown"))
		default:
			s.internalError(w, "save role", err)
		}
		return
	}
	log.Printf("role %q saved by %s", role.Name, UserFrom(r.Context()).Label())
	writeJSON(w, http.StatusOK, map[string]any{"id": role.ID})
}

func (s *Server) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, tr(r, "role.invalidId"))
		return
	}
	if err := s.db.DeleteRole(r.Context(), id); err != nil {
		if errors.Is(err, errLastAdmin) {
			writeError(w, http.StatusConflict, tr(r, "role.lastAdmin"))
			return
		}
		s.internalError(w, "delete role", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, tr(r, "user.invalidId"))
		return
	}
	if id == UserFrom(r.Context()).ID {
		writeError(w, http.StatusConflict, tr(r, "user.cannotDeleteSelf"))
		return
	}
	if err := s.db.DeleteUser(r.Context(), id); err != nil {
		s.internalError(w, "delete user", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
