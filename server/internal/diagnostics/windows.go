//go:build windows

package diagnostics

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")

func cpu() (uint64, uint64, error) {
	var idle, k, user syscall.Filetime
	r, _, e := kernel.NewProc("GetSystemTimes").Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&user)))
	if r == 0 {
		return 0, 0, e
	}
	val := func(f syscall.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
	return val(k) + val(user), val(idle), nil
}

type memoryStatus struct {
	Length, Load                                                                         uint32
	Total, Available, TotalPage, AvailablePage, TotalVirtual, AvailableVirtual, Extended uint64
}

func memory() (uint64, uint64, error) {
	var m memoryStatus
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, e := kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return 0, 0, e
	}
	if m.Available > m.Total {
		return 0, 0, fmt.Errorf("invalid memory counters")
	}
	return m.Total - m.Available, m.Total, nil
}
func disk() (uint64, uint64, error) {
	root := os.Getenv("SystemDrive")
	if root == "" {
		root = "C:"
	}
	p, e := syscall.UTF16PtrFromString(root + `\`)
	if e != nil {
		return 0, 0, e
	}
	var available, total, free uint64
	r, _, e := kernel.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&available)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free)))
	if r == 0 {
		return 0, 0, e
	}
	return total, available, nil
}
func inventory(ctx context.Context) ([]string, string, error) {
	var result []string
	for _, key := range []string{`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, `HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`} {
		lines, e := fixedOutput(ctx, "reg.exe", "query", key, "/s", "/v", "DisplayName")
		if e != nil {
			continue
		}
		for _, line := range lines {
			if strings.HasPrefix(line, "DisplayName") {
				f := strings.SplitN(line, "REG_SZ", 2)
				if len(f) == 2 {
					result = append(result, strings.TrimSpace(f[1]))
				}
			}
		}
		if len(result) > 1000 {
			break
		}
	}
	if len(result) == 0 {
		return nil, "registry", fmt.Errorf("no accessible uninstall entries")
	}
	return result, "registry display names", nil
}
