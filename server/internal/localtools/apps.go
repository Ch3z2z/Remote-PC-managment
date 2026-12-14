package localtools

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ReadAppCatalog loads the list selected by the local operator.
func ReadAppCatalog(catalog string) (map[string]string, error) {
	f, e := os.Open(catalog)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil {
		return nil, e
	}
	if len(b) > 65536 {
		return nil, errors.New("catalog too large")
	}
	var allowed map[string]string
	if e = json.Unmarshal(b, &allowed); e != nil {
		return nil, e
	}
	if len(allowed) == 0 || len(allowed) > 100 {
		return nil, errors.New("catalog must have 1–100 entries")
	}
	for id, p := range allowed {
		if id == "" || strings.ContainsAny(id, " \t\r\n") || !filepath.IsAbs(p) || strings.ContainsAny(p, "\x00\r\n") || (runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(p), ".exe")) {
			return nil, errors.New("catalog requires simple IDs and absolute executable paths")
		}
	}
	return allowed, nil
}
