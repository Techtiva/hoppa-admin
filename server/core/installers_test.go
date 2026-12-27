package core

import (
	"archive/zip"
	"bytes"
	"testing"
)

func testBundle(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadBundle(t *testing.T) {
	manifest := "\xef\xbb\xbf" + `{"version":"1.1.0","product":"Hoppa","agent_exe":"hoppa-agent.exe","app_exe":"hoppa.exe","wxs":"agent.wxs"}`
	m, files, err := readBundle(testBundle(t, map[string]string{
		"manifest.json": manifest, "hoppa-agent.exe": "MZ agent", "hoppa.exe": "MZ app", "agent.wxs": "<Wix/>",
	}))
	if err != nil || m.Version != "1.1.0" || m.Wxs != "agent.wxs" || len(files) != 4 {
		t.Fatalf("a valid bundle: %+v %d files, %v", m, len(files), err)
	}
	for name, bad := range map[string]map[string]string{
		"no manifest":    {"hoppa-agent.exe": "MZ"},
		"missing agent":  {"manifest.json": manifest, "hoppa.exe": "MZ app"},
		"not a program":  {"manifest.json": manifest, "hoppa-agent.exe": "#!/bin/sh", "hoppa.exe": "MZ"},
		"odd file names": {"manifest.json": manifest, "hoppa-agent.exe": "MZ", "hoppa.exe": "MZ", "../../x y": "z"},
	} {
		if _, _, err := readBundle(testBundle(t, bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, err := readBundle([]byte("not a zip")); err == nil {
		t.Error("garbage accepted")
	}
}
