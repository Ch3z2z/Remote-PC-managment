package share

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Local is constructed only by the agent, from local opt-in configuration.
// It never accepts a root chosen by the server.
type Local struct {
	root   string
	upload bool
}

func OpenLocal(root string, upload bool) (*Local, error) {
	root, err := filepath.Abs(root)
	if err != nil || filepath.Dir(root) == root {
		return nil, ErrUnavailable
	}
	// Reject aliases and Windows reparse points along the entire path.
	for p := root; ; p = filepath.Dir(p) {
		if !directory(p) {
			return nil, ErrUnavailable
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return &Local{root: root, upload: upload}, nil
}
func directory(p string) bool {
	info, e := os.Lstat(p)
	return e == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 && ordinary(p)
}
func (l *Local) resolve(path string) (string, error) {
	if !ValidPath(path) {
		return "", ErrInvalid
	}
	// Recheck the root and all ancestors, not just at startup.
	for p := l.root; ; p = filepath.Dir(p) {
		if !directory(p) {
			return "", ErrUnavailable
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	p := l.root
	if path != "" {
		for _, part := range strings.Split(path, "/") {
			p = filepath.Join(p, part)
			if !directory(p) {
				return "", ErrUnavailable
			}
		}
	}
	return p, nil
}
func (l *Local) Execute(q Request) Result {
	r := Result{ID: q.ID}
	if q.Drive != "" || q.IsApp() || q.Validate() != nil || q.ID == "" {
		r.Error = "invalid"
		return r
	}
	if !time.Now().Before(q.Expires) {
		r.Error = "expired"
		return r
	}
	p, e := l.resolve(q.Path)
	if e != nil {
		r.Error = "unavailable"
		return r
	}
	switch q.Op {
	case "list":
		f, e := os.Open(p)
		if e != nil {
			r.Error = "unavailable"
			return r
		}
		defer f.Close()
		info, e := f.Stat()
		current, ce := os.Lstat(p)
		if e != nil || ce != nil || !info.IsDir() || !os.SameFile(info, current) || !ordinary(p) {
			r.Error = "unavailable"
			return r
		}
		// Read a bounded number; do not recurse or open file contents.
		entries, e := f.ReadDir(MaxEntries + 1)
		if e != nil && !errors.Is(e, io.EOF) {
			r.Error = "unavailable"
			return r
		}
		r.Entries = []Entry{}
		r.UploadAllowed = l.upload
		r.Truncated = len(entries) > MaxEntries
		if r.Truncated {
			entries = entries[:MaxEntries]
		}
		for _, d := range entries {
			if !ValidName(d.Name()) || d.Type()&os.ModeSymlink != 0 || !ordinary(filepath.Join(p, d.Name())) {
				continue
			}
			i, e := d.Info()
			if e != nil || (!i.IsDir() && !i.Mode().IsRegular()) {
				continue
			}
			size := i.Size()
			if i.IsDir() {
				size = 0
			}
			r.Entries = append(r.Entries, Entry{Name: d.Name(), Directory: i.IsDir(), Size: size, Modified: i.ModTime().UTC()})
		}
	case "upload":
		if !l.upload {
			r.Error = "disabled"
			return r
		}
		// Only new supported documents in a locally enabled, dedicated directory. No replace,
		// chmod, command execution, or interpretation of uploaded contents.
		if !time.Now().Before(q.Expires) {
			r.Error = "expired"
			return r
		}
		f, e := os.OpenFile(filepath.Join(p, q.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			if os.IsExist(e) {
				r.Error = "exists"
			} else {
				r.Error = "unavailable"
			}
			return r
		}
		content, _ := q.UploadContent()
		_, e = f.Write(content)
		if ce := f.Close(); e == nil {
			e = ce
		}
		if e != nil {
			r.Error = "unavailable"
			return r
		}
		r.Stored = true
	}
	return r
}
