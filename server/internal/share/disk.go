package share

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (c *Consent) executeDisk(ctx context.Context, q Request) Result {
	r := Result{ID: q.ID}
	root := c.diskRoot(q.Drive)
	if root == "" {
		r.Error = "folder_unavailable"
		return r
	}
	scope := "disk:" + q.Drive + ":" + root
	grant := q.Requester != "" && c.reader == q.Requester && c.selected == scope && time.Now().Before(c.readUntil)
	if q.Requester == "" || !grant && !q.Authorize {
		r.Error = "scope_expired"
		return r
	}
	if q.Authorize {
		c.reader, c.selected, c.readUntil = "", "", time.Time{}
		message := fmt.Sprintf("Администратор Station (%s) запрашивает доступ ко всему диску %s.\n\nРазрешить просмотр папок и имён файлов на 5 минут? Скачивание, запись и окончательное удаление каждого файла потребуют отдельного подтверждения.\n\nОтветьте в течение 30 секунд.", c.server, q.Drive+":")
		if r.Error = c.approve(ctx, q, message); r.Error != "" {
			return r
		}
		c.reader, c.selected = q.Requester, scope
		c.readUntil = time.Now().Add(consentDuration)
	}
	if r.Error = diskDeadline(ctx, q, c.readUntil); r.Error != "" {
		return r
	}
	dir, err := openDiskDirectory(root, q.Path)
	if err != nil {
		r.Error = "unavailable"
		return r
	}
	defer dir.Close()

	if q.Op == "disk_list" {
		return listDiskDirectory(ctx, dir, q, c.readUntil)
	}
	var before os.FileInfo
	var description string
	if q.Op == "disk_upload" {
		description = fmt.Sprintf("Записать новый файл (%d байт)?", len(q.Content))
	} else {
		before, err = dir.Lstat(q.Name)
		if err != nil || !before.Mode().IsRegular() || !ordinary(filepath.Join(dir.Name(), q.Name)) {
			r.Error = "unavailable"
			return r
		}
		description = "Передать содержимое этого файла администратору?"
		if q.Op == "disk_delete" {
			description = "Удалить этот файл с диска без перемещения в корзину?"
		} else if before.Size() > MaxUploadBytes {
			r.Error = "too_large"
			return r
		}
	}
	message := fmt.Sprintf("Администратор Station (%s) запрашивает действие с файлом:\n%s\n\n%s\n\nОтветьте в течение 30 секунд.", c.server, filepath.Join(dir.Name(), q.Name), description)
	if r.Error = c.approve(ctx, q, message); r.Error != "" {
		return r
	}
	if r.Error = diskDeadline(ctx, q, c.readUntil); r.Error != "" {
		return r
	}
	if before != nil {
		current, err := dir.Lstat(q.Name)
		if err != nil || !current.Mode().IsRegular() || !os.SameFile(before, current) ||
			current.Size() != before.Size() || !current.ModTime().Equal(before.ModTime()) || !ordinary(filepath.Join(dir.Name(), q.Name)) {
			r.Error = "unavailable"
			return r
		}
	}
	switch q.Op {
	case "disk_upload":
		r.Error = writeNewDiskFile(dir, q)
		r.Stored = r.Error == ""
	case "disk_download":
		r.Content, r.Error = readDiskFile(dir, q.Name, before)
	case "disk_delete":
		if err := dir.Remove(q.Name); err != nil {
			r.Error = "unavailable"
		}
		r.Deleted = r.Error == ""
	}
	return r
}

func diskDeadline(ctx context.Context, q Request, until time.Time) string {
	if ctx.Err() != nil || !time.Now().Before(q.Expires) {
		return "expired"
	}
	if !time.Now().Before(until) {
		return "scope_expired"
	}
	return ""
}

func openDiskDirectory(root, path string) (*os.Root, error) {
	dir, err := os.OpenRoot(root)
	if err != nil || path == "" {
		return dir, err
	}
	// Anchor every hop and reject directory aliases, including junctions.
	for _, name := range strings.Split(path, "/") {
		info, err := dir.Lstat(name)
		if err != nil || !info.IsDir() || !ordinary(filepath.Join(dir.Name(), name)) {
			dir.Close()
			return nil, ErrUnavailable
		}
		next, err := dir.OpenRoot(name)
		dir.Close()
		if err != nil {
			return nil, err
		}
		current, err := next.Stat(".")
		if err != nil || !os.SameFile(info, current) {
			next.Close()
			return nil, ErrUnavailable
		}
		dir = next
	}
	return dir, nil
}

func listDiskDirectory(ctx context.Context, dir *os.Root, q Request, until time.Time) Result {
	r := Result{ID: q.ID}
	f, err := dir.Open(".")
	if err != nil {
		r.Error = "unavailable"
		return r
	}
	defer f.Close()
	for skipped := 0; skipped < q.Offset; skipped += MaxEntries {
		if r.Error = diskDeadline(ctx, q, until); r.Error != "" {
			return r
		}
		if _, err := f.ReadDir(MaxEntries); err != nil {
			if !errors.Is(err, io.EOF) {
				r.Error = "unavailable"
				return r
			}
			break
		}
	}
	items, err := f.ReadDir(MaxEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		r.Error = "unavailable"
		return r
	}
	if r.Error = diskDeadline(ctx, q, until); r.Error != "" {
		return r
	}
	r.RootName, r.DiskAccess, r.UploadAllowed = q.Drive+":", true, true
	r.Truncated = len(items) > MaxEntries
	if r.Truncated {
		items = items[:MaxEntries]
	}
	for _, d := range items {
		if !validDiskName(d.Name()) || d.Type()&os.ModeSymlink != 0 || !ordinary(filepath.Join(dir.Name(), d.Name())) {
			continue
		}
		info, err := d.Info()
		if err != nil || !info.IsDir() && !info.Mode().IsRegular() {
			continue
		}
		entry := Entry{Name: d.Name(), Directory: info.IsDir(), Modified: info.ModTime().UTC()}
		if !entry.Directory {
			entry.Size = info.Size()
		}
		r.Entries = append(r.Entries, entry)
	}
	return r
}

func writeNewDiskFile(dir *os.Root, q Request) string {
	f, err := dir.OpenFile(q.Name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return "exists"
	}
	if err != nil {
		return "unavailable"
	}
	created, statErr := f.Stat()
	_, writeErr := f.Write(q.Content)
	if closeErr := f.Close(); writeErr != nil || closeErr != nil {
		if current, err := dir.Lstat(q.Name); statErr == nil && err == nil && os.SameFile(created, current) {
			_ = dir.Remove(q.Name)
		}
		return "unavailable"
	}
	return ""
}

func readDiskFile(dir *os.Root, name string, approved os.FileInfo) (*[]byte, string) {
	f, err := dir.Open(name)
	if err != nil {
		return nil, "unavailable"
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(approved, current) {
		return nil, "unavailable"
	}
	content, err := io.ReadAll(io.LimitReader(f, MaxUploadBytes+1))
	if err != nil {
		return nil, "unavailable"
	}
	if len(content) > MaxUploadBytes {
		return nil, "too_large"
	}
	return &content, ""
}
