//go:build windows

package share

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const appPathsKey = `Software\Microsoft\Windows\CurrentVersion\App Paths`

// DiscoverApps reads the locally registered desktop launchers.
func DiscoverApps(ctx context.Context) map[string]string {
	catalog := make(map[string]string)
	windowsDir, err := windows.GetWindowsDirectory()
	if err != nil {
		return catalog
	}
	candidates := registeredAppPaths()
	candidates = append(candidates, startMenuAppPaths(ctx)...)
	sort.Strings(candidates)
	for _, path := range candidates {
		if ctx.Err() != nil || len(catalog) == maxAppEntries {
			break
		}
		path = filepath.Clean(path)
		if !discoveredAppPath(path, windowsDir) {
			continue
		}
		hash := sha256.Sum256([]byte(strings.ToLower(path)))
		catalog[hex.EncodeToString(hash[:16])] = path
	}
	return catalog
}

func discoveredAppPath(path, windowsDir string) bool {
	if !localAppPath(path) || !filepath.IsAbs(windowsDir) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(resolved, path) || !ordinary(path) {
		return false
	}
	relative, err := filepath.Rel(strings.ToLower(windowsDir), strings.ToLower(path))
	if err == nil && relative != ".." && !strings.HasPrefix(relative, `..\`) {
		return false
	}
	name := strings.ToLower(filepath.Base(path))
	switch name {
	case "cmd.exe", "powershell.exe", "pwsh.exe", "wscript.exe", "cscript.exe", "mshta.exe", "rundll32.exe", "regsvr32.exe", "msiexec.exe":
		return false
	}
	if strings.Contains(name, "uninstall") || strings.HasPrefix(name, "unins0") ||
		name == "setup.exe" || name == "update.exe" || name == "updater.exe" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func registeredAppPaths() []string {
	var paths []string
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			key, err := registry.OpenKey(root, appPathsKey, registry.READ|view)
			if err != nil {
				continue
			}
			names, _ := key.ReadSubKeyNames(2000)
			for _, name := range names {
				app, err := registry.OpenKey(key, name, registry.QUERY_VALUE|view)
				if err != nil {
					continue
				}
				path, kind, err := app.GetStringValue("")
				app.Close()
				if err != nil {
					continue
				}
				if kind == registry.EXPAND_SZ {
					path, err = registry.ExpandString(path)
					if err != nil {
						continue
					}
				}
				paths = append(paths, strings.Trim(strings.TrimSpace(path), `"`))
			}
			key.Close()
		}
	}
	return paths
}

// This fixed script reads shortcut properties. Targets are returned as data.
const readStartMenuLinks = `
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
$shell = New-Object -ComObject WScript.Shell
$roots = [Environment]::GetFolderPath('Programs'), [Environment]::GetFolderPath('CommonPrograms')
$paths = @(
  foreach ($root in $roots) {
    if (!$root -or $root -notmatch '^[A-Za-z]:\\') { continue }
    Get-ChildItem -LiteralPath $root -Filter '*.lnk' -File -Recurse -ErrorAction SilentlyContinue |
      Select-Object -First 2000 | ForEach-Object {
        if ($_.Attributes -band [IO.FileAttributes]::ReparsePoint) { return }
        try {
          $link = $shell.CreateShortcut($_.FullName)
          if (!$link.Arguments -and $link.TargetPath.Length -le 1024) { $link.TargetPath }
        } catch {}
      }
  }
)
ConvertTo-Json -InputObject $paths -Compress
`

func startMenuAppPaths(ctx context.Context) []string {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	powershell := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, powershell, "-NoProfile", "-NonInteractive", "-Command", readStartMenuLinks)
	cmd.Dir = system
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var paths []string
	if json.Unmarshal(out, &paths) != nil {
		return nil
	}
	return paths
}
