package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"rmm.local/server/internal/agentsetup"
)

func loadAgentConfig() (agentsetup.Config, error) {
	var config agentsetup.Config
	path := os.Getenv("RMM_CONFIG")
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			return config, err
		}
		path = filepath.Join(filepath.Dir(exe), agentsetup.ConfigName)
		config, err = readAgentConfig(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return config, err
		}
	} else {
		var err error
		config, err = readAgentConfig(path)
		if err != nil {
			return config, err
		}
	}

	config.ServerURL = strings.TrimRight(config.ServerURL, "/")
	if url := strings.TrimRight(os.Getenv("RMM_URL"), "/"); url != "" && url != config.ServerURL {
		// Keep the bundled token bound to the server for which it was issued.
		config = agentsetup.Config{ServerURL: url}
	}
	if token := os.Getenv("RMM_ENROLLMENT"); token != "" {
		config.EnrollmentToken = token
	}
	return config, nil
}

func readAgentConfig(path string) (agentsetup.Config, error) {
	var config agentsetup.Config
	file, err := os.Open(path)
	if err != nil {
		return config, err
	}
	defer file.Close()
	const maxSize = 16 << 10
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return config, err
	}
	if len(data) > maxSize || json.Unmarshal(data, &config) != nil || config.ServerURL == "" {
		return config, fmt.Errorf("invalid agent configuration: %s", path)
	}
	return config, nil
}

func readAgentIdentity(path, origin string) (identity, error) {
	var id identity
	data, err := os.ReadFile(path)
	if err != nil {
		return id, err
	}
	if json.Unmarshal(data, &id) != nil || id.URL != origin || validateIdentity(id) != nil {
		return identity{}, errors.New("invalid identity or server mismatch; review the agent state file")
	}
	return id, nil
}
