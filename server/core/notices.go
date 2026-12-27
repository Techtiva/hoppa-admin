package core

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hoppa-admin/libs/proto"
)

const maxNoticeLength = 500

// NoticeRow is a sent "Driftinformation" message as listed in the console.
type NoticeRow struct {
	ID            int64      `json:"id"`
	Body          string     `json:"body"`
	AllClients    bool       `json:"all_clients"`
	Groups        []int64    `json:"groups"`
	From          string     `json:"from"`
	CreatedByName string     `json:"created_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	RevokedAt     *time.Time `json:"revoked_at"`
	Delivered     int        `json:"delivered"`
}

func (n *NoticeRow) wire() proto.Notice {
	return proto.Notice{ID: n.ID, Body: n.Body, From: n.From, SentAt: n.CreatedAt, ExpiresAt: n.ExpiresAt}
}

// reaches reports whether the notice is meant for a device in groupID.
func (n *NoticeRow) reaches(groupID *int64) bool {
	return n.AllClients || (groupID != nil && slices.Contains(n.Groups, *groupID))
}

func (db *DB) CreateNotice(ctx context.Context, n *NoticeRow, userID int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO notices (body, all_clients, from_label, created_by, created_by_name, created_at, expires_at)
		VALUES (?,?,?,?,?,?,?)`, n.Body, n.AllClients, trunc(n.From, 255), userID, trunc(n.CreatedByName, 255), n.CreatedAt, n.ExpiresAt)
	if err != nil {
		return err
	}
	if n.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	for _, g := range n.Groups {
		if _, err := tx.ExecContext(ctx, `INSERT INTO notice_groups (notice_id, group_id) VALUES (?,?)`, n.ID, g); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// listNotices returns notices, newest first; active limits it to those
// that are neither withdrawn nor expired.
func (db *DB) listNotices(ctx context.Context, active bool, limit int) ([]*NoticeRow, error) {
	q := `SELECT n.id, n.body, n.all_clients, n.from_label, n.created_by_name, n.created_at, n.expires_at, n.revoked_at,
		(SELECT COUNT(*) FROM notice_deliveries d WHERE d.notice_id = n.id) FROM notices n`
	if active {
		q += ` WHERE n.revoked_at IS NULL AND n.expires_at > UTC_TIMESTAMP()`
	}
	q += ` ORDER BY n.created_at DESC LIMIT ?`
	rows, err := db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*NoticeRow{}
	byID := map[int64]*NoticeRow{}
	for rows.Next() {
		var n NoticeRow
		var revoked sql.NullTime
		if err := rows.Scan(&n.ID, &n.Body, &n.AllClients, &n.From, &n.CreatedByName, &n.CreatedAt, &n.ExpiresAt,
			&revoked, &n.Delivered); err != nil {
			return nil, err
		}
		if revoked.Valid {
			n.RevokedAt = &revoked.Time
		}
		n.Groups = []int64{}
		out = append(out, &n)
		byID[n.ID] = &n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	gr, err := db.QueryContext(ctx, `SELECT notice_id, group_id FROM notice_groups`)
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	for gr.Next() {
		var nid, gid int64
		if err := gr.Scan(&nid, &gid); err != nil {
			return nil, err
		}
		if n := byID[nid]; n != nil {
			n.Groups = append(n.Groups, gid)
		}
	}
	return out, gr.Err()
}

func (db *DB) RevokeNotice(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `UPDATE notices SET revoked_at=UTC_TIMESTAMP() WHERE id=? AND revoked_at IS NULL`, id)
	return err
}

func (db *DB) RecordNoticeDelivery(ctx context.Context, noticeID int64, deviceID string) error {
	_, err := db.ExecContext(ctx, `INSERT IGNORE INTO notice_deliveries (notice_id, device_id, delivered_at)
		VALUES (?,?,UTC_TIMESTAMP())`, noticeID, deviceID)
	return err
}

// ---- Delivery ----------------------------------------------------------------

// deviceGroups maps device IDs to their client group.
func (h *Hub) deviceGroups(ctx context.Context) map[string]*int64 {
	devs, err := h.db.ListDevices(ctx)
	if err != nil {
		log.Printf("notices: list devices: %v", err)
		return nil
	}
	out := make(map[string]*int64, len(devs))
	for _, d := range devs {
		out[d.ID] = d.GroupID
	}
	return out
}

// SendNotice delivers a notice to the connected agents it is meant for and
// returns how many that were. Offline agents get it when they connect.
func (h *Hub) SendNotice(ctx context.Context, n *NoticeRow) int {
	groups := h.deviceGroups(ctx)
	msg := proto.Control{Type: proto.TypeNotice, Notice: ptr(n.wire())}
	sent := 0
	for _, c := range h.connections() {
		if !n.reaches(groups[c.id]) {
			continue
		}
		if err := c.send(msg); err != nil {
			log.Printf("notice %d to %s: %v", n.ID, c.id, err)
			continue
		}
		sent++
	}
	return sent
}

// RevokeNotice tells all connected agents to close a notice.
func (h *Hub) RevokeNotice(id int64) {
	for _, c := range h.connections() {
		if err := c.send(proto.Control{Type: proto.TypeNoticeRevoke, NoticeID: id}); err != nil {
			log.Printf("revoke notice %d to %s: %v", id, c.id, err)
		}
	}
}

// sendActiveNotices catches up an agent that just connected.
func (h *Hub) sendActiveNotices(c *agentConn) {
	ctx := context.Background()
	notices, err := h.db.listNotices(ctx, true, 50)
	if err != nil || len(notices) == 0 {
		if err != nil {
			log.Printf("notices for %s: %v", c.id, err)
		}
		return
	}
	d, err := h.db.GetDevice(ctx, c.id)
	if err != nil {
		return
	}
	for _, n := range notices {
		if n.reaches(d.GroupID) {
			if err := c.send(proto.Control{Type: proto.TypeNotice, Notice: ptr(n.wire())}); err != nil {
				return
			}
		}
	}
}

func (h *Hub) connections() []*agentConn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*agentConn, 0, len(h.agents))
	for _, c := range h.agents {
		out = append(out, c)
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// ---- API (administrators only) ---------------------------------------------

func (s *Server) handleListNotices(w http.ResponseWriter, r *http.Request) {
	notices, err := s.db.listNotices(r.Context(), false, 100)
	if err != nil {
		s.internalError(w, "list notices", err)
		return
	}
	writeJSON(w, http.StatusOK, notices)
}

// cleanNoticeBody keeps the text plain: no control characters except line
// breaks, so a message cannot be dressed up as something else.
func cleanNoticeBody(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, s)
}

