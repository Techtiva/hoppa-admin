package core

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"hoppa-admin/libs/proto"
)

// Agent certificates: Hoppa runs its own CA. Each agent makes a key pair,
// sends a certificate request when it registers (or over its control channel
// later, and before its certificate expires), and proves possession of the key
// by signing a nonce every time it connects. The proof is checked by the
// application, so it works behind Caddy and a load balancer that terminate TLS.

const (
	certsOff      = "off"
	certsOn       = "on"       // issue certificates and check them when presented
	certsRequired = "required" // a device token alone is no longer enough

	agentPKIKey  = "agent_pki"
	caLifetime   = 10 * 365 * 24 * time.Hour
	certClockLag = 5 * time.Minute // not_before is backdated for agents whose clocks run behind
)

// AgentCertSettings is part of the system settings (Administration > Agent security).
type AgentCertSettings struct {
	Mode         string `json:"mode"`
	LifetimeDays int    `json:"lifetime_days"`
}

var errCertRejected = errors.New("device certificate rejected")

type agentPKI struct {
	db    *DB
	key   []byte // encrypts the CA key in the settings table
	brand string // product name in certificate subjects

	mu     sync.Mutex
	cert   *x509.Certificate
	certPM string
	priv   *ecdsa.PrivateKey
}

func newAgentPKI(db *DB, internalKey, brandDir string) *agentPKI {
	return &agentPKI{db: db, key: settingsKeyFrom(internalKey), brand: brandName(brandDir)}
}

type storedPKI struct {
	CertPEM string `json:"cert_pem"`
	KeyPEM  string `json:"key_pem"` // encrypted
}

// ca returns the CA, loading it, or creating it the first time when create is set.
func (p *agentPKI) ca(ctx context.Context, create bool) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cert != nil {
		return p.cert, p.priv, nil
	}
	var raw string
	err := p.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, agentPKIKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		if !create {
			return nil, nil, nil
		}
		if raw, err = p.createCA(ctx); err != nil {
			return nil, nil, err
		}
	} else if err != nil {
		return nil, nil, err
	}
	var st storedPKI
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil, nil, fmt.Errorf("stored agent CA: %w", err)
	}
	keyPEM, err := decryptSecret(p.key, st.KeyPEM)
	if err != nil {
		return nil, nil, err
	}
	cb, _ := pem.Decode([]byte(st.CertPEM))
	kb, _ := pem.Decode([]byte(keyPEM))
	if cb == nil || kb == nil {
		return nil, nil, errors.New("stored agent CA is damaged")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	priv, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	p.cert, p.certPM, p.priv = cert, st.CertPEM, priv
	return cert, priv, nil
}

// createCA makes the CA and stores it; when another node got there first,
// that one is kept.
func (p *agentPKI) createCA(ctx context.Context) (string, error) {
	der, priv, err := newCA(p.brand, time.Now())
	if err != nil {
		return "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", err
	}
	enc, err := encryptSecret(p.key, string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})))
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(storedPKI{CertPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), KeyPEM: enc})
	if _, err := p.db.ExecContext(ctx, `INSERT IGNORE INTO settings (name, value, updated_at) VALUES (?,?,UTC_TIMESTAMP())`,
		agentPKIKey, string(raw)); err != nil {
		return "", err
	}
	var stored string
	err = p.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, agentPKIKey).Scan(&stored)
	if err == nil {
		log.Printf("agent CA created")
	}
	return stored, err
}

// newCA makes a self-signed agent CA.
func newCA(brand string, now time.Time) ([]byte, *ecdsa.PrivateKey, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          randomSerial(),
		Subject:               pkix.Name{CommonName: brand + " Agent CA", Organization: []string{brand}},
		NotBefore:             now.Add(-certClockLag),
		NotAfter:              now.Add(caLifetime),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	return der, priv, err
}

func randomSerial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return n
}

