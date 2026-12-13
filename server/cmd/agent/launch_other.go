//go:build !windows

package main

import "context"

func launchAgent(ctx context.Context) error {
	return run(ctx)
}
