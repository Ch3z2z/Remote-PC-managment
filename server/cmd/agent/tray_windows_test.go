package main

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestLogBufferKeepsRecentMessages(t *testing.T) {
	var logs windowLog
	first := strings.Repeat("a", maxLogBytes)
	if n, err := logs.Write([]byte(first)); n != len(first) || err != nil {
		t.Fatalf("initial write: %d %v", n, err)
	}
	_, _ = logs.Write([]byte("new message"))
	if got := logs.snapshot(); len(got) != maxLogBytes || !strings.HasSuffix(got, "new message") {
		t.Fatal("rolling log did not retain the newest message")
	}
}

func TestTrayNotificationShowsLogsAndCloseHidesWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w, err := newTrayWindow()
	if err != nil {
		t.Fatal(err)
	}
	defer w.dispose()
	if !w.addIcon() {
		// A service session may lack Explorer. The window behavior is the same once the icon exists.
		t.Log("Windows shell has no notification area in this session")
		w.iconShown = true
	} else {
		t.Log("Shell accepted the Station Agent notification icon")
	}
	visible := func() bool {
		shown, _, _ := isWindowVisible.Call(w.window)
		return shown != 0
	}
	if visible() {
		t.Fatal("log window started visible")
	}
	_, _ = w.logs.Write([]byte("Первая запись\n"))
	sendMessage.Call(w.window, msgTray, 0, ninSelect)
	if !visible() {
		t.Fatal("tray notification did not open the log window")
	}
	getText := user32.NewProc("GetWindowTextW")
	assertLog := func(want string) {
		t.Helper()
		var buffer [128]uint16
		getText.Call(w.edit, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
		if got := windows.UTF16ToString(buffer[:]); got != want {
			t.Fatalf("log window text %q, want %q", got, want)
		}
	}
	assertLog("Первая запись\r\n")
	_, _ = w.logs.Write([]byte("new message\n"))
	sendMessage.Call(w.window, msgLogChanged, 0, 0)
	assertLog("Первая запись\r\nnew message\r\n")
	sendMessage.Call(w.window, wmClose, 0, 0)
	if visible() || w.window == 0 {
		t.Fatal("closing logs should hide the window while keeping the agent active")
	}
	sendMessage.Call(w.window, msgTray, 0, wmLButtonUp)
	if !visible() {
		t.Fatal("second click did not reopen the window")
	}
	sendMessage.Call(w.window, msgExit, 0, 0)
	if err := messageLoop(); err != nil {
		t.Fatal(err)
	}
	if w.window != 0 || w.iconShown {
		t.Fatal("exit did not remove the icon and window")
	}
}
