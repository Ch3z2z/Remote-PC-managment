package main

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	shell32         = windows.NewLazySystemDLL("shell32.dll")
	gdi32           = windows.NewLazySystemDLL("gdi32.dll")
	getModuleHandle = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")

	registerClass     = user32.NewProc("RegisterClassW")
	unregisterClass   = user32.NewProc("UnregisterClassW")
	createWindow      = user32.NewProc("CreateWindowExW")
	defaultWindowProc = user32.NewProc("DefWindowProcW")
	destroyWindow     = user32.NewProc("DestroyWindow")
	showWindow        = user32.NewProc("ShowWindow")
	moveWindow        = user32.NewProc("MoveWindow")
	getClientRect     = user32.NewProc("GetClientRect")
	isWindowVisible   = user32.NewProc("IsWindowVisible")
	setForeground     = user32.NewProc("SetForegroundWindow")
	setFocus          = user32.NewProc("SetFocus")
	setWindowText     = user32.NewProc("SetWindowTextW")
	loadIcon          = user32.NewProc("LoadIconW")
	loadCursor        = user32.NewProc("LoadCursorW")
	getMessage        = user32.NewProc("GetMessageW")
	translateMessage  = user32.NewProc("TranslateMessage")
	dispatchMessage   = user32.NewProc("DispatchMessageW")
	registerMessage   = user32.NewProc("RegisterWindowMessageW")
	postMessage       = user32.NewProc("PostMessageW")
	sendMessage       = user32.NewProc("SendMessageW")
	postQuitMessage   = user32.NewProc("PostQuitMessage")
	createPopupMenu   = user32.NewProc("CreatePopupMenu")
	appendMenu        = user32.NewProc("AppendMenuW")
	trackPopupMenu    = user32.NewProc("TrackPopupMenuEx")
	destroyMenu       = user32.NewProc("DestroyMenu")
	getCursorPos      = user32.NewProc("GetCursorPos")
	messageBox        = user32.NewProc("MessageBoxW")
	notifyIcon        = shell32.NewProc("Shell_NotifyIconW")
	createFont        = gdi32.NewProc("CreateFontW")
	deleteObject      = gdi32.NewProc("DeleteObject")
)

const (
	wmSize        = 0x0005
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmSetFont     = 0x0030
	wmContextMenu = 0x007b
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmApp         = 0x8000
	msgTray       = wmApp + 1
	msgLogChanged = wmApp + 2
	msgExit       = wmApp + 3
	msgAgentError = wmApp + 4

	wsOverlappedWindow = 0x00cf0000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsVScroll          = 0x00200000
	esMultiline        = 0x0004
	esAutoVScroll      = 0x0040
	esReadOnly         = 0x0800
	esNoHideSel        = 0x0100
	emSetSel           = 0x00b1
	emGetSel           = 0x00b0
	emScrollCaret      = 0x00b7
	cnDefault          = 0x80000000

	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4
	nifMessage    = 0x01
	nifIcon       = 0x02
	nifTip        = 0x04
	nifShowTip    = 0x80
	ninSelect     = 0x0400
	ninKeySelect  = 0x0401
	menuOpen      = 1
	menuExit      = 2
	maxLogBytes   = 48 << 10
)

type point struct{ x, y int32 }
type rect struct{ left, top, right, bottom int32 }

type windowClass struct {
	style             uint32
	proc              uintptr
	classExtra, extra int32
	instance          uintptr
	icon              uintptr
	cursor            uintptr
	background        uintptr
	menu, name        *uint16
}

type windowMessage struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	when           uint32
	position       point
	private        uint32
}

// Matches NOTIFYICONDATAW for the native architecture.
type iconData struct {
	size                uint32
	window              uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                windows.GUID
	balloonIcon         uintptr
}

type windowLog struct {
	mu     sync.Mutex
	text   []byte
	change func()
}

