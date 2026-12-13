package patches

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxPackageBytes int64 = 512 << 20

// Audit verifies an existing local package. It does not download or run files.
// The catalog directory must be protected by the local administrator.
func Audit(root, id string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if err := checkParents(root); err != nil {
		return "", err
	}
	catalog, err := openRegular(filepath.Join(root, "patches.json"))
	if err != nil {
		return "", err
	}
	pkg, err := readPackage(catalog, id)
	catalog.Close()
	if err != nil {
		return "", err
	}
	if pkg.File == "" {
		return "", errors.New("audit only accepts local packages; download separately from the vendor")
	}
	dir := filepath.Join(root, "Packages")
	if err := checkParents(dir); err != nil {
		return "", err
	}
	f, err := openRegular(filepath.Join(dir, pkg.File))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxPackageBytes+1))
	if err != nil {
		return "", err
	}
	if n > maxPackageBytes {
		return "", errors.New("package exceeds 512 MiB")
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if digest != pkg.SHA256 {
		return "", errors.New("package SHA-256 mismatch")
	}
	return digest, nil
}

func checkParents(dir string) error {
	parent := filepath.Dir(dir)
	if parent != dir {
		if err := checkParents(parent); err != nil {
			return err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("not a regular directory: %s", dir)
	}
	return rejectReparse(dir)
}

func openRegular(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	if err := rejectReparse(path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		f.Close()
		return nil, errors.New("file changed during opening")
	}
	return f, nil
}
