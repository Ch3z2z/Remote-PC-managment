//go:build !windows

package share

func ordinary(string) bool { return true }
