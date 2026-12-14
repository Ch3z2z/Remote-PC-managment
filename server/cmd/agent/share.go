package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"rmm.local/server/internal/share"
)

func (c *client) runShare(ctx context.Context) {
	home, e := os.UserHomeDir()
	root := ""
	if e == nil {
		root = filepath.Join(home, "StationShare")
	}
	execute := shareExecutor(ctx, root, c.base)
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if e := c.sharePoll(ctx, execute); e != nil && ctx.Err() == nil {
				log.Print("StationShare: ", e)
			}
		}
	}
}

func (c *client) sharePoll(ctx context.Context, execute func(context.Context, share.Request) share.Result) error {
	var request *share.Request
	if e := c.wsCall(ctx, "share_claim", struct{}{}, &request); e != nil || request == nil {
		return e
	}
	result := execute(ctx, *request)
	return c.wsCall(ctx, "share_result", result, nil)
}
