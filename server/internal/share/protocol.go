// Package share defines the opt-in, metadata-only StationShare protocol.
// Uploads are limited to bounded document/image formats; there is no download,
// command execution, overwrite, deletion, or arbitrary filesystem access.
package share

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxEntries        = 200
	MaxTextBytes      = 32 << 10 // legacy text field
	MaxUploadBytes    = 512 << 10
	MaxUploadEnvelope = 1 << 20
	MaxPending        = 64
	RequestTimeout    = 45 * time.Second
)

var (
	ErrInvalid     = errors.New("invalid shared directory request")
	ErrBusy        = errors.New("shared directory request already pending")
	ErrExpired     = errors.New("station did not respond; check connection and local sharing permission")
	ErrUnavailable = errors.New("shared directory unavailable")
)

type Request struct {
	ID        string    `json:"id,omitempty"`
	Requester string    `json:"requester,omitempty"`
	Op        string    `json:"op"`
	Folder    string    `json:"folder,omitempty"`
	Path      string    `json:"path"`
	Name      string    `json:"name,omitempty"`
	Text      string    `json:"text,omitempty"`
	Content   []byte    `json:"content,omitempty"`
	Expires   time.Time `json:"expires"`
}
type Entry struct {
	Name      string    `json:"name"`
	Directory bool      `json:"directory"`
	Size      int64     `json:"size"`
	Modified  time.Time `json:"modified"`
}
type Result struct {
	ID            string  `json:"id"`
	RootName      string  `json:"root_name,omitempty"`
	Entries       []Entry `json:"entries,omitempty"`
	Truncated     bool    `json:"truncated,omitempty"`
	Stored        bool    `json:"stored,omitempty"`
	UploadAllowed bool    `json:"upload_allowed,omitempty"`
	Error         string  `json:"error,omitempty"`
}

// Keep the same conservative name rules on Windows and Linux.
func ValidName(s string) bool {
	if s == "" || len(s) > 120 || !utf8.ValidString(s) || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") || strings.ContainsAny(s, `\\/:*?"<>|`) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	base := strings.ToUpper(strings.TrimSpace(strings.SplitN(s, ".", 2)[0]))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	for _, p := range []string{"COM", "LPT"} {
		if strings.HasPrefix(base, p) && utf8.RuneCountInString(strings.TrimPrefix(base, p)) == 1 && strings.Contains("123456789¹²³", strings.TrimPrefix(base, p)) {
			return false
		}
	}
	return true
}
func ValidPath(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 512 {
		return false
	}
	parts := strings.Split(s, "/")
	if len(parts) > 16 {
		return false
	}
	for _, p := range parts {
		if !ValidName(p) {
			return false
		}
	}
	return true
}
func ValidText(s string) bool { return len(s) <= MaxTextBytes && validTextContent(s) }
func validTextContent(s string) bool {
	if len(s) > MaxUploadBytes || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
			return false
		}
	}
	return true
}

// UploadContent accepts only the documented bounded formats. The signature
// check is a format check, not a malware scanner or a reason to auto-open files.
func (r Request) UploadContent() ([]byte, bool) {
	if !ValidName(r.Name) {
		return nil, false
	}
	ext := strings.ToLower(filepath.Ext(r.Name))
	if r.Content == nil {
		return []byte(r.Text), (ext == ".txt" || ext == ".csv") && ValidText(r.Text)
	}
	if r.Text != "" || len(r.Content) > MaxUploadBytes {
		return nil, false
	}
	switch ext {
	case ".txt", ".csv":
		return r.Content, validTextContent(string(r.Content))
	case ".pdf":
		return r.Content, http.DetectContentType(r.Content) == "application/pdf"
	case ".png":
		return r.Content, http.DetectContentType(r.Content) == "image/png"
	case ".jpg", ".jpeg":
		return r.Content, http.DetectContentType(r.Content) == "image/jpeg"
	default:
		return nil, false
	}
}

// Folder is a fixed alias, never a path supplied by the administrator.
func ValidFolder(folder string) bool {
	switch folder {
	case "", "StationShare", "Documents", "Desktop", "Downloads", "Pictures", "Music", "Videos":
		return true
	}
	return false
}

func (r Request) Validate() error {
	if !ValidFolder(r.Folder) || !ValidPath(r.Path) {
		return ErrInvalid
	}
	switch r.Op {
	case "list":
		if r.Name != "" || r.Text != "" || r.Content != nil {
			return ErrInvalid
		}
	case "upload":
		if r.Folder != "" && r.Folder != "StationShare" {
			return ErrInvalid
		}
		if _, ok := r.UploadContent(); !ok {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}
func (r Result) validFor(q Request) bool {
	if r.ID != q.ID || len(r.Entries) > MaxEntries || (r.RootName != "" && !ValidName(r.RootName)) {
		return false
	}
	if r.Error != "" {
		return r.RootName == "" && len(r.Entries) == 0 && !r.Stored && !r.Truncated && !r.UploadAllowed && (r.Error == "unavailable" || r.Error == "disabled" || r.Error == "exists" || r.Error == "expired" || r.Error == "invalid" || r.Error == "denied" || r.Error == "consent_timeout" || r.Error == "scope_expired" || r.Error == "folder_unavailable" || r.Error == "cooldown" || r.Error == "dialog_unavailable")
	}
	if q.Op == "upload" {
		return r.RootName == "" && r.Stored && len(r.Entries) == 0 && !r.Truncated && !r.UploadAllowed
	}
	if r.Stored {
		return false
	}
	seen := map[string]bool{}
	for _, e := range r.Entries {
		key := e.Name
		if !ValidName(e.Name) || e.Size < 0 || e.Modified.IsZero() || e.Directory && e.Size != 0 || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}
