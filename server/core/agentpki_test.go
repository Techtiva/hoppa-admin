package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"testing"
	"time"

	"hoppa-admin/libs/proto"
)

type testDevice struct {
	key  *ecdsa.PrivateKey
	cert string
}

func newTestCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	der, key, err := newCA("Test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return ca, key
}

func enrollTestDevice(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, id string, lifetime time.Duration) testDevice {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := signDeviceCert(ca, caKey, "Test", id, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})), lifetime, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return testDevice{key: key, cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))}
}

func (d testDevice) prove(id, nonce string) string {
	digest := sha256.Sum256(proto.ProofMessage(id, nonce))
	sig, _ := ecdsa.SignASN1(rand.Reader, d.key, digest[:])
	return base64.StdEncoding.EncodeToString(sig)
}

func TestDeviceCertificateProof(t *testing.T) {
	ca, caKey := newTestCA(t)
	dev := enrollTestDevice(t, ca, caKey, "123456789", 90*24*time.Hour)
	now := time.Now()

	if _, err := checkDeviceCert(ca, "123456789", dev.cert, "n1", dev.prove("123456789", "n1"), now); err != nil {
		t.Fatalf("a valid proof was rejected: %v", err)
	}
	otherCA, _ := newTestCA(t)
	other := enrollTestDevice(t, ca, caKey, "987654321", 90*24*time.Hour)
	for name, c := range map[string]struct {
		ca          *x509.Certificate
		id, cert    string
		nonce, sign string
		at          time.Time
	}{
		"replayed nonce":                {ca, "123456789", dev.cert, "n2", dev.prove("123456789", "n1"), now},
		"another device's key":          {ca, "123456789", dev.cert, "n1", other.prove("123456789", "n1"), now},
		"certificate of another device": {ca, "123456789", other.cert, "n1", other.prove("123456789", "n1"), now},
		"wrong CA":                      {otherCA, "123456789", dev.cert, "n1", dev.prove("123456789", "n1"), now},
		"expired":                       {ca, "123456789", dev.cert, "n1", dev.prove("123456789", "n1"), now.Add(91 * 24 * time.Hour)},
		"no proof":                      {ca, "123456789", dev.cert, "n1", "", now},
	} {
		if _, err := checkDeviceCert(c.ca, c.id, c.cert, c.nonce, c.sign, c.at); !errors.Is(err, errCertRejected) {
			t.Errorf("%s: got %v, want rejected", name, err)
		}
	}
}

func TestSignDeviceCertRejectsBadRequests(t *testing.T) {
	ca, caKey := newTestCA(t)
	if _, err := signDeviceCert(ca, caKey, "Test", "1", "not a request", time.Hour, time.Now()); err == nil {
		t.Error("garbage must be refused")
	}
	weak, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	der, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, weak)
	if _, err := signDeviceCert(ca, caKey, "Test", "1", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), time.Hour, time.Now()); err == nil {
		t.Error("a P-224 key must be refused")
	}
}
