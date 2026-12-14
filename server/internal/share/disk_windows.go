//go:build windows

package share

import "golang.org/x/sys/windows"

func fixedDiskRoot(drive string) string {
	root := drive + `:\`
	p, _ := windows.UTF16PtrFromString(root)
	if windows.GetDriveType(p) != windows.DRIVE_FIXED {
		return ""
	}
	return root
}
