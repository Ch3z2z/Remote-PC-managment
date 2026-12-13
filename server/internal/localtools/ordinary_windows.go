//go:build windows

package localtools

import "syscall"

func ordinary(path string) bool {
	p, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return false
	}
	a, e := syscall.GetFileAttributes(p)
	return e == nil && a&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
