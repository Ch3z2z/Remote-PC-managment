//go:build !windows

package share

func fixedDiskRoot(string) string { return "" }
