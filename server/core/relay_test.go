package core

import (
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestViewerOriginCheck(t *testing.T) {
	pub, _ := url.Parse("https://admin.exempelkommun.se")
	check := viewerOriginCheck(&Config{PublicURL: pub, TrustProxy: true})

	cases := []struct {
		name, host, origin, fwdHost string
		want                        bool
	}{
		{"agent without origin", "server:8080", "", "", true},
		{"same host", "admin.exempelkommun.se", "https://admin.exempelkommun.se", "", true},
		{"proxy rewrote host to backend", "server:8080", "https://admin.exempelkommun.se", "", true},
		{"dev proxy with forwarded host", "127.0.0.1:8080", "http://localhost:3000", "localhost:3000", true},
		{"foreign site", "admin.exempelkommun.se", "https://evil.example", "", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/ws/viewer", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.fwdHost != "" {
			r.Header.Set("X-Forwarded-Host", c.fwdHost)
		}
		if got := check(r); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
