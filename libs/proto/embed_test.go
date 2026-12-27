package proto

import (
	"bytes"
	"testing"
)

func TestEmbeddedConfigRoundTrip(t *testing.T) {
	exe := []byte("MZ\x90\x00 pretend this is a program")
	cfg := []byte(`{"server_url":"https://remote.corp.local","enroll_key":"hpi_x"}`)
	file := EmbedConfig(exe, cfg)
	got, err := ExtractConfig(bytes.NewReader(file), int64(len(file)))
	if err != nil || !bytes.Equal(got, cfg) {
		t.Fatalf("got %q, %v; want the config", got, err)
	}
	if !bytes.HasPrefix(file, exe) {
		t.Error("the program must be unchanged at the start")
	}
	if got, err := ExtractConfig(bytes.NewReader(exe), int64(len(exe))); got != nil || err != nil {
		t.Errorf("a plain program has no config: %q, %v", got, err)
	}
}
