package core

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Several server nodes can share one database behind a load balancer.
// Agent control channels and relays live in the memory of one node, so each
// node publishes what it owns in the database, and a request that reaches the
// wrong node is proxied to the owner over the private network. Without
// NODE_ID the cluster is nil and every hook below is a no-op.

const (
	clusterHeartbeat = 10 * time.Second
	// A node counts as down after 30 s without a heartbeat.
	liveNode = `n.heartbeat_at > UTC_TIMESTAMP() - INTERVAL 30 SECOND`

	hdrNodeKey   = "X-Hoppa-Node-Key"
	hdrForwarded = "X-Hoppa-Forwarded-By"
	hdrClientIP  = "X-Hoppa-Client-IP"
)

var clusterSchema = []string{
	`CREATE TABLE IF NOT EXISTS cluster_nodes (
		node_id VARCHAR(64) PRIMARY KEY,
		internal_url VARCHAR(255) NOT NULL,
		heartbeat_at DATETIME NOT NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`CREATE TABLE IF NOT EXISTS agent_presence (
		device_id CHAR(9) PRIMARY KEY,
		node_id VARCHAR(64) NOT NULL,
		connected_at DATETIME NOT NULL,
		KEY idx_presence_node (node_id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	`ALTER TABLE session_log ADD COLUMN IF NOT EXISTS node_id VARCHAR(64) NULL`,
}

// Cluster is this node's view of the other nodes.
type Cluster struct {
	db      *DB
	nodeID  string
	selfURL string
	key     string
	client  *http.Client

	mu      sync.Mutex
	proxies map[string]*httputil.ReverseProxy
}

// NewCluster migrates the cluster tables, registers this node, closes the
// sessions it left open before a restart and starts the heartbeat.
func NewCluster(ctx context.Context, cfg *Config, db *DB) (*Cluster, error) {
	for _, stmt := range clusterSchema {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return nil, fmt.Errorf("migrate cluster: %w", err)
		}
	}
	c := &Cluster{
		db: db, nodeID: cfg.NodeID, selfURL: cfg.NodeURL, key: cfg.InternalKey,
		client:  &http.Client{Timeout: 5 * time.Second},
		proxies: map[string]*httputil.ReverseProxy{},
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM agent_presence WHERE node_id=?`, c.nodeID); err != nil {
		return nil, fmt.Errorf("clear presence: %w", err)
	}
	if n, err := c.closeSessions(ctx, `node_id=?`, c.nodeID); err != nil {
		log.Printf("close interrupted sessions: %v", err)
	} else if n > 0 {
		log.Printf("marked %d session(s) from before the restart as interrupted", n)
	}
	if err := c.beat(ctx); err != nil {
		return nil, fmt.Errorf("register node: %w", err)
	}
	go c.heartbeatLoop(ctx)
	log.Printf("cluster node %s (%s)", c.nodeID, c.selfURL)
	return c, nil
}

func (c *Cluster) beat(ctx context.Context) error {
	_, err := c.db.ExecContext(ctx, `INSERT INTO cluster_nodes (node_id, internal_url, heartbeat_at)
		VALUES (?,?,UTC_TIMESTAMP()) ON DUPLICATE KEY UPDATE internal_url=VALUES(internal_url), heartbeat_at=VALUES(heartbeat_at)`,
		c.nodeID, c.selfURL)
	return err
}

func (c *Cluster) heartbeatLoop(ctx context.Context) {
	t := time.NewTicker(clusterHeartbeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			_, _ = c.db.ExecContext(context.Background(), `DELETE FROM agent_presence WHERE node_id=?`, c.nodeID)
			return
		case <-t.C:
		}
		if err := c.beat(ctx); err != nil {
			log.Printf("cluster heartbeat: %v", err)
			continue
		}
		// Sessions of a node that has been gone for a while cannot be running.
		if _, err := c.closeSessions(ctx, `node_id IN (SELECT node_id FROM cluster_nodes
			WHERE heartbeat_at < UTC_TIMESTAMP() - INTERVAL 120 SECOND)`); err != nil {
			log.Printf("close sessions of lost nodes: %v", err)
		}
	}
}

func (c *Cluster) closeSessions(ctx context.Context, where string, args ...any) (int64, error) {
	res, err := c.db.ExecContext(ctx, `UPDATE session_log SET status='interrupted', ended_at=UTC_TIMESTAMP()
		WHERE ended_at IS NULL AND status IN ('requested','active') AND `+where, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// AgentOnline records that the agent's control channel is on this node.
func (c *Cluster) AgentOnline(id string) {
	if c == nil {
		return
	}
	if _, err := c.db.ExecContext(context.Background(), `REPLACE INTO agent_presence (device_id, node_id, connected_at)
		VALUES (?,?,UTC_TIMESTAMP())`, id, c.nodeID); err != nil {
		log.Printf("presence %s: %v", id, err)
	}
}

// AgentOffline removes the presence row unless the agent already moved on to another node.
func (c *Cluster) AgentOffline(id string) {
	if c == nil {
		return
	}
	if _, err := c.db.ExecContext(context.Background(), `DELETE FROM agent_presence WHERE device_id=? AND node_id=?`,
		id, c.nodeID); err != nil {
		log.Printf("presence %s: %v", id, err)
	}
}

// ClaimSession marks a relay session as living on this node.
func (c *Cluster) ClaimSession(ctx context.Context, sid string) error {
	if c == nil {
		return nil
	}
	_, err := c.db.ExecContext(ctx, `UPDATE session_log SET node_id=? WHERE id=?`, c.nodeID, sid)
	return err
}

// OnlineIDs returns the devices connected to any live node.
func (c *Cluster) OnlineIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT p.device_id FROM agent_presence p
		JOIN cluster_nodes n ON n.node_id = p.node_id WHERE `+liveNode)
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

// ActiveByUser counts connected sessions per technician on all live nodes.
func (c *Cluster) ActiveByUser(ctx context.Context) (map[int64]int, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT s.user_id, COUNT(*) FROM session_log s
		JOIN cluster_nodes n ON n.node_id = s.node_id
		WHERE s.status='active' AND s.ended_at IS NULL AND s.user_id IS NOT NULL AND `+liveNode+` GROUP BY s.user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// ownerOf returns the internal URL of the live node other than this one
// that owns the row, or "" when it is this node, unknown or down.
func (c *Cluster) ownerOf(ctx context.Context, query string, arg string) string {
	var u string
	err := c.db.QueryRowContext(ctx, query+` AND n.node_id <> ? AND `+liveNode, arg, c.nodeID).Scan(&u)
	if err != nil && err != sql.ErrNoRows {
		log.Printf("cluster lookup: %v", err)
	}
	return u
}

func (c *Cluster) agentOwner(ctx context.Context, deviceID string) string {
	return c.ownerOf(ctx, `SELECT n.internal_url FROM agent_presence p
		JOIN cluster_nodes n ON n.node_id = p.node_id WHERE p.device_id = ?`, deviceID)
}

func (c *Cluster) sessionOwner(ctx context.Context, sid string) string {
	return c.ownerOf(ctx, `SELECT n.internal_url FROM session_log s
		JOIN cluster_nodes n ON n.node_id = s.node_id WHERE s.id = ?`, sid)
}

// fromPeer reports whether another node sent this request.
func (c *Cluster) fromPeer(r *http.Request) bool {
	return r.Header.Get(hdrForwarded) != "" && constantTimeEqual(r.Header.Get(hdrNodeKey), c.key)
}

// forward proxies the request (WebSockets included) to another node. The
// session cookie goes along, so the peer authenticates the technician itself.
func (c *Cluster) forward(w http.ResponseWriter, r *http.Request, nodeURL, clientIP string) {
	c.mu.Lock()
	p := c.proxies[nodeURL]
	if p == nil {
		target, err := url.Parse(nodeURL)
		if err != nil {
			c.mu.Unlock()
			log.Printf("cluster: bad node URL %q: %v", nodeURL, err)
			writeError(w, http.StatusBadGateway, tr(r, "cluster.unreachable"))
			return
		}
		p = &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(target)
				pr.Out.Host = pr.In.Host // keeps the same-origin check on the peer working
				pr.Out.Header.Set("X-Forwarded-For", pr.In.Header.Get(hdrClientIP))
				pr.Out.Header.Del(hdrClientIP)
				pr.Out.Header.Set(hdrNodeKey, c.key)
				pr.Out.Header.Set(hdrForwarded, c.nodeID)
			},
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				log.Printf("cluster: forward %s to %s: %v", r.URL.Path, nodeURL, err)
				writeError(w, http.StatusBadGateway, tr(r, "cluster.unreachable"))
			},
		}
		c.proxies[nodeURL] = p
	}
	c.mu.Unlock()
	r.Header.Set(hdrClientIP, clientIP)
	p.ServeHTTP(w, r)
}

