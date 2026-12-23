package main

import (
	"fmt"
	"os"
	"sync/atomic"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

const trayMessage = w32.WM_APP + 17

// A small Windows-only tray keeps ownership of a real icon from the first
// NIM_ADD. Wails v3.0.0 may submit an empty HICON on its initial registration.
// All methods except available.Load run on the Wails UI thread.
type windowsTray struct {
	window         w32.HWND
	icon           w32.HICON
	menu           w32.HMENU
	taskbarCreated uint32
	available      atomic.Bool
	show           func()
	openData       func()
	quit           func()
}

var trayUser32 = windows.NewLazySystemDLL("user32.dll")
var traySetTimer = trayUser32.NewProc("SetTimer")
var trayKillTimer = trayUser32.NewProc("KillTimer")

func newWindowsTray(icon []byte, show, openData, quit func()) (*windowsTray, error) {
	t := &windowsTray{show: show, openData: openData, quit: quit}
	var err error
	t.icon, err = w32.CreateSmallHIconFromImage(icon)
	if err != nil {
		return t, err
	}
	className := w32.MustStringToUTF16Ptr(fmt.Sprintf("gWvljBt.Tray.%d", os.Getpid()))
	class := w32.WNDCLASSEX{WndProc: windows.NewCallback(t.windowProc), Instance: w32.GetModuleHandle(""), ClassName: className}
	class.Size = uint32(unsafe.Sizeof(class))
	if w32.RegisterClassEx(&class) == 0 {
		_ = w32.DestroyIcon(t.icon)
		return t, fmt.Errorf("注册托盘窗口失败")
	}
	t.taskbarCreated = w32.RegisterWindowMessage(w32.MustStringToUTF16Ptr("TaskbarCreated"))
	// A hidden top-level window receives Explorer's TaskbarCreated broadcast;
	// message-only windows do not, so they cannot reliably recover a lost icon.
	t.window = w32.CreateWindowEx(w32.WS_EX_TOOLWINDOW, className, nil, 0, 0, 0, 0, 0, 0, 0, class.Instance, nil)
	if t.window == 0 {
		_ = w32.DestroyIcon(t.icon)
		return t, fmt.Errorf("创建托盘窗口失败")
	}
	t.menu = w32.HMENU(w32.CreatePopupMenu())
	if t.menu == 0 {
		t.destroy()
		return t, fmt.Errorf("创建托盘菜单失败")
	}
	w32.AppendMenu(t.menu, w32.MF_STRING, 1, w32.MustStringToUTF16Ptr("显示主窗口"))
	w32.AppendMenu(t.menu, w32.MF_STRING, 2, w32.MustStringToUTF16Ptr("打开数据与备份目录"))
	w32.AppendMenu(t.menu, w32.MF_SEPARATOR, 0, nil)
	w32.AppendMenu(t.menu, w32.MF_STRING, 3, w32.MustStringToUTF16Ptr("退出管理器"))
	// Retry while Explorer is absent and after it recreates the taskbar.
	_, _, _ = traySetTimer.Call(uintptr(t.window), 1, 3000, 0)
	if !t.add() {
		return t, fmt.Errorf("Windows 通知区域尚不可用，将自动重试")
	}
	return t, nil
}

func (t *windowsTray) notifyData() w32.NOTIFYICONDATA {
	nid := w32.NOTIFYICONDATA{HWnd: t.window, UID: 1, HIcon: t.icon, UCallbackMessage: trayMessage, UFlags: w32.NIF_ICON | w32.NIF_MESSAGE | w32.NIF_TIP}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	tip, _ := windows.UTF16FromString("gWvljBt · 关闭窗口后继续计时与备份")
	copy(nid.SzTip[:], tip)
	return nid
}

func (t *windowsTray) add() bool {
	nid := t.notifyData()
	ok := w32.ShellNotifyIcon(w32.NIM_ADD, &nid)
	if ok {
		nid.UVersion = w32.NOTIFYICON_VERSION_4
		_ = w32.ShellNotifyIcon(w32.NIM_SETVERSION, &nid)
	}
	t.available.Store(ok)
	return ok
}

func (t *windowsTray) notify(title, message string) {
	if t == nil || !t.available.Load() || t.window == 0 {
		return
	}
	nid := t.notifyData()
	nid.UFlags = w32.NIF_INFO
	nid.DwInfoFlags = w32.NIIF_INFO
	info, _ := windows.UTF16FromString(message)
	infoTitle, _ := windows.UTF16FromString(title)
	copy(nid.SzInfo[:], info)
	copy(nid.SzInfoTitle[:], infoTitle)
	_ = w32.ShellNotifyIcon(w32.NIM_MODIFY, &nid)
}

func (t *windowsTray) windowProc(hwnd w32.HWND, msg uint32, wparam, lparam uintptr) uintptr {
	if msg == t.taskbarCreated && t.taskbarCreated != 0 {
		t.available.Store(false)
		t.add()
		return 0
	}
	switch msg {
	case w32.WM_TIMER:
		if !t.available.Load() {
			t.add()
		}
		return 0
	case trayMessage:
		switch uint32(lparam & 0xffff) {
		case w32.WM_LBUTTONUP, w32.WM_LBUTTONDBLCLK, 0x400, 0x401:
			go t.show()
		case w32.WM_RBUTTONUP, w32.WM_CONTEXTMENU:
			x, y, ok := w32.GetCursorPos()
			if ok {
				w32.SetForegroundWindow(hwnd)
				w32.TrackPopupMenuEx(t.menu, w32.TPM_RIGHTBUTTON, int32(x), int32(y), hwnd, nil)
				w32.PostMessage(hwnd, w32.WM_NULL, 0, 0)
			}
		}
		return 0
	case w32.WM_COMMAND:
		switch wparam & 0xffff {
		case 1:
			go t.show()
		case 2:
			go t.openData()
		case 3:
			go t.quit()
		}
		return 0
	}
	return w32.DefWindowProc(hwnd, msg, wparam, lparam)
}

func (t *windowsTray) destroy() {
	if t.window != 0 {
		_, _, _ = trayKillTimer.Call(uintptr(t.window), 1)
		nid := t.notifyData()
		_ = w32.ShellNotifyIcon(w32.NIM_DELETE, &nid)
		w32.DestroyWindow(t.window)
		t.window = 0
	}
	if t.menu != 0 {
		w32.DestroyMenu(t.menu)
		t.menu = 0
	}
	if t.icon != 0 {
		_ = w32.DestroyIcon(t.icon)
		t.icon = 0
	}
	t.available.Store(false)
}
