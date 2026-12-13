// Package diagnostics contains read-only, fixed system probes. It does not interpret commands from the network.
package diagnostics

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type Sample struct {
	CPU   float64 `json:"cpu_usage"`
	RAM   float64 `json:"mem_usage"`
	Total float64 `json:"disk_total_gb"`
	Free  float64 `json:"disk_free_gb"`
}

func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) * 100 / float64(total)
}
func Collect(ctx context.Context) (Sample, error) {
	a, b, e := cpu()
	if e != nil {
		return Sample{}, e
	}
	select {
	case <-ctx.Done():
		return Sample{}, ctx.Err()
	case <-time.After(500 * time.Millisecond):
	}
	c, d, e := cpu()
	if e != nil {
		return Sample{}, e
	}
	if c < a || d < b || d-b > c-a {
		return Sample{}, fmt.Errorf("invalid CPU counters")
	}
	used, total, e := memory()
	if e != nil {
		return Sample{}, e
	}
	all, free, e := disk()
	if e != nil {
		return Sample{}, e
	}
	return Sample{percent((c-a)-(d-b), c-a), percent(used, total), float64(all) / 1e9, float64(free) / 1e9}, nil
}
func Health(ctx context.Context) (map[string]any, error) {
	s, e := Collect(ctx)
	if e != nil {
		return nil, e
	}
	h, _ := os.Hostname()
	return map[string]any{"hostname": h, "os": runtime.GOOS, "arch": runtime.GOARCH, "logical_cpus": runtime.NumCPU(), "sample": s}, nil
}
func Inventory(ctx context.Context) (map[string]any, error) {
	lines, source, e := inventory(ctx)
	if e != nil {
		return nil, e
	}
	return map[string]any{"source": source, "items": lines, "note": "Read-only package inventory; capped at 40000 bytes and may omit portable applications."}, nil
}

// fixedOutput caps network-bound inventory and never accepts user-provided arguments.
func fixedOutput(ctx context.Context, name string, args ...string) ([]string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out limited
	cmd.Stdout = &out
	if e := cmd.Run(); e != nil {
		return nil, e
	}
	lines := strings.Split(strings.TrimSpace(out.b.String()), "\n")
	res := []string{}
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			res = append(res, l)
		}
	}
	return res, nil
}

type limited struct{ b strings.Builder }

func (l *limited) Write(p []byte) (int, error) {
	n := 40000 - l.b.Len()
	if n > 0 {
		if n > len(p) {
			n = len(p)
		}
		l.b.Write(p[:n])
	}
	return len(p), nil
}
