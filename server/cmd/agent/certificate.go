package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"time"
)

func newCertificateRequest() (string, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}
	csr, err := certificateRequest(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})), csr, err
}

func certificateRequest(key *ecdsa.PrivateKey) (string, error) {
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), nil
}

func validateIdentity(id identity) error {
	if id.ID == "" || id.Token == "" || (id.Certificate == "") != (id.PrivateKey == "") {
		return errors.New("invalid agent identity")
	}
	return nil
}

func (id identity) keyPair() (*tls.Certificate, error) {
	pair, err := tls.X509KeyPair([]byte(id.Certificate), []byte(id.PrivateKey))
	if err != nil {
		return nil, err
	}
	pair.Leaf, err = x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	if pair.Leaf.Subject.CommonName != id.ID {
		return nil, errors.New("client certificate belongs to a different agent")
	}
	return &pair, nil
}

func (c *client) getCertificate(info *tls.CertificateRequestInfo) (*tls.Certificate, error) {
	cert := c.certificate.Load()
	if cert == nil {
		return &tls.Certificate{}, nil
	}
	if err := info.SupportsCertificate(cert); err != nil {
		return nil, err
	}
	return cert, nil
}

func (c *client) renewCertificate(ctx context.Context, path string) error {
	current := c.certificate.Load()
	if current == nil || time.Until(current.Leaf.NotAfter) > 7*24*time.Hour {
		return nil
	}
	key, ok := current.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		return errors.New("unsupported agent private key")
	}
	csr, err := certificateRequest(key)
	if err != nil {
		return err
	}
	var response struct {
		Certificate string `json:"client_certificate"`
	}
	if err := c.call(ctx, "/api/v2/agent/certificate", map[string]string{"certificate_request": csr}, nil, &response); err != nil {
		return err
	}
	updated := c.id
	updated.Certificate = response.Certificate
	pair, err := updated.keyPair()
	if err != nil {
		return err
	}
	if !pair.Leaf.NotAfter.After(current.Leaf.NotAfter) {
		return errors.New("new client certificate does not extend validity")
	}
	if err := replaceIdentity(path, updated); err != nil {
		return err
	}
	c.certificate.Store(pair)
	c.http.CloseIdleConnections()
	// Stop using the TLS session authenticated with the old certificate.
	c.closeSocket()
	return nil
}

func replaceIdentity(path string, id identity) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".identity-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := json.NewEncoder(f).Encode(id); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
