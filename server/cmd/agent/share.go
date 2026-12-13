package main

import (
	"context"
	"rmm.local/server/internal/share"
)

func (c *client) sharePoll(ctx context.Context, local *share.Local) error {
	if local == nil {
		return nil
	}
	var request *share.Request
	if e := c.wsCall(ctx, "share_claim", struct{}{}, &request); e != nil || request == nil {
		return e
	}
	result := local.Execute(*request)
	return c.wsCall(ctx, "share_result", result, nil)
}