func (s *Server) handleCreateNotice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Body       string  `json:"body"`
		AllClients bool    `json:"all_clients"`
		Groups     []int64 `json:"groups"`
		Hours      int     `json:"hours"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalid"))
		return
	}
	body := cleanNoticeBody(req.Body)
	if body == "" || utf8.RuneCountInString(body) > maxNoticeLength {
		writeError(w, http.StatusBadRequest, tr(r, "notice.length", "max", maxNoticeLength))
		return
	}
	if !req.AllClients && len(req.Groups) == 0 {
		writeError(w, http.StatusBadRequest, tr(r, "notice.noGroups"))
		return
	}
	if req.Hours < 1 || req.Hours > 72 {
		req.Hours = 8
	}
	u := UserFrom(r.Context())
	now := time.Now().UTC().Truncate(time.Second)
	n := &NoticeRow{
		Body: body, AllClients: req.AllClients, From: s.sys.get(r.Context()).NoticeFrom, CreatedByName: u.Label(),
		CreatedAt: now, ExpiresAt: now.Add(time.Duration(req.Hours) * time.Hour), Groups: []int64{},
	}
	if !n.AllClients {
		n.Groups = req.Groups
	}
	if err := s.db.CreateNotice(r.Context(), n, u.ID); err != nil {
		s.internalError(w, "create notice", err)
		return
	}
	sent := s.hub.SendNotice(r.Context(), n)
	sent += s.cluster.Broadcast(r.Context(), fmt.Sprintf("notices/%d/send", n.ID))
	log.Printf("notice %d sent by %s to %d connected client(s)", n.ID, u.Label(), sent)
	writeJSON(w, http.StatusCreated, map[string]any{"id": n.ID, "sent": sent})
}

func (s *Server) handleRevokeNotice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, tr(r, "request.invalidId"))
		return
	}
	if err := s.db.RevokeNotice(r.Context(), id); err != nil {
		s.internalError(w, "revoke notice", err)
		return
	}
	s.hub.RevokeNotice(id)
	s.cluster.Broadcast(r.Context(), fmt.Sprintf("notices/%d/revoke", id))
	log.Printf("notice %d withdrawn by %s", id, UserFrom(r.Context()).Label())
	w.WriteHeader(http.StatusNoContent)
}
