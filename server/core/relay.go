package core

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	pairTimeout      = 45 * time.Second
	relayReadTimeout = 90 * time.Second
	maxFrameSize     = 64 << 20
)

// Relay pairs the agent's data connection with the technician's viewer
// connection and forwards WebSocket messages between them unchanged.
type Relay struct {
	db       *DB
	upgrader websocket.Upgrader
	mu       sync.Mutex
	sessions map[string]*relaySession
}

type relaySession struct {
	id        string
	deviceID  string
	agentKey  string
	userID    int64
	mu        sync.Mutex
	agent     *websocket.Conn
	viewer    *websocket.Conn
	connected bool
	done      chan struct{}
	once      sync.Once
	up, down  atomic.Int64 // up = viewer->agent, down = agent->viewer
}

func NewRelay(db *DB, cfg *Config) *Relay {
	u := upgrader
	u.CheckOrigin = viewerOriginCheck(cfg)
	return &Relay{db: db, upgrader: u, sessions: map[string]*relaySession{}}
}

// viewerOriginCheck accepts browsers on the public address. A reverse proxy
// may rewrite Host (Next.js rewrites do), so the public URL and, behind a
// trusted proxy, X-Forwarded-Host also count as same-origin.
func viewerOriginCheck(cfg *Config) func(r *http.Request) bool {
	return func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true // not a browser
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		switch {
		case strings.EqualFold(u.Host, r.Host), strings.EqualFold(u.Host, cfg.PublicURL.Host):
			return true
		case cfg.TrustProxy && strings.EqualFold(u.Host, r.Header.Get("X-Forwarded-Host")):
			return true
		}
		return false
	}
}

// Create reserves a relay slot that both ends must join within pairTimeout.
func (rl *Relay) Create(id, deviceID, agentKey string, userID int64) {
	s := &relaySession{id: id, deviceID: deviceID, agentKey: agentKey, userID: userID, done: make(chan struct{})}
	rl.mu.Lock()
	rl.sessions[id] = s
	rl.mu.Unlock()
	time.AfterFunc(pairTimeout, func() {
		s.mu.Lock()
		paired := s.connected
		s.mu.Unlock()
		if !paired {
			rl.finish(s, "timeout")
		}
	})
}

// Cancel aborts a session that never got going.
func (rl *Relay) Cancel(id, status string) {
	rl.mu.Lock()
	s := rl.sessions[id]
	rl.mu.Unlock()
	if s != nil {
		rl.finish(s, status)
	}
}

// ActiveCount returns the number of relayed sessions (for health output).
func (rl *Relay) ActiveCount() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.sessions)
}

// ActiveByUser counts connected sessions per technician.
func (rl *Relay) ActiveByUser() map[int64]int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	out := map[int64]int{}
	for _, s := range rl.sessions {
		s.mu.Lock()
		if s.connected {
			out[s.userID]++
		}
		s.mu.Unlock()
	}
	return out
}

func (rl *Relay) get(id string) *relaySession {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return rl.sessions[id]
}

// HandleAgent is the agent side: /ws/agent/session?sid=..&key=..
func (rl *Relay) HandleAgent(w http.ResponseWriter, r *http.Request) {
	s := rl.get(r.URL.Query().Get("sid"))
	if s == nil || !constantTimeEqual(s.agentKey, r.URL.Query().Get("key")) {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	ws, err := rl.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	rl.attach(s, ws, true)
}

// HandleViewer is the technician side: /ws/viewer?sid=..
func (rl *Relay) HandleViewer(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	s := rl.get(r.URL.Query().Get("sid"))
	if s == nil || u == nil || s.userID != u.ID {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	ws, err := rl.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	rl.attach(s, ws, false)
}

func (rl *Relay) attach(s *relaySession, ws *websocket.Conn, isAgent bool) {
	ws.SetReadLimit(maxFrameSize)
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		_ = ws.Close()
		return
	default:
	}
	if (isAgent && s.agent != nil) || (!isAgent && s.viewer != nil) {
		s.mu.Unlock()
		_ = ws.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "already connected"), time.Now().Add(time.Second))
		_ = ws.Close()
		return
	}
	if isAgent {
		s.agent = ws
	} else {
		s.viewer = ws
	}
	ready := s.agent != nil && s.viewer != nil
	if ready {
		s.connected = true
	}
	s.mu.Unlock()

	if !ready {
		return
	}
	_ = rl.db.LogSessionConnected(context.Background(), s.id)
	log.Printf("session %s: connected (device %s)", s.id, s.deviceID)
	go rl.pipe(s, s.viewer, s.agent, &s.up)
	go rl.pipe(s, s.agent, s.viewer, &s.down)
	go rl.keepalive(s)
}

func (rl *Relay) pipe(s *relaySession, src, dst *websocket.Conn, counter *atomic.Int64) {
	_ = src.SetReadDeadline(time.Now().Add(relayReadTimeout))
	src.SetPongHandler(func(string) error {
		return src.SetReadDeadline(time.Now().Add(relayReadTimeout))
	})
	for {
		mt, rd, err := src.NextReader()
		if err != nil {
			break
		}
		_ = src.SetReadDeadline(time.Now().Add(relayReadTimeout))
		wr, err := dst.NextWriter(mt)
		if err != nil {
			break
		}
		n, err := io.Copy(wr, rd)
		counter.Add(n)
		if cerr := wr.Close(); err != nil || cerr != nil {
			break
		}
	}
	rl.finish(s, "ended")
}

func (rl *Relay) keepalive(s *relaySession) {
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			dl := time.Now().Add(10 * time.Second)
			if s.agent.WriteControl(websocket.PingMessage, nil, dl) != nil ||
				s.viewer.WriteControl(websocket.PingMessage, nil, dl) != nil {
				rl.finish(s, "ended")
				return
			}
		}
	}
}

func (rl *Relay) finish(s *relaySession, status string) {
	s.once.Do(func() {
		close(s.done)
		rl.mu.Lock()
		delete(rl.sessions, s.id)
		rl.mu.Unlock()
		s.mu.Lock()
		conns := []*websocket.Conn{s.agent, s.viewer}
		s.mu.Unlock()
		for _, c := range conns {
			if c != nil {
				_ = c.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, "session ended"), time.Now().Add(time.Second))
				_ = c.Close()
			}
		}
		up, down := s.up.Load(), s.down.Load()
		if err := rl.db.LogSessionEnd(context.Background(), s.id, status, up, down); err != nil {
			log.Printf("session %s: log end: %v", s.id, err)
		}
		log.Printf("session %s: %s (up %d B, down %d B)", s.id, status, up, down)
	})
}
