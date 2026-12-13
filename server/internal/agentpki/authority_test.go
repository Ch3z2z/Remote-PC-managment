package agentpki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"testing"
)

func TestAuthorityPersistsAndBindsCertificate(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: "agent-two"}, DNSNames: []string{"untrusted.example"},
	}, key)
	if err != nil {
		t.Fatal(err)
	}
	csr := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))
	certificate, err := a.Issue("agent-one", csr)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if string(a.PublicPEM()) != string(reopened.PublicPEM()) {
		t.Fatal("CA unexpectedly changed on restart")
	}
	if err := reopened.Verify("agent-one", certificate); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Verify("agent-two", certificate); err == nil {
		t.Fatal("certificate accepted for the identity requested by the CSR")
	}
	other, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Verify("agent-one", certificate); err == nil {
		t.Fatal("a certificate from another CA was accepted")
	}
	if _, err := a.Issue("agent-one", string(a.PublicPEM())); !errors.Is(err, ErrCSR) {
		t.Fatalf("expected invalid CSR error, got %v", err)
	}
}
