package patches

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCatalogRejectsWindowsDeviceNames(t *testing.T) {
	for _, name := range []string{"CON.exe", "prn.EXE", "aux.backup.exe", "NUL.exe", "COM1.exe", "com9.update.exe", "LPT1.exe", "lpt9.exe", "../patch.exe", "patch.exe:stream", "patch.exe ", "patch.bat"} {
		t.Run(name, func(t *testing.T) {
			entry, err := json.Marshal(map[string]Package{"approved": {File: name, SHA256: strings.Repeat("a", 64)}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := readPackage(strings.NewReader(string(entry)), "approved"); err == nil {
				t.Fatal("unsafe local filename accepted")
			}
		})
	}
	for _, name := range []string{"security-2026.exe", "COM10.exe", "vendor.update.EXE"} {
		t.Run(name, func(t *testing.T) {
			entry, err := json.Marshal(map[string]Package{"approved": {File: name, SHA256: strings.Repeat("A", 64)}})
			if err != nil {
				t.Fatal(err)
			}
			pkg, err := readPackage(strings.NewReader(string(entry)), "approved")
			if err != nil {
				t.Fatal(err)
			}
			if pkg.File != name || pkg.SHA256 != strings.Repeat("a", 64) {
				t.Fatalf("unexpected normalized package: %+v", pkg)
			}
		})
	}
}