// caPEM is the CA certificate for agents and for download ("" before it exists).
func (p *agentPKI) caPEM(ctx context.Context) string {
	if _, _, err := p.ca(ctx, false); err != nil {
		log.Printf("agent CA: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.certPM
}

// issue signs a device certificate for a certificate request and records it.
func (p *agentPKI) issue(ctx context.Context, deviceID, csrPEM string, lifetime time.Duration) (string, error) {
	ca, caKey, err := p.ca(ctx, true)
	if err != nil {
		return "", err
	}
	cert, err := signDeviceCert(ca, caKey, p.brand, deviceID, csrPEM, lifetime, time.Now())
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(cert.Raw)
	if _, err := p.db.ExecContext(ctx, `INSERT INTO device_certs (serial, device_id, fingerprint, not_before, not_after, created_at)
		VALUES (?,?,?,?,?,UTC_TIMESTAMP())`, cert.SerialNumber.Text(16), deviceID, hex.EncodeToString(sum[:]),
		cert.NotBefore.UTC(), cert.NotAfter.UTC()); err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})), nil
}

// signDeviceCert makes the certificate for a device's certificate request.
func signDeviceCert(ca *x509.Certificate, caKey *ecdsa.PrivateKey, brand, deviceID, csrPEM string, lifetime time.Duration, now time.Time) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(csrPEM))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, errors.New("no certificate request")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, err
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, fmt.Errorf("certificate request signature: %w", err)
	}
	if !acceptableKey(csr.PublicKey) {
		return nil, errors.New("the device key must be ECDSA P-256/P-384 or RSA 2048+")
	}
	uri, _ := url.Parse("urn:hoppa:device:" + deviceID)
	tmpl := &x509.Certificate{
		SerialNumber: randomSerial(),
		Subject:      pkix.Name{CommonName: deviceID, Organization: []string{brand}},
		URIs:         []*url.URL{uri},
		NotBefore:    now.Add(-certClockLag),
		NotAfter:     now.Add(lifetime),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, csr.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}

func acceptableKey(k any) bool {
	switch k := k.(type) {
	case *ecdsa.PublicKey:
		return k.Curve == elliptic.P256() || k.Curve == elliptic.P384()
	case *rsa.PublicKey:
		return k.N.BitLen() >= 2048
	}
	return false
}

// verifyProof checks a device certificate and the signature it made over
// the connection's nonce. A nil error means the agent holds the key of a
// valid, unrevoked certificate issued to this device.
func (p *agentPKI) verifyProof(ctx context.Context, deviceID, certPEM, nonce, proofB64 string) (*x509.Certificate, error) {
	ca, _, err := p.ca(ctx, false)
	if err != nil {
		return nil, err
	}
	if ca == nil {
		return nil, fmt.Errorf("%w: no agent CA yet", errCertRejected)
	}
	cert, err := checkDeviceCert(ca, deviceID, certPEM, nonce, proofB64, time.Now())
	if err != nil {
		return nil, err
	}
	var revoked sql.NullTime
	err = p.db.QueryRowContext(ctx, `SELECT revoked_at FROM device_certs WHERE serial=? AND device_id=?`,
		cert.SerialNumber.Text(16), deviceID).Scan(&revoked)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && revoked.Valid) {
		return nil, fmt.Errorf("%w: revoked or unknown", errCertRejected)
	}
	return cert, err
}

// checkDeviceCert is the database-free part of verifyProof.
func checkDeviceCert(ca *x509.Certificate, deviceID, certPEM, nonce, proofB64 string, now time.Time) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return nil, fmt.Errorf("%w: no certificate", errCertRejected)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errCertRejected, err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return nil, fmt.Errorf("%w: %v", errCertRejected, err)
	}
	if cert.Subject.CommonName != deviceID {
		return nil, fmt.Errorf("%w: issued to device %s", errCertRejected, cert.Subject.CommonName)
	}
	sig, err := base64.StdEncoding.DecodeString(proofB64)
	if err != nil || len(sig) == 0 {
		return nil, fmt.Errorf("%w: no proof", errCertRejected)
	}
	digest := sha256.Sum256(proto.ProofMessage(deviceID, nonce))
	ok := false
	switch k := cert.PublicKey.(type) {
	case *ecdsa.PublicKey:
		ok = ecdsa.VerifyASN1(k, digest[:], sig)
	case *rsa.PublicKey:
		ok = rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], sig) == nil
	}
	if !ok {
		return nil, fmt.Errorf("%w: wrong signature", errCertRejected)
	}
	return cert, nil
}

