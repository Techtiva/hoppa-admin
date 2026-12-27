package core

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The IdP needs the SP metadata before SAML can be configured and turned on.
func TestSPMetadataIsServedWhileSAMLIsOff(t *testing.T) {
	u, _ := url.Parse("https://hoppa.example.local:8443")
	a := &Auth{cfg: &Config{PublicURL: u, DataDir: t.TempDir()}}
	a.cache.loaded = time.Now() // SAML off, no database needed

	w := httptest.NewRecorder()
	a.ServeSAML(w, httptest.NewRequest(http.MethodGet, "/saml/metadata", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("metadata: status %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		`entityID="https://hoppa.example.local:8443/saml/metadata"`,
		`Location="https://hoppa.example.local:8443/saml/acs"`,
		"X509Certificate",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metadata lacks %s", want)
		}
	}

	w = httptest.NewRecorder()
	a.ServeSAML(w, httptest.NewRequest(http.MethodPost, "/saml/acs", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("ACS while SAML is off: status %d, want 404", w.Code)
	}
}
