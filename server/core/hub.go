package core

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"hoppa-admin/libs/proto"
)

var ErrOffline = errors.New("device is offline")

var upgrader = websocket.Upgrader{
	ReadBufferSize:  64 << 10,
	WriteBufferSize: 64 << 10,
	// The default CheckOrigin rejects cross-origin browser requests; agents
	// send no Origin header and are allowed.
}

// Hub tracks the control connections of all online agents.
type Hub struct {
	db         *DB
	sys        *systemStore
	pki        *agentPKI
	trustProxy bool
	mu         sync.RWMutex
	agents     map[string]*agentConn
	cluster    *Cluster
}

type agentConn struct {
	id       string
	ws       *websocket.Conn
	remoteIP string
	writeMu  sync.Mutex
	mu       sync.Mutex
	info     proto.DeviceInfo
	pin      string
	certOK   bool // proved a valid device certificate when it connected
	pending  map[string]chan proto.Control
	done     chan struct{}
	once     sync.Once
}

func NewHub(db *DB, trustProxy bool) *Hub {
	return &Hub{db: db, trustProxy: trustProxy, agents: map[string]*agentConn{}}
}

func (c *agentConn) send(m proto.Control) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.ws.WriteJSON(m)
}

func (c *agentConn) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.ws.Close()
	})
}

// Online reports whether the device currently has a control connection.
func (h *Hub) Online(id string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.agents[id] != nil
}

// OnlineIDs returns the set of online device IDs.
func (h *Hub) OnlineIDs() map[string]bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string]bool, len(h.agents))
	for id := range h.agents {
		out[id] = true
	}
	return out
}

// PIN returns the PIN an online agent last reported.
func (h *Hub) PIN(id string) (string, bool) {
	h.mu.RLock()
	c := h.agents[id]
	h.mu.RUnlock()
	if c == nil {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pin, c.pin != ""
}

// Disconnect drops the control connection of a device (e.g. after deletion).
func (h *Hub) Disconnect(id string) {
	h.mu.RLock()
	c := h.agents[id]
	h.mu.RUnlock()
	if c != nil {
		c.close()
	}
}

// HandleAgentWS serves the long-lived agent control channel.
func (h *Hub) HandleAgentWS(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get("X-Device-Id")
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if id == "" || token == "" {
		http.Error(w, "missing credentials", http.StatusUnauthorized)
		return
	}
	ok, err := h.db.AuthenticateDevice(r.Context(), id, hashToken(token))
	if err != nil {
		log.Printf("agent auth %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "unknown device or bad token", http.StatusUnauthorized)
		return
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 20)
	c := &agentConn{
		id:       id,
		ws:       ws,
		remoteIP: clientIP(r, h.trustProxy),
		pending:  map[string]chan proto.Control{},
		done:     make(chan struct{}),
	}

	// Agents with a certificate sign this nonce in their hello; older agents ignore it.
	nonce := randToken(16)
	_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := ws.WriteJSON(proto.Control{Type: proto.TypeChallenge, Nonce: nonce}); err != nil {
		_ = ws.Close()
		return
	}
	_ = ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	var hello proto.Control
	if err := ws.ReadJSON(&hello); err != nil || hello.Type != proto.TypeHello || hello.Info == nil {
		_ = ws.Close()
		return
	}
	if !h.checkProof(r.Context(), c, hello, nonce) {
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "certificate required"),
			time.Now().Add(5*time.Second))
		_ = ws.Close()
		return
	}
	c.info = *hello.Info
	if err := h.db.UpdateDeviceInfo(context.Background(), id, c.info, c.remoteIP); err != nil {
		log.Printf("update device %s: %v", id, err)
	}

	h.mu.Lock()
	if old := h.agents[id]; old != nil {
		old.close()
	}
	h.agents[id] = c
	h.mu.Unlock()
	h.cluster.AgentOnline(id)
	log.Printf("agent online: %s %s (%s, user %q, v%s)", id, c.info.Hostname, c.remoteIP, c.info.User, c.info.Version)

	go h.keepalive(c)
	go h.sendActiveNotices(c)
	h.readLoop(c)

	h.mu.Lock()
	if h.agents[id] == c {
		delete(h.agents, id)
	}
	h.mu.Unlock()
	if !h.Online(id) {
		h.cluster.AgentOffline(id)
	}
	c.close()
	_ = h.db.TouchDevice(context.Background(), id)
	log.Printf("agent offline: %s %s", id, c.info.Hostname)
}

