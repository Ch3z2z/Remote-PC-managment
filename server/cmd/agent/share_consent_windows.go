//go:build windows

package main

import (
	"context"
	"runtime"
	"syscall"
	"unsafe"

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

// Only the interactive station user can choose the folder. The returned path
// is independently validated by share.NewScopedConsent.
func chooseShareFolder(home string) string {
	ole32 := syscall.NewLazyDLL("ole32.dll")
	shell32 := syscall.NewLazyDLL("shell32.dll")
	coInit := ole32.NewProc("CoInitializeEx")
	coUninit := ole32.NewProc("CoUninitialize")
	coFree := ole32.NewProc("CoTaskMemFree")
	hr, _, _ := coInit.Call(0, 2) // apartment-threaded
	if int32(hr) < 0 {
		return ""
	}
	defer coUninit.Call()
	homeUTF, e := syscall.UTF16PtrFromString(home)
	if e != nil {
		return ""
	}
	root, _, _ := shell32.NewProc("ILCreateFromPathW").Call(uintptr(unsafe.Pointer(homeUTF)))
	runtime.KeepAlive(homeUTF)
	if root == 0 {
		return ""
	}
	defer coFree.Call(root)
	title, e := syscall.UTF16PtrFromString("Выберите личную папку для просмотра. Запись доступна только в StationShare.")
	if e != nil {
		return ""
	}
	display := make([]uint16, 260)
	path := make([]uint16, 260)
	type browseInfo struct {
		Owner, Root     uintptr
		Display, Title  *uint16
		Flags           uint32
		Callback, Param uintptr
		Image           int32
	}
	info := browseInfo{Root: root, Display: &display[0], Title: title, Flags: 0x1 | 0x40 | 0x200} // filesystem, new UI, no new folder button
	selected, _, _ := shell32.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	runtime.KeepAlive(display)
	runtime.KeepAlive(title)
	if selected == 0 {
		return ""
	}
	defer coFree.Call(selected)
	ok, _, _ := shell32.NewProc("SHGetPathFromIDListW").Call(selected, uintptr(unsafe.Pointer(&path[0])))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(path)
}

func shareExecutor(root, server string) func(context.Context, share.Request) share.Result {
	busy := make(chan struct{}, 1)
	ask := func(ctx context.Context, text string) bool {
		return nativeShareDialog(ctx, busy, func() bool {
			title, e := syscall.UTF16PtrFromString("Station Agent — запрос доступа к файлам")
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
	choose := func(ctx context.Context, home string) string {
		return nativeShareDialog(ctx, busy, func() string {
			if ctx.Err() != nil {
				return ""
			}
			return chooseShareFolder(home)
		})
	}
	consent := share.NewScopedConsent(root, server, ask, choose)
	return consent.Execute
}
