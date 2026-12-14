// Package share defines the station's locally approved file access protocol.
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
	MaxEntries            = 200
	MaxTextBytes          = 32 << 10 // legacy text field
	MaxUploadBytes        = 2 << 20
	MaxUploadEnvelope     = 4 << 20
	MaxPendingUploadBytes = 16 << 20
	MaxPending            = 64
	RequestTimeout        = 45 * time.Second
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
	Drive     string    `json:"drive,omitempty"`
	Authorize bool      `json:"authorize,omitempty"`
	Offset    int       `json:"offset,omitempty"`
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
	Apps          *[]App  `json:"apps,omitempty"`
	ID            string  `json:"id"`
	RootName      string  `json:"root_name,omitempty"`
	Entries       []Entry `json:"entries,omitempty"`
	Truncated     bool    `json:"truncated,omitempty"`
	Stored        bool    `json:"stored,omitempty"`
	UploadAllowed bool    `json:"upload_allowed,omitempty"`
	DiskAccess    bool    `json:"disk_access,omitempty"`
	Content       *[]byte `json:"content,omitempty"`
	Deleted       bool    `json:"deleted,omitempty"`
	Error         string  `json:"error,omitempty"`
}

// Keep the same conservative name rules on Windows and Linux.
func ValidName(s string) bool {
	return len(s) <= 120 && !strings.HasPrefix(s, ".") && validDiskName(s)
}

func validDiskName(s string) bool {
	if s == "" || len(s) > 1020 || !utf8.ValidString(s) || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") || strings.ContainsAny(s, `\\/:*?"<>|`) {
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
	if r.IsApp() {
		if r.Drive != "" || r.Folder != "" || r.Path != "" || r.Authorize || r.Offset != 0 || r.Text != "" || r.Content != nil {
			return ErrInvalid
		}
		if r.Op == "app_list" && r.Name == "" || r.Op != "app_list" && validAppID(r.Name) {
			return nil
		}
		return ErrInvalid
	}
	if r.Drive != "" {
		return r.validateDisk()
	}
	if !ValidFolder(r.Folder) || !ValidPath(r.Path) || r.Authorize || r.Offset != 0 {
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

func (r Request) validateDisk() error {
	if len(r.Drive) != 1 || r.Drive[0] < 'A' || r.Drive[0] > 'Z' || r.Folder != "" || r.Text != "" ||
		len(r.Path) > 16384 || r.Offset < 0 || r.Offset > 10000000 || r.Offset%MaxEntries != 0 {
		return ErrInvalid
	}
	if r.Path != "" {
		for _, part := range strings.Split(r.Path, "/") {
			if !validDiskName(part) {
				return ErrInvalid
			}
		}
	}
	switch r.Op {
	case "disk_list":
		if r.Name == "" && r.Content == nil && (!r.Authorize || r.Path == "" && r.Offset == 0) {
			return nil
		}
	case "disk_upload":
		if validDiskName(r.Name) && !r.Authorize && r.Offset == 0 && r.Content != nil && len(r.Content) <= MaxUploadBytes {
			return nil
		}
	case "disk_download", "disk_delete":
		if validDiskName(r.Name) && !r.Authorize && r.Offset == 0 && r.Content == nil {
			return nil
		}
	}
	return ErrInvalid
}

func (r Result) validFor(q Request) bool {
	if r.ID != q.ID || len(r.Entries) > MaxEntries {
		return false
	}
	if r.Error != "" {
		if r.Apps != nil || r.RootName != "" || len(r.Entries) != 0 || r.Stored || r.Truncated || r.UploadAllowed || r.DiskAccess || r.Content != nil || r.Deleted {
			return false
		}
		switch r.Error {
		case "unavailable", "disabled", "exists", "expired", "invalid", "denied", "consent_timeout", "scope_expired", "folder_unavailable", "cooldown", "dialog_unavailable", "too_large", "app_missing", "app_running", "app_stopped":
			return true
		default:
			return false
		}
	}
	if q.IsApp() {
		return r.validApps(q)
	}
	if r.Apps != nil {
		return false
	}
	if q.Op != "list" && q.Op != "disk_list" {
		if r.RootName != "" || len(r.Entries) != 0 || r.Truncated || r.UploadAllowed || r.DiskAccess {
			return false
		}
		switch q.Op {
		case "upload", "disk_upload":
			return r.Stored && r.Content == nil && !r.Deleted
		case "disk_download":
			return q.Drive != "" && !r.Stored && r.Content != nil && *r.Content != nil && len(*r.Content) <= MaxUploadBytes && !r.Deleted
		case "disk_delete":
			return q.Drive != "" && !r.Stored && r.Content == nil && r.Deleted
		default:
			return false
		}
	}
	if r.Stored || r.Deleted || r.Content != nil || r.DiskAccess != (q.Drive != "") {
		return false
	}
	validName := ValidName
	if q.Drive != "" {
		validName = validDiskName
		if r.RootName != q.Drive+":" || !r.UploadAllowed {
			return false
		}
	} else if r.RootName != "" && !ValidName(r.RootName) {
		return false
	}
	seen := map[string]bool{}
	for _, e := range r.Entries {
		key := e.Name
		if !validName(e.Name) || e.Size < 0 || e.Modified.IsZero() || e.Directory && e.Size != 0 || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}
