// Package localtools implements locally initiated administrative utilities.
// It has no network listener, agent job handler or remote input.
package localtools

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const MaxEntries = 5000

type Entry struct {
	Path      string    `json:"path"`
	Directory bool      `json:"directory"`
	Size      int64     `json:"size"`
	Modified  time.Time `json:"modified"`
}
type Snapshot struct {
	Format    string    `json:"format"`
	Label     string    `json:"label"`
	Created   time.Time `json:"created"`
	Entries   []Entry   `json:"entries"`
	Truncated bool      `json:"truncated"`
}

// Scan collects only metadata, never file contents. The root must be selected
// locally. Do not select sensitive directories; names can be confidential.
func Scan(root, label string) (Snapshot, error) {
	s := Snapshot{Format: "station-files-v1", Label: label, Created: time.Now().UTC(), Entries: []Entry{}}
	if strings.TrimSpace(label) == "" || len(label) > 100 {
		return s, errors.New("label must contain 1–100 bytes")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return s, err
	}
	if filepath.Dir(absolute) == absolute {
		return s, errors.New("choose a specific directory, not a filesystem root")
	}
	for p := absolute; ; p = filepath.Dir(p) {
		info, e := os.Lstat(p)
		if e != nil {
			return s, e
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return s, errors.New("root or parent is not an ordinary directory")
		}
		if !ordinary(p) {
			return s, errors.New("root or parent is a reparse point")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	err = filepath.WalkDir(absolute, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if path == absolute {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Type()&os.ModeSymlink != 0 || !ordinary(path) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil
		}
		relative, e := filepath.Rel(absolute, path)
		if e != nil {
			return e
		}
		relative = filepath.ToSlash(relative)
		if len(relative) > 1024 || len(strings.Split(relative, "/")) > 32 || strings.ContainsAny(relative, "\\:\x00\r\n") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if len(s.Entries) >= MaxEntries {
			s.Truncated = true
			return filepath.SkipAll
		}
		size := info.Size()
		if info.IsDir() {
			size = 0
		}
		s.Entries = append(s.Entries, Entry{relative, info.IsDir(), size, info.ModTime().UTC()})
		return nil
	})
	return s, err
}
