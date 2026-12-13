//go:build linux

package diagnostics

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func cpu() (total, idle uint64, err error) {
	b, e := os.ReadFile("/proc/stat")
	if e != nil {
		return 0, 0, e
	}
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, fmt.Errorf("invalid /proc/stat")
	}
	for i, s := range f[1:] {
		if i >= 8 {
			break
		}
		n, e := strconv.ParseUint(s, 10, 64)
		if e != nil {
			return 0, 0, e
		}
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	return
}
func memory() (used, total uint64, err error) {
	b, e := os.ReadFile("/proc/meminfo")
	if e != nil {
		return 0, 0, e
	}
	var avail uint64
	found := false
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total, _ = strconv.ParseUint(f[1], 10, 64)
		case "MemAvailable:":
			avail, _ = strconv.ParseUint(f[1], 10, 64)
			found = true
		}
	}
	if !found || total == 0 || avail > total {
		return 0, 0, fmt.Errorf("invalid /proc/meminfo")
	}
	return (total - avail) * 1024, total * 1024, nil
}
func disk() (total, free uint64, err error) {
	var s syscall.Statfs_t
	if e := syscall.Statfs("/", &s); e != nil {
		return 0, 0, e
	}
	return s.Blocks * uint64(s.Bsize), s.Bavail * uint64(s.Bsize), nil
}
func inventory(ctx context.Context) ([]string, string, error) {
	if _, e := exec.LookPath("dpkg-query"); e == nil {
		l, e := fixedOutput(ctx, "dpkg-query", "-W", "-f=${Package}\t${Version}\n")
		return l, "dpkg", e
	}
	if _, e := exec.LookPath("rpm"); e == nil {
		l, e := fixedOutput(ctx, "rpm", "-qa", "--qf", "%{NAME}\t%{VERSION}-%{RELEASE}\n")
		return l, "rpm", e
	}
	if _, e := exec.LookPath("apk"); e == nil {
		l, e := fixedOutput(ctx, "apk", "info", "-v")
		return l, "apk", e
	}
	return nil, "", fmt.Errorf("unsupported package manager")
}
