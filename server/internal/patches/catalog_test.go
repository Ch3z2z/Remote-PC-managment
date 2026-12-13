package patches

import (
	"strings"
	"testing"
)

func TestLocalCatalogRequiresApprovedExecutableAndDigest(t *testing.T) {
	const sum = `"sha256":"1234567890ABCDEF1234567890ABCDEF1234567890ABCDEF1234567890ABCDEF"`
	for _, test := range []struct {
		name  string
		entry string
		valid bool
	}{
		{"HTTPS installer", `"url":"https://vendor.example/patch.exe",` + sum, true},
		{"local installer", `"file":"verified-patch.EXE",` + sum, true},
		{"batch file", `"file":"patch.bat",` + sum, false},
		{"traversal", `"file":"../patch.exe",` + sum, false},
		{"overwrite source", `"url":"https://vendor.example/patch.exe","file":"patch.exe",` + sum, false},
		{"plain HTTP", `"url":"http://vendor.example/patch.exe",` + sum, false},
		{"missing digest", `"file":"patch.exe"`, false},
		{"command field", `"file":"patch.exe","command":"anything",` + sum, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := readPackage(strings.NewReader(`{"approved-42":{`+test.entry+`}}`), "approved-42")
			if (err == nil) != test.valid {
				t.Fatalf("valid = %v; err = %v", test.valid, err)
			}
		})
	}
	if _, err := readPackage(strings.NewReader(`{}`), "unapproved"); err == nil {
		t.Fatal("an absent local package was accepted")
	}
}
