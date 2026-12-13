//go:build !windows

package patches

func rejectReparse(path string) error { return nil }
