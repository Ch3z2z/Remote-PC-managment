//go:build windows

package main

import (
	"context"
	"log"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"rmm.local/server/internal/localtools"
	"rmm.local/server/internal/share"
)

// Keep at most one native dialog alive. A response after the request deadline
// is discarded, even if the user later confirms the dialog.
func nativeShareDialog[T any](ctx context.Context, busy chan struct{}, fn func() T) T {
	var zero T
	if ctx.Err() != nil {
		return zero
	}
	select {
	case busy <- struct{}{}:
	default:
		return zero
	}
	reply := make(chan T, 1)
	go func() {
		runtime.LockOSThread()
		result := fn()
		runtime.UnlockOSThread()
		<-busy
		reply <- result
	}()
	select {
	case <-ctx.Done():
		return zero
	case result := <-reply:
		if ctx.Err() != nil {
			return zero
		}
		return result
	}
}

func shareExecutor(ctx context.Context, root, server string) func(context.Context, share.Request) share.Result {
	busy := make(chan struct{}, 1)
	ask := func(ctx context.Context, text string) bool {
		return nativeShareDialog(ctx, busy, func() bool {
			title, e := syscall.UTF16PtrFromString("Station Agent — запрос администратора")
			if e != nil {
				return false
			}
			body, e := syscall.UTF16PtrFromString(text)
			if e != nil || ctx.Err() != nil {
				return false
			}
			result, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x4|0x20|0x100|0x10000|0x40000)
			runtime.KeepAlive(body)
			runtime.KeepAlive(title)
			return result == 6
		})
	}
	consent := share.NewConsent(root, server, ask)
	if file := os.Getenv("RMM_APP_CATALOG"); file != "" {
		catalog, err := localtools.ReadAppCatalog(file)
		if err != nil {
			log.Print("Station apps: invalid local catalog")
		} else {
			consent.ConfigureApps(catalog)
		}
	} else {
		consent.ConfigureApps(share.DiscoverApps(ctx))
	}
	return consent.Execute
}