func (l *windowLog) Write(p []byte) (int, error) {
	n := len(p)
	l.mu.Lock()
	if n >= maxLogBytes {
		l.text = append(l.text[:0], p[n-maxLogBytes:]...)
	} else {
		if drop := len(l.text) + n - maxLogBytes; drop > 0 {
			l.text = l.text[:copy(l.text, l.text[drop:])]
		}
		l.text = append(l.text, p...)
	}
	l.mu.Unlock()
	if l.change != nil {
		l.change()
	}
	return n, nil
}

func (l *windowLog) snapshot() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.text)
}

type trayWindow struct {
	window, edit, font uintptr
	instance           uintptr
	class              *uint16
	restartMessage     uint32
	icon               iconData
	iconShown          bool
	logs               windowLog
}

func launchAgent(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w, err := newTrayWindow()
	if err != nil {
		messageBox.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Station Agent: "+err.Error()))),
			uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Station Agent"))), 0x10)
		return err
	}
	defer w.dispose()
	if !w.addIcon() {
		w.showLogs()
	}

	previousOutput := log.Writer()
	log.SetOutput(&w.logs)
	defer log.SetOutput(previousOutput)
	log.Print("Station Agent запущен")

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	window := w.window
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if err := run(ctx); err != nil && ctx.Err() == nil {
			log.Print("Агент остановлен: ", err)
			postMessage.Call(window, msgAgentError, 0, 0)
		}
	}()
	go func() {
		<-ctx.Done()
		postMessage.Call(window, msgExit, 0, 0)
	}()
	err = messageLoop()
	cancel()
	<-finished
	return err
}

func newTrayWindow() (*trayWindow, error) {
	instance, _, err := getModuleHandle.Call(0)
	if instance == 0 {
		return nil, fmt.Errorf("get application handle: %w", err)
	}
	w := &trayWindow{instance: instance, class: windows.StringToUTF16Ptr("StationAgentLogWindow")}
	icon, _, _ := loadIcon.Call(0, 32512)     // IDI_APPLICATION
	cursor, _, _ := loadCursor.Call(0, 32512) // IDC_ARROW
	class := windowClass{
		proc: windows.NewCallback(w.windowProc), instance: instance, name: w.class,
		icon: icon, cursor: cursor, background: 6, // COLOR_WINDOW + 1
	}
	if value, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); value == 0 {
		return nil, fmt.Errorf("register log window: %w", err)
	}
	w.window, _, err = createWindow.Call(0, uintptr(unsafe.Pointer(w.class)), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Station Agent — журнал"))),
		wsOverlappedWindow, cnDefault, cnDefault, 760, 420, 0, 0, instance, 0)
	if w.window == 0 {
		w.dispose()
		return nil, fmt.Errorf("create log window: %w", err)
	}
	const logStyle = wsChild | wsVisible | wsVScroll | esMultiline | esAutoVScroll | esReadOnly | esNoHideSel
	w.edit, _, err = createWindow.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("EDIT"))), 0, logStyle, 0, 0, 0, 0, w.window, 0, instance, 0)
	if w.edit == 0 {
		w.dispose()
		return nil, fmt.Errorf("create log field: %w", err)
	}
	w.font, _, _ = createFont.Call(16, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Consolas"))))
	if w.font != 0 {
		sendMessage.Call(w.edit, wmSetFont, w.font, 1)
	}
	w.layout()
	window := w.window
	w.logs.change = func() { postMessage.Call(window, msgLogChanged, 0, 0) }
	value, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
	w.restartMessage = uint32(value)
	w.icon = iconData{size: uint32(unsafe.Sizeof(iconData{})), window: window, id: 1,
		flags: nifMessage | nifIcon | nifTip | nifShowTip, callback: msgTray, icon: icon, version: 4}
	w.setTooltip("Station Agent — открыть журнал")
	return w, nil
}

func (w *trayWindow) setTooltip(text string) {
	clear(w.icon.tip[:])
	copy(w.icon.tip[:], windows.StringToUTF16(text))
}

