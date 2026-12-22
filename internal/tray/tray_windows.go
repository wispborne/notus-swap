// Package tray shows notus-swap's icon in the Windows notification area,
// with a menu.
package tray

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	registerClassEx       = user32.NewProc("RegisterClassExW")
	createWindowEx        = user32.NewProc("CreateWindowExW")
	destroyWindow         = user32.NewProc("DestroyWindow")
	defWindowProc         = user32.NewProc("DefWindowProcW")
	getMessage            = user32.NewProc("GetMessageW")
	translateMessage      = user32.NewProc("TranslateMessage")
	dispatchMessage       = user32.NewProc("DispatchMessageW")
	postMessage           = user32.NewProc("PostMessageW")
	sendMessage           = user32.NewProc("SendMessageW")
	postQuitMessage       = user32.NewProc("PostQuitMessage")
	registerWindowMessage = user32.NewProc("RegisterWindowMessageW")
	setTimer              = user32.NewProc("SetTimer")
	killTimer             = user32.NewProc("KillTimer")
	loadImage             = user32.NewProc("LoadImageW")
	loadIcon              = user32.NewProc("LoadIconW")
	getSystemMetrics      = user32.NewProc("GetSystemMetrics")
	createPopupMenu       = user32.NewProc("CreatePopupMenu")
	destroyMenu           = user32.NewProc("DestroyMenu")
	appendMenu            = user32.NewProc("AppendMenuW")
	setMenuDefaultItem    = user32.NewProc("SetMenuDefaultItem")
	trackPopupMenuEx      = user32.NewProc("TrackPopupMenuEx")
	setForegroundWindow   = user32.NewProc("SetForegroundWindow")
	shellNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")
)

const (
	wmNull            = 0x0000
	wmDestroy         = 0x0002
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmContextMenu     = 0x007B
	wmTimer           = 0x0113
	wmLButtonDblClk   = 0x0203
	wmUser            = 0x0400
	wmIcon            = wmUser + 1 // sent by the icon
	wmTip             = wmUser + 2 // sent by SetTip
	ninKeySelect      = wmUser + 1 // Enter or Space on the icon

	nimAdd, nimModify, nimDelete, nimSetVersion = 0, 1, 2, 4
	nifMessage, nifIcon, nifTip, nifShowTip     = 0x01, 0x02, 0x04, 0x80

	mfChecked, mfSeparator = 0x0008, 0x0800

	// iconID is the icon's resource ID in the program file. It must match
	// iconID in cmd/notus-swap/winres/gen.go.
	iconID = 1

	retryTimer = 1
)

type wndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

type message struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type notifyIconData struct {
	size             uint32
	hwnd             uintptr
	id, flags        uint32
	callbackMessage  uint32
	icon             uintptr
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	version          uint32
	infoTitle        [64]uint16
	infoFlags        uint32
	guid             windows.GUID
	balloonIcon      uintptr
}

// Item is one line of the menu. An Item without Text is a separator.
type Item struct {
	Text    string
	Checked bool
	Do      func()
}

// Icon is the icon in the notification area.
type Icon struct {
	// Menu returns the menu's items each time it opens. The first one is
	// bold, and double-clicking the icon does it too.
	Menu func() []Item
	// EndSession runs when Windows shuts down or the user signs out. Windows
	// waits about 5 seconds for it.
	EndSession func()

	hwnd           uintptr
	icon           uintptr
	taskbarCreated uint32

	mu  sync.Mutex
	tip string
}

// Show adds the icon, with tip as its tooltip. The taskbar may not be up yet
// right after sign-in; then the icon is added once it is.
func (i *Icon) Show(tip string) error {
	i.tip = tip
	ready := make(chan error, 1)
	go i.run(ready)
	return <-ready
}

// SetTip changes the tooltip.
func (i *Icon) SetTip(tip string) {
	i.mu.Lock()
	i.tip = tip
	i.mu.Unlock()
	postMessage.Call(i.hwnd, wmTip, 0, 0)
}

// Close removes the icon, and returns once it is gone.
func (i *Icon) Close() { sendMessage.Call(i.hwnd, wmClose, 0, 0) }