func (h *Hub) keepalive(c *agentConn) {
	ping := time.NewTicker(25 * time.Second)
	touch := time.NewTicker(5 * time.Minute)
	defer ping.Stop()
	defer touch.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ping.C:
			if err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second)); err != nil {
				c.close()
				return
			}
		case <-touch.C:
			_ = h.db.TouchDevice(context.Background(), c.id)
		}
	}
}

func (h *Hub) readLoop(c *agentConn) {
	const readTimeout = 75 * time.Second
	_ = c.ws.SetReadDeadline(time.Now().Add(readTimeout))
	c.ws.SetPongHandler(func(string) error {
		return c.ws.SetReadDeadline(time.Now().Add(readTimeout))
	})
	for {
		var m proto.Control
		if err := c.ws.ReadJSON(&m); err != nil {
			return
		}
		_ = c.ws.SetReadDeadline(time.Now().Add(readTimeout))
		switch m.Type {
		case proto.TypeSessionResponse:
			c.mu.Lock()
			ch := c.pending[m.SID]
			delete(c.pending, m.SID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case proto.TypeNoticeAck:
			if err := h.db.RecordNoticeDelivery(context.Background(), m.NoticeID, c.id); err != nil {
				log.Printf("notice %d delivery to %s: %v", m.NoticeID, c.id, err)
			}
		case proto.TypePIN:
			c.mu.Lock()
			c.pin = m.PIN
			c.mu.Unlock()
		case proto.TypeCertRequest:
			go h.handleCertRequest(c, m.CSR)
		case proto.TypeInfo:
			if m.Info != nil {
				c.mu.Lock()
				c.info = *m.Info
				c.mu.Unlock()
				_ = h.db.UpdateDeviceInfo(context.Background(), c.id, *m.Info, c.remoteIP)
			}
		}
	}
}

// RequestSession asks the agent to accept a remote session and waits for its answer.
func (h *Hub) RequestSession(ctx context.Context, id string, req proto.Control) (proto.Control, error) {
	h.mu.RLock()
	c := h.agents[id]
	h.mu.RUnlock()
	if c == nil {
		return proto.Control{}, ErrOffline
	}
	ch := make(chan proto.Control, 1)
	c.mu.Lock()
	c.pending[req.SID] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, req.SID)
		c.mu.Unlock()
	}()

	req.Type = proto.TypeSessionRequest
	if err := c.send(req); err != nil {
		c.close()
		return proto.Control{}, ErrOffline
	}
	select {
	case resp := <-ch:
		return resp, nil
	case <-c.done:
		return proto.Control{}, ErrOffline
	case <-ctx.Done():
		return proto.Control{}, ctx.Err()
	}
}

// checkProof decides whether the agent may stay connected: with certificates
// required it must prove a valid device certificate; otherwise a proof is
// checked when one is sent.
func (h *Hub) checkProof(ctx context.Context, c *agentConn, hello proto.Control, nonce string) bool {
	if h.sys == nil {
		return true
	}
	mode := h.sys.get(ctx).AgentCerts.Mode
	if mode == certsOff {
		return true
	}
	if hello.Cert != "" {
		if _, err := h.pki.verifyProof(ctx, c.id, hello.Cert, nonce, hello.Proof); err != nil {
			log.Printf("agent %s (%s): %v", c.id, c.remoteIP, err)
		} else {
			c.certOK = true
		}
	}
	if mode == certsRequired && !c.certOK {
		log.Printf("agent %s (%s) refused: certificates are required", c.id, c.remoteIP)
		return false
	}
	return true
}

// handleCertRequest signs a device certificate requested over the control
// channel. An agent that proved its certificate may always renew; one that
// connected with its token only gets a certificate only while the device has
// no valid one, so a stolen token cannot replace the real device's key.
func (h *Hub) handleCertRequest(c *agentConn, csr string) {
	ctx := context.Background()
	certs := h.sys.get(ctx).AgentCerts
	if certs.Mode == certsOff || csr == "" {
		return
	}
	if !c.certOK {
		has, err := h.db.hasActiveCert(ctx, c.id)
		if err != nil || has {
			if has {
				log.Printf("agent %s asked for a certificate without proving its current one; refused", c.id)
			}
			return
		}
	}
	certPEM, err := h.pki.issue(ctx, c.id, csr, certLifetime(certs))
	if err != nil {
		log.Printf("agent %s certificate: %v", c.id, err)
		return
	}
	if err := c.send(proto.Control{Type: proto.TypeCertIssued, Cert: certPEM, CA: h.pki.caPEM(ctx)}); err != nil {
		log.Printf("agent %s certificate: %v", c.id, err)
		return
	}
	log.Printf("agent %s got a certificate (%d days)", c.id, certs.LifetimeDays)
}
