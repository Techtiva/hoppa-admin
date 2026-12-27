package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"time"
)

// Prefs are a technician's personal display settings. New fields must
// default to the old behaviour, since stored JSON is decoded onto defaultPrefs.
type Prefs struct {
	Language        string `json:"language"` // interface language; empty: the organisation's default
	LogShowDevice   bool   `json:"log_show_device"`
	LogShowUser     bool   `json:"log_show_user"`
	LogShowIP       bool   `json:"log_show_ip"`
	LogShowDuration bool   `json:"log_show_duration"`
	LogShowData     bool   `json:"log_show_data"`
}

var languageRe = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

func defaultPrefs() Prefs {
	return Prefs{LogShowDevice: true, LogShowUser: true, LogShowIP: true, LogShowDuration: true, LogShowData: true}
}

func (db *DB) GetPrefs(ctx context.Context, userID int64) (Prefs, error) {
	p := defaultPrefs()
	var raw string
	err := db.QueryRowContext(ctx, `SELECT prefs FROM user_prefs WHERE user_id=?`, userID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		log.Printf("prefs of user %d unreadable, using defaults: %v", userID, err)
		return defaultPrefs(), nil
	}
	return p, nil
}

func (db *DB) SavePrefs(ctx context.Context, userID int64, p Prefs) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO user_prefs (user_id, prefs) VALUES (?,?)
		ON DUPLICATE KEY UPDATE prefs=VALUES(prefs)`, userID, string(raw))
	return err
}

// FavoriteIDs returns the devices a technician marked as favourites.
func (db *DB) FavoriteIDs(ctx context.Context, userID int64) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT device_id FROM user_favorites WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (db *DB) SetFavorite(ctx context.Context, userID int64, deviceID string, on bool) error {
	var err error
	if on {
		_, err = db.ExecContext(ctx, `INSERT IGNORE INTO user_favorites (user_id, device_id, created_at)
			VALUES (?,?,UTC_TIMESTAMP())`, userID, deviceID)
	} else {
		_, err = db.ExecContext(ctx, `DELETE FROM user_favorites WHERE user_id=? AND device_id=?`, userID, deviceID)
	}
	return err
}

// PurgeInactiveDevices removes devices that have not been seen for the given
// number of days. Their agents, if still installed, register again with a new ID.
func (db *DB) PurgeInactiveDevices(ctx context.Context, days int) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM devices
		WHERE COALESCE(last_seen, created_at) < UTC_TIMESTAMP() - INTERVAL ? DAY`, days)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// deviceRetentionLoop reads the retention (Administration > General) at every run; 0 keeps devices.
func (db *DB) deviceRetentionLoop(ctx context.Context, retention func() int) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		if days := retention(); days > 0 {
			if n, err := db.PurgeInactiveDevices(ctx, days); err != nil {
				log.Printf("remove inactive devices: %v", err)
			} else if n > 0 {
				log.Printf("removed %d device(s) not seen for %d days", n, days)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) handleGetPrefs(w http.ResponseWriter, r *http.Request) {
	p, err := s.db.GetPrefs(r.Context(), UserFrom(r.Context()).ID)
	if err != nil {
		s.internalError(w, "get prefs", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleSavePrefs(w http.ResponseWriter, r *http.Request) {
	p := defaultPrefs()
	if err := readJSON(r, &p); err != nil || (p.Language != "" && !languageRe.MatchString(p.Language)) {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	if err := s.db.SavePrefs(r.Context(), UserFrom(r.Context()).ID, p); err != nil {
		s.internalError(w, "save prefs", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleAddFavorite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.visibleDevice(w, r, id); !ok {
		return
	}
	if err := s.db.SetFavorite(r.Context(), UserFrom(r.Context()).ID, id, true); err != nil {
		s.internalError(w, "add favorite", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRemoveFavorite needs no visibility check: it only touches the caller's own list.
func (s *Server) handleRemoveFavorite(w http.ResponseWriter, r *http.Request) {
	if err := s.db.SetFavorite(r.Context(), UserFrom(r.Context()).ID, r.PathValue("id"), false); err != nil {
		s.internalError(w, "remove favorite", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
