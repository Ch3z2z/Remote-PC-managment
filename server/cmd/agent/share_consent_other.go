//go:build !windows

package main

import (
	"context"
	"os"

	"rmm.local/server/internal/share"
)

// Non-Windows agents have no native dialog. Retain the explicit local opt-in.
func shareExecutor(_ context.Context, root, _ string) func(context.Context, share.Request) share.Result {
	return func(ctx context.Context, q share.Request) share.Result {
		if q.IsApp() {
			return share.Result{ID: q.ID, Error: "disabled"}
		}
		if ctx.Err() != nil {
			return share.Result{ID: q.ID, Error: "expired"}
		}
		if q.Drive != "" || q.Folder != "" && q.Folder != "StationShare" {
			return share.Result{ID: q.ID, Error: "folder_unavailable"}
		}
		if root == "" || os.Getenv("RMM_SHARE_FILES") != "1" {
			return share.Result{ID: q.ID, Error: "disabled"}
		}
		local, err := share.OpenLocal(root, os.Getenv("RMM_SHARE_UPLOAD") == "1")
		if err != nil {
			return share.Result{ID: q.ID, Error: "unavailable"}
		}
		return local.Execute(q)
	}
}