func (w *trayWindow) addIcon() bool {
	value, _, _ := notifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&w.icon)))
	w.iconShown = value != 0
	if w.iconShown {
		notifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(&w.icon)))
	}
	return w.iconShown
}

func (w *trayWindow) removeIcon() {
	if w.iconShown {
		notifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&w.icon)))
		w.iconShown = false
	}
}

func (w *trayWindow) dispose() {
	w.removeIcon()
	if w.window != 0 {
		destroyWindow.Call(w.window)
	}
	if w.font != 0 {
		deleteObject.Call(w.font)
	}
	unregisterClass.Call(uintptr(unsafe.Pointer(w.class)), w.instance)
}

func messageLoop() error {
	var msg windowMessage
	for {
		value, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(value) {
		case -1:
			return fmt.Errorf("process Windows message: %w", err)
		case 0:
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (w *trayWindow) windowProc(window uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if w.restartMessage != 0 && message == w.restartMessage {
		if !w.addIcon() {
			w.showLogs()
		}
		return 0
	}
	switch message {
	case msgTray:
		switch uint16(lParam) {
		case wmLButtonUp, ninSelect, ninKeySelect:
			w.showLogs()
		case wmContextMenu, wmRButtonUp:
			w.showMenu()
		}
	case wmSize:
		w.layout()
	case msgLogChanged:
		if visible, _, _ := isWindowVisible.Call(window); visible != 0 {
			w.refreshLogs(false)
		}
	case msgAgentError:
		w.setTooltip("Station Agent — журнал ошибки")
		if w.iconShown {
			notifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&w.icon)))
		}
		w.showLogs()
	case wmClose:
		if w.iconShown {
			showWindow.Call(window, 0) // SW_HIDE
		} else {
			destroyWindow.Call(window)
		}
	case msgExit:
		destroyWindow.Call(window)
	case wmDestroy:
		w.removeIcon()
		w.window, w.edit = 0, 0
		postQuitMessage.Call(0)
	default:
		result, _, _ := defaultWindowProc.Call(window, uintptr(message), wParam, lParam)
		return result
	}
	return 0
}

func (w *trayWindow) layout() {
	if w.edit == 0 {
		return
	}
	var area rect
	getClientRect.Call(w.window, uintptr(unsafe.Pointer(&area)))
	moveWindow.Call(w.edit, 0, 0, uintptr(area.right-area.left), uintptr(area.bottom-area.top), 1)
}

func (w *trayWindow) showLogs() {
	showWindow.Call(w.window, 9) // SW_RESTORE
	setForeground.Call(w.window)
	w.refreshLogs(true)
	setFocus.Call(w.edit)
}

func (w *trayWindow) refreshLogs(rotateToEnd bool) {
	text := strings.ReplaceAll(w.logs.snapshot(), "\x00", "�")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	if !rotateToEnd {
		var start, end uint32
		sendMessage.Call(w.edit, emGetSel, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end)))
		if start != end {
			return
		}
	}
	encoded := windows.StringToUTF16(text)
	setWindowText.Call(w.edit, uintptr(unsafe.Pointer(&encoded[0])))
	end := uintptr(len(encoded) - 1)
	sendMessage.Call(w.edit, emSetSel, end, end)
	sendMessage.Call(w.edit, emScrollCaret, 0, 0)
}

func (w *trayWindow) showMenu() {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	appendMenu.Call(menu, 0, menuOpen, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Открыть журнал"))))
	appendMenu.Call(menu, 0, menuExit, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Выход"))))
	var cursor point
	getCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	setForeground.Call(w.window)
	command, _, _ := trackPopupMenu.Call(menu, 0x0102, uintptr(cursor.x), uintptr(cursor.y), w.window, 0)
	postMessage.Call(w.window, 0, 0, 0)
	switch command {
	case menuOpen:
		w.showLogs()
	case menuExit:
		postMessage.Call(w.window, msgExit, 0, 0)
	}
}
