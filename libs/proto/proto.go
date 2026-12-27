// Package proto holds the wire types shared by the Hoppa server and agent.
package proto

import "time"

// Version is the agent/server protocol and release version.
const Version = "1.0.0"

// DeviceInfo describes a workstation running the agent.
type DeviceInfo struct {
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	User     string `json:"user"`
	Version  string `json:"version"`
	LocalIP  string `json:"local_ip"`
}

// RegisterRequest is sent by an agent the first time it talks to the server.
type RegisterRequest struct {
	EnrollKey string     `json:"enroll_key"` // the server's ENROLL_KEY or an installer's enrollment token
	Info      DeviceInfo `json:"info"`
	CSR       string     `json:"csr,omitempty"` // PEM certificate request for the device certificate
}

// RegisterResponse carries the permanent device ID and its secret token.
type RegisterResponse struct {
	DeviceID    string `json:"device_id"`
	DeviceToken string `json:"device_token"`
	Certificate string `json:"certificate,omitempty"` // PEM device certificate, when agent certificates are on
	CA          string `json:"ca,omitempty"`          // PEM agent CA certificate
}

// ProofMessage is what an agent signs with its device key to answer a challenge.
func ProofMessage(deviceID, nonce string) []byte {
	return []byte("hoppa-agent-v1|" + deviceID + "|" + nonce)
}

// Control channel message types (agent <-> server, JSON over WebSocket).
const (
	TypeHello           = "hello"            // agent -> server, first message
	TypeInfo            = "info"             // agent -> server, device info changed
	TypePIN             = "pin"              // agent -> server, current PIN (for PIN_REVEAL)
	TypeSessionRequest  = "session_request"  // server -> agent
	TypeSessionResponse = "session_response" // agent -> server
	TypeNotice          = "notice"           // server -> agent, Driftinformation to show
	TypeNoticeRevoke    = "notice_revoke"    // server -> agent, NoticeID withdrawn
	TypeNoticeAck       = "notice_ack"       // agent -> server, NoticeID received
	TypeChallenge       = "challenge"        // server -> agent, first message: Nonce to sign in hello
	TypeCertRequest     = "cert_request"     // agent -> server, CSR for a new or renewed device certificate
	TypeCertIssued      = "cert_issued"      // server -> agent, Cert (and CA)
)

// Notice is a "Driftinformation" message from IT, shown as a popup.
type Notice struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	From      string    `json:"from"`
	SentAt    time.Time `json:"sent_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Session rejection reasons.
const (
	ErrBadPIN    = "bad_pin"
	ErrNoDesktop = "no_desktop"
	ErrInternal  = "internal"
)

// Control is the envelope for all control channel messages.
type Control struct {
	Type       string      `json:"type"`
	Info       *DeviceInfo `json:"info,omitempty"`
	SID        string      `json:"sid,omitempty"`
	PIN        string      `json:"pin,omitempty"`
	AgentKey   string      `json:"agent_key,omitempty"`
	Technician string      `json:"technician,omitempty"`
	OK         bool        `json:"ok,omitempty"`
	Error      string      `json:"error,omitempty"`
	Notice     *Notice     `json:"notice,omitempty"`
	NoticeID   int64       `json:"notice_id,omitempty"`
	Nonce      string      `json:"nonce,omitempty"` // challenge
	Cert       string      `json:"cert,omitempty"`  // hello: the device certificate; cert_issued: the new one (PEM)
	Proof      string      `json:"proof,omitempty"` // hello: base64 ECDSA signature over ProofMessage
	CSR        string      `json:"csr,omitempty"`   // cert_request (PEM)
	CA         string      `json:"ca,omitempty"`    // cert_issued (PEM)
}
