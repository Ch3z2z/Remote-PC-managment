//go:build windows

package main

import (
	"context"
	"runtime"
	"syscall"
	"unsafe"

	"rmm.local/server/internal/share"
)

func shareExecutor(root, server string) func(context.Context, share.Request) share.Result {
	// Keep at most one native dialog alive. A response after the request
	// deadline is discarded, even if the user later clicks Yes.
	busy := make(chan struct{}, 1)
	consent := share.NewConsent(root, server, func(ctx context.Context, text string) bool {
		if ctx.Err() != nil {
			return false
		}
		select {
		case busy <- struct{}{}:
		default:
			return false
		}
		reply := make(chan bool, 1)
		go func() {
			defer func() { <-busy }()
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			title, e := syscall.UTF16PtrFromString("Station Agent — запрос доступа к файлам")
			if e != nil {
				reply <- false
				return
			}
			body, e := syscall.UTF16PtrFromString(text)
			if e != nil || ctx.Err() != nil {
				reply <- false
				return
			}
			// MB_YESNO | MB_ICONQUESTION | MB_DEFBUTTON2 | MB_SETFOREGROUND | MB_TOPMOST.
			result, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x4|0x20|0x100|0x10000|0x40000)
			runtime.KeepAlive(body)
			runtime.KeepAlive(title)
			reply <- result == 6
		}()
		select {
		case <-ctx.Done():
			return false
		case allowed := <-reply:
			return allowed && ctx.Err() == nil
		}
	})
	return consent.Execute
}