// run owns the icon's hidden window. Windows sends a window's messages to
// the thread that made it, so this goroutine stays on one thread.
func (i *Icon) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		ready <- err
		return
	}
	i.icon = appIcon(uintptr(instance))
	i.taskbarCreated = windowMessage("TaskbarCreated")

	class := windows.StringToUTF16Ptr("notus-swap tray")
	wc := wndClassEx{wndProc: windows.NewCallback(i.wndProc), instance: uintptr(instance), icon: i.icon, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := registerClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- fmt.Errorf("RegisterClassEx: %w", err)
		return
	}
	// An ordinary window that is never shown. A message-only window isn't
	// told that the taskbar restarted or that Windows is shutting down.
	hwnd, _, err := createWindowEx.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("notus-swap"))),
		0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		ready <- fmt.Errorf("CreateWindowEx: %w", err)
		return
	}
	i.hwnd = hwnd
	i.add()
	ready <- nil

	var m message
	for {
		r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (i *Icon) wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmIcon:
		switch uint32(lParam & 0xFFFF) {
		case wmLButtonDblClk, ninKeySelect:
			if items := i.Menu(); len(items) > 0 {
				go items[0].Do()
			}
		case wmContextMenu:
			// The place to open the menu, as two signed 16-bit numbers.
			i.openMenu(int32(int16(wParam)), int32(int16(wParam>>16)))
		}
		return 0
	case wmTip:
		i.notify(nimModify)
		return 0
	case wmTimer:
		i.add()
		return 0
	case wmQueryEndSession:
		return 1
	case wmEndSession:
		if wParam != 0 && i.EndSession != nil {
			i.EndSession()
		}
		return 0
	case wmClose:
		destroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		i.notify(nimDelete)
		postQuitMessage.Call(0)
		return 0
	case i.taskbarCreated: // Explorer started, or restarted and lost the icon
		i.add()
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

// add puts the icon in the notification area, and tries again every few
// seconds while that fails.
func (i *Icon) add() {
	if i.notify(nimAdd) == nil || i.notify(nimModify) == nil {
		i.notify(nimSetVersion)
		killTimer.Call(i.hwnd, retryTimer)
		return
	}
	setTimer.Call(i.hwnd, retryTimer, 3000, 0)
}

func (i *Icon) notify(action uintptr) error {
	d := notifyIconData{hwnd: i.hwnd, id: 1, flags: nifMessage | nifIcon | nifTip | nifShowTip, callbackMessage: wmIcon, icon: i.icon, version: 4}
	d.size = uint32(unsafe.Sizeof(d))
	i.mu.Lock()
	tip, _ := windows.UTF16FromString(i.tip)
	i.mu.Unlock()
	copy(d.tip[:len(d.tip)-1], tip)
	if r, _, _ := shellNotifyIcon.Call(action, uintptr(unsafe.Pointer(&d))); r == 0 {
		return errors.New("Shell_NotifyIcon failed")
	}
	return nil
}

func (i *Icon) openMenu(x, y int32) {
	items := i.Menu()
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	for n, it := range items {
		if it.Text == "" {
			appendMenu.Call(menu, mfSeparator, 0, 0)
			continue
		}
		var flags uintptr
		if it.Checked {
			flags = mfChecked
		}
		appendMenu.Call(menu, flags, uintptr(n+1), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(it.Text))))
	}
	setMenuDefaultItem.Call(menu, 0, 1) // the first item, by position
	// Without these two calls, clicking elsewhere doesn't close the menu.
	setForegroundWindow.Call(i.hwnd)
	const rightButton, noNotify, returnCmd = 0x0002, 0x0080, 0x0100
	chosen, _, _ := trackPopupMenuEx.Call(menu, rightButton|noNotify|returnCmd, uintptr(x), uintptr(y), i.hwnd, 0)
	postMessage.Call(i.hwnd, wmNull, 0, 0)
	if n := int(chosen) - 1; n >= 0 && n < len(items) && items[n].Do != nil {
		go items[n].Do()
	}
}

func windowMessage(name string) uint32 {
	r, _, _ := registerWindowMessage.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))))
	return uint32(r)
}

// appIcon loads the program file's icon at the notification area's size, or
// Windows' plain program icon when the file has none.
func appIcon(instance uintptr) uintptr {
	const smCxSmIcon, smCySmIcon, imageIcon, idiApplication = 49, 50, 1, 32512
	w, _, _ := getSystemMetrics.Call(smCxSmIcon)
	h, _, _ := getSystemMetrics.Call(smCySmIcon)
	icon, _, _ := loadImage.Call(instance, iconID, imageIcon, w, h, 0)
	if icon == 0 {
		icon, _, _ = loadIcon.Call(0, idiApplication)
	}
	return icon
}
