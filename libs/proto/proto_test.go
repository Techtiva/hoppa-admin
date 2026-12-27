package proto

import (
	"encoding/json"
	"testing"
	"time"
)

// The server (hoppa-admin) and the agent (hoppa-agent) each have a copy of
// this package. This test is identical in both: if it fails, the wire format
// changed - update the other project too, and keep older agents working.
func TestWireFormatIsUnchanged(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	msg := Control{
		Type: TypeNotice, Info: &DeviceInfo{Hostname: "h", OS: "o", User: "u", Version: "v", LocalIP: "i"},
		SID: "s", PIN: "p", AgentKey: "k", Technician: "t", OK: true, Error: "e",
		Notice: &Notice{ID: 1, Body: "b", From: "f", SentAt: at, ExpiresAt: at}, NoticeID: 2,
	}
	got, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"type":"notice","info":{"hostname":"h","os":"o","user":"u","version":"v","local_ip":"i"},` +
		`"sid":"s","pin":"p","agent_key":"k","technician":"t","ok":true,"error":"e",` +
		`"notice":{"id":1,"body":"b","from":"f","sent_at":"2026-01-02T03:04:05Z","expires_at":"2026-01-02T03:04:05Z"},"notice_id":2}`
	if string(got) != want {
		t.Fatalf("wire format changed:\n got %s\nwant %s", got, want)
	}
	types := []string{TypeHello, TypeInfo, TypePIN, TypeSessionRequest, TypeSessionResponse, TypeNotice, TypeNoticeRevoke, TypeNoticeAck}
	wantTypes := []string{"hello", "info", "pin", "session_request", "session_response", "notice", "notice_revoke", "notice_ack"}
	for i := range types {
		if types[i] != wantTypes[i] {
			t.Errorf("message type %d is %q, want %q", i, types[i], wantTypes[i])
		}
	}
}
