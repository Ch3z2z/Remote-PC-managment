package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBundleConfigurationIsBoundToItsServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "station-agent.json")
	if err := os.WriteFile(path, []byte(`{"server_url":"https://rmm.example.test/","enrollment_token":"bundle-token","require_mtls":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RMM_CONFIG", path)
	t.Setenv("RMM_URL", "")
	t.Setenv("RMM_ENROLLMENT", "")
	config, err := loadAgentConfig()
	if err != nil || config.ServerURL != "https://rmm.example.test" || config.EnrollmentToken != "bundle-token" || !config.RequireMTLS {
		t.Fatal("could not load the bundled settings", err)
	}
	t.Setenv("RMM_URL", "https://another.example.test")
	config, err = loadAgentConfig()
	if err != nil || config.ServerURL != "https://another.example.test" || config.EnrollmentToken != "" {
		t.Fatal("the enrollment token was not isolated from an unrelated URL override", err)
	}
	t.Setenv("RMM_ENROLLMENT", "explicit-token")
	config, err = loadAgentConfig()
	if err != nil || config.EnrollmentToken != "explicit-token" {
		t.Fatal("explicit enrollment settings did not take precedence", err)
	}
}
