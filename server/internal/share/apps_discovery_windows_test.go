//go:build windows

package share

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoveredAppsExcludeSystemAndInstallerPaths(t *testing.T) {
	base := t.TempDir()
	windowsDir := filepath.Join(base, "Windows")
	for _, tt := range []struct {
		path string
		want bool
	}{
		{filepath.Join(base, "Editor", "editor.exe"), true},
		{filepath.Join(base, "WindowsEditor", "editor.exe"), true},
		{filepath.Join(windowsDir, "System32", "editor.exe"), false},
		{filepath.Join(base, "Editor", "uninstall.exe"), false},
		{filepath.Join(base, "Editor", "pwsh.exe"), false},
		{filepath.Join(base, "Editor", "script.cmd"), false},
	} {
		if err := os.MkdirAll(filepath.Dir(tt.path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tt.path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := discoveredAppPath(tt.path, windowsDir); got != tt.want {
			t.Errorf("discoveredAppPath(%q) = %t, want %t", tt.path, got, tt.want)
		}
	}
}