// Broadcast POSTs to /internal/cluster/<path> on every other live node and
// returns the sum of the "sent" counts they report.
func (c *Cluster) Broadcast(ctx context.Context, path string) int {
	if c == nil {
		return 0
	}
	rows, err := c.db.QueryContext(ctx, `SELECT n.internal_url FROM cluster_nodes n WHERE n.node_id <> ? AND `+liveNode, c.nodeID)
	if err != nil {
		log.Printf("cluster broadcast: %v", err)
		return 0
	}
	var urls []string
	for rows.Next() {
		var u string
		if rows.Scan(&u) == nil {
			urls = append(urls, u)
		}
	}
	rows.Close()

	total := 0
	for _, u := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(u, "/")+"/internal/cluster/"+path, nil)
		if err != nil {
			continue
		}
		req.Header.Set(hdrNodeKey, c.key)
		req.Header.Set(hdrForwarded, c.nodeID)
		resp, err := c.client.Do(req)
		if err != nil {
			log.Printf("cluster broadcast %s to %s: %v", path, u, err)
			continue
		}
		var out struct {
			Sent int `json:"sent"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out)
		resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			log.Printf("cluster broadcast %s to %s: %s", path, u, resp.Status)
			continue
		}
		total += out.Sent
	}
	return total
}

// ---- Server hooks ------------------------------------------------------------

// onAgentNode runs next here, or proxies the request to the node that holds
// the agent's control channel.
func (s *Server) onAgentNode(deviceID func(*http.Request) string, next http.HandlerFunc) http.HandlerFunc {
	if s.cluster == nil {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.cluster.fromPeer(r) {
			if id := deviceID(r); id != "" && !s.hub.Online(id) {
				if owner := s.cluster.agentOwner(r.Context(), id); owner != "" {
					s.cluster.forward(w, r, owner, clientIP(r, s.cfg.TrustProxy))
					return
				}
			}
		}
		next(w, r)
	}
}

// onSessionNode runs next here, or proxies the relay WebSocket to the node
// that created the session.
func (s *Server) onSessionNode(next http.HandlerFunc) http.HandlerFunc {
	if s.cluster == nil {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		sid := r.URL.Query().Get("sid")
		if sid != "" && !s.cluster.fromPeer(r) && s.relay.get(sid) == nil {
			if owner := s.cluster.sessionOwner(r.Context(), sid); owner != "" {
				s.cluster.forward(w, r, owner, clientIP(r, s.cfg.TrustProxy))
				return
			}
		}
		next(w, r)
	}
}

func pathDeviceID(r *http.Request) string { return r.PathValue("id") }

// bodyDeviceID reads device_id from a JSON body and puts the body back.
func bodyDeviceID(r *http.Request) string {
	b, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	r.Body = io.NopCloser(bytes.NewReader(b))
	if err != nil {
		return ""
	}
	var req struct {
		DeviceID string `json:"device_id"`
	}
	if json.Unmarshal(b, &req) != nil {
		return ""
	}
	return digitsOnly(req.DeviceID)
}

func (s *Server) onlineIDs(ctx context.Context) map[string]bool {
	local := s.hub.OnlineIDs()
	if s.cluster == nil {
		return local
	}
	all, err := s.cluster.OnlineIDs(ctx)
	if err != nil {
		log.Printf("cluster online: %v", err)
		return local
	}
	for id := range local {
		all[id] = true
	}
	return all
}

func (s *Server) activeByUser(ctx context.Context) map[int64]int {
	if s.cluster == nil {
		return s.relay.ActiveByUser()
	}
	active, err := s.cluster.ActiveByUser(ctx)
	if err != nil {
		log.Printf("cluster active sessions: %v", err)
		return s.relay.ActiveByUser()
	}
	return active
}

// handleClusterNotice pushes a notice another node created to this node's agents.
func (s *Server) handleClusterNotice(w http.ResponseWriter, r *http.Request) {
	if !s.cluster.fromPeer(r) {
		writeError(w, http.StatusUnauthorized, "invalid node key")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	notices, err := s.db.listNotices(r.Context(), true, 50)
	if err != nil {
		s.internalError(w, "cluster notice", err)
		return
	}
	for _, n := range notices {
		if n.ID == id {
			writeJSON(w, http.StatusOK, map[string]int{"sent": s.hub.SendNotice(r.Context(), n)})
			return
		}
	}
	writeError(w, http.StatusNotFound, "notice not active")
}

func (s *Server) handleClusterNoticeRevoke(w http.ResponseWriter, r *http.Request) {
	if !s.cluster.fromPeer(r) {
		writeError(w, http.StatusUnauthorized, "invalid node key")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	s.hub.RevokeNotice(id)
	writeJSON(w, http.StatusOK, map[string]int{"sent": 0})
}
