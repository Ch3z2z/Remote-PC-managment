// releasectl signs and verifies a local release manifest using Ed25519.
// Keys are held offline; verification never executes or installs the artifact.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Manifest struct {
	Version string `json:"version"`
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}
type Signed struct {
	Manifest  Manifest `json:"manifest"`
	Signature string   `json:"signature"`
}

func digest(path, version string) (Manifest, error) {
	f, e := os.Open(path)
	if e != nil {
		return Manifest{}, e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, f)
	return Manifest{version, filepath.Base(path), hex.EncodeToString(h.Sum(nil)), n}, e
}
func key(path string, n int) ([]byte, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	v, e := hex.DecodeString(strings.TrimSpace(string(b)))
	if e != nil || len(v) != n {
		return nil, errors.New("invalid key")
	}
	return v, nil
}
func writeNew(path string, b []byte, mode os.FileMode) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if e != nil {
		return e
	}
	defer f.Close()
	_, e = f.Write(b)
	return e
}
func verify(pub ed25519.PublicKey, signed Signed, path string) error {
	b, e := json.Marshal(signed.Manifest)
	if e != nil {
		return e
	}
	sig, e := hex.DecodeString(signed.Signature)
	if e != nil || !ed25519.Verify(pub, b, sig) {
		return errors.New("signature verification failed")
	}
	actual, e := digest(path, signed.Manifest.Version)
	if e != nil {
		return e
	}
	if actual.File != signed.Manifest.File || actual.Size != signed.Manifest.Size || subtle.ConstantTimeCompare([]byte(actual.SHA256), []byte(signed.Manifest.SHA256)) != 1 {
		return errors.New("artifact does not match signed manifest")
	}
	return nil
}
func run(args []string) error {
	if len(args) == 3 && args[0] == "keygen" {
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return e
		}
		if e = writeNew(args[1], []byte(hex.EncodeToString(priv)), 0600); e != nil {
			return e
		}
		return writeNew(args[2], []byte(hex.EncodeToString(pub)), 0644)
	}
	if len(args) == 5 && args[0] == "sign" {
		k, e := key(args[1], ed25519.PrivateKeySize)
		if e != nil {
			return e
		}
		if len(args[2]) > 64 || args[2] == "" {
			return errors.New("invalid version")
		}
		m, e := digest(args[3], args[2])
		if e != nil {
			return e
		}
		b, _ := json.Marshal(m)
		s := Signed{m, hex.EncodeToString(ed25519.Sign(ed25519.PrivateKey(k), b))}
		raw, e := json.MarshalIndent(s, "", "  ")
		if e != nil {
			return e
		}
		return writeNew(args[4], raw, 0644)
	}
	if len(args) == 4 && args[0] == "verify" {
		k, e := key(args[1], ed25519.PublicKeySize)
		if e != nil {
			return e
		}
		b, e := os.ReadFile(args[2])
		if e != nil {
			return e
		}
		var s Signed
		if e = json.Unmarshal(b, &s); e != nil {
			return e
		}
		if e = verify(ed25519.PublicKey(k), s, args[3]); e != nil {
			return e
		}
		fmt.Println("Verified release", s.Manifest.Version, s.Manifest.File)
		return nil
	}
	return errors.New("usage: releasectl keygen PRIVATE PUBLIC | sign PRIVATE VERSION FILE MANIFEST | verify PUBLIC MANIFEST FILE")
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