// hasActiveCert reports whether the device holds an unrevoked, unexpired certificate.
func (db *DB) hasActiveCert(ctx context.Context, deviceID string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM device_certs WHERE device_id=? AND revoked_at IS NULL
		AND not_after > UTC_TIMESTAMP()`, deviceID).Scan(&n)
	return n > 0, err
}

func (db *DB) revokeDeviceCerts(ctx context.Context, deviceID string) (int64, error) {
	res, err := db.ExecContext(ctx, `UPDATE device_certs SET revoked_at=UTC_TIMESTAMP() WHERE device_id=? AND revoked_at IS NULL`, deviceID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func certLifetime(s AgentCertSettings) time.Duration {
	return time.Duration(s.LifetimeDays) * 24 * time.Hour
}

// brandName is the product name from the brand folder's brand.json.
func brandName(brandDir string) string {
	var b struct {
		Name string `json:"name"`
	}
	if brandDir != "" {
		if raw, err := os.ReadFile(filepath.Join(brandDir, "brand.json")); err == nil && json.Unmarshal(raw, &b) == nil && b.Name != "" {
			return b.Name
		}
	}
	return "Hoppa"
}

// ---- administration --------------------------------------------------------

// handleAgentSecurity reports the CA and how many devices have certificates.
func (s *Server) handleAgentSecurity(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"ca": nil}
	if ca, _, err := s.pki.ca(r.Context(), false); err != nil {
		s.internalError(w, "agent CA", err)
		return
	} else if ca != nil {
		sum := sha256.Sum256(ca.Raw)
		out["ca"] = map[string]any{"subject": ca.Subject.CommonName, "not_after": ca.NotAfter, "fingerprint": hex.EncodeToString(sum[:])}
	}
	var total, valid, expiring int
	soon := time.Duration(s.sys.get(r.Context()).AgentCerts.LifetimeDays) * 24 * time.Hour / 3
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*),
		COALESCE(SUM(EXISTS(SELECT 1 FROM device_certs c WHERE c.device_id=d.id AND c.revoked_at IS NULL AND c.not_after > UTC_TIMESTAMP())), 0),
		COALESCE(SUM(EXISTS(SELECT 1 FROM device_certs c WHERE c.device_id=d.id AND c.revoked_at IS NULL AND c.not_after > UTC_TIMESTAMP()
			AND NOT EXISTS(SELECT 1 FROM device_certs c2 WHERE c2.device_id=d.id AND c2.revoked_at IS NULL AND c2.not_after > UTC_TIMESTAMP() + INTERVAL ? SECOND))), 0)
		FROM devices d`, int64(soon.Seconds())).Scan(&total, &valid, &expiring); err != nil {
		s.internalError(w, "agent certificate counts", err)
		return
	}
	out["devices"], out["with_cert"], out["expiring"] = total, valid, expiring
	out["enroll_key_source"] = s.enrollKeySource(s.sys.get(r.Context()))
	writeJSON(w, http.StatusOK, out)
}

// handleDownloadCA serves the agent CA certificate.
func (s *Server) handleDownloadCA(w http.ResponseWriter, r *http.Request) {
	pemText := s.pki.caPEM(r.Context())
	if pemText == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", `attachment; filename="agent-ca.pem"`)
	_, _ = w.Write([]byte(pemText))
}

// handleRevokeDeviceCert revokes a device's certificates and disconnects it;
// it must enroll again (with certificates required) or gets a new
// certificate at its next connection (with certificates on).
func (s *Server) handleRevokeDeviceCert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n, err := s.db.revokeDeviceCerts(r.Context(), id)
	if err != nil {
		s.internalError(w, "revoke certificate", err)
		return
	}
	s.hub.Disconnect(id)
	log.Printf("certificate of device %s revoked by %s (%d)", id, UserFrom(r.Context()).Label(), n)
	w.WriteHeader(http.StatusNoContent)
}
