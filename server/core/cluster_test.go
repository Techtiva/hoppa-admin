package core

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"net/http/httputil"
)

func testCluster(key string) *Cluster {
	return &Cluster{nodeID: "n1", key: key, proxies: map[string]*httputil.ReverseProxy{}}
}

func TestClusterForwardKeepsIdentityAndMarksPeer(t *testing.T) {
	key := strings.Repeat("k", 32)
	peer := testCluster(key)
	var got *http.Request
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()

	r := httptest.NewRequest(http.MethodPost, "https://admin.exempelkommun.se/api/core/connect",
		strings.NewReader(`{"device_id":"123456789"}`))
	r.Header.Set("Cookie", "hoppa_session=abc")
	r.Header.Set(hdrForwarded, "spoofed")
	if id := bodyDeviceID(r); id != "123456789" {
		t.Fatalf("bodyDeviceID = %q", id)
	}
	w := httptest.NewRecorder()
	testCluster(key).forward(w, r, srv.URL, "10.0.0.5")

	if w.Code != http.StatusTeapot {
		t.Fatalf("status %d", w.Code)
	}
	if body != `{"device_id":"123456789"}` {
		t.Errorf("body not passed on after peeking: %q", body)
	}
	if got.Host != "admin.exempelkommun.se" || got.Header.Get("Cookie") != "hoppa_session=abc" ||
		got.Header.Get("X-Forwarded-For") != "10.0.0.5" || got.Header.Get(hdrClientIP) != "" {
		t.Errorf("forwarded request lost identity: host %q, headers %v", got.Host, got.Header)
	}
	if !peer.fromPeer(got) {
		t.Error("peer does not recognise the forwarded request, it would forward it again")
	}
}

func TestClusterFromPeerNeedsKey(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/ws/viewer?sid=x", nil)
	r.Header.Set(hdrForwarded, "n2")
	r.Header.Set(hdrNodeKey, "wrong")
	if testCluster(strings.Repeat("k", 32)).fromPeer(r) {
		t.Fatal("request with a wrong node key treated as coming from a peer")
	}
}
