// Standalone target for opt-in native automation checks. No global input or hooks.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

const (
	title  = "Owned Cua acceptance fixture"
	width  = 900
	height = 600

	// Keep the real list short enough for an unfiltered accessibility tree.
	rowBase       = 90
	lbAddString   = 0x0180
	lbGetTopIndex = 0x018e
	lbSetTopIndex = 0x0197
)

var (
	directory string
	dirty     bool
	list      w32.HWND
	font      w32.HFONT
	button    = w32.RECT{Left: 230, Top: 225, Right: 670, Bottom: 375}
	state     struct {
		PID          int    `json:"pid"`
		WindowID     uint64 `json:"window_id"`
		Title        string `json:"title"`
		Clicks       int    `json:"clicks"`
		Scrolls      int    `json:"scrolls"`
		FirstRow     int    `json:"firstRow"`
		Activated    bool   `json:"activated"`
		ClientWidth  int32  `json:"clientWidth"`
		ClientHeight int32  `json:"clientHeight"`
	}
)

func leftEdge() int { return int(int32(w32.GetSystemMetrics(w32.SM_XVIRTUALSCREEN))) }

func main() {
	runtime.LockOSThread()
	if len(os.Args) != 2 {
		log.Fatal("usage: e71-witness.exe <state directory>")
	}
	directory = os.Args[1]
	if err := os.MkdirAll(directory, 0700); err != nil {
		log.Fatal(err)
	}
	windows.NewLazySystemDLL("user32.dll").NewProc("SetThreadDpiAwarenessContext").Call(^uintptr(3))
	// Some UIA providers focus a ListBox before scrolling. Refuse activation
	// on this fixture's UI thread, including programmatic activation.
	user := windows.NewLazySystemDLL("user32.dll")
	next := user.NewProc("CallNextHookEx")
	guard := windows.NewCallback(func(code int32, wp, lp uintptr) uintptr {
		if code == 5 || code == 9 { // HCBT_ACTIVATE, HCBT_SETFOCUS
			return 1
		}
		r, _, _ := next.Call(0, uintptr(code), wp, lp)
		return r
	})
	handle, _, err := user.NewProc("SetWindowsHookExW").Call(5, guard, 0, uintptr(windows.GetCurrentThreadId()))
	if handle == 0 {
		log.Fatal(err)
	}
	defer user.NewProc("UnhookWindowsHookEx").Call(handle)
	var c w32.WNDCLASSEX
	c.Size = uint32(unsafe.Sizeof(c))
	c.Instance = w32.GetModuleHandle("")
	c.ClassName = windows.StringToUTF16Ptr("OwnedCuaWitness")
	c.WndProc = windows.NewCallback(wndProc)
	if w32.RegisterClassEx(&c) == 0 {
		log.Fatal("register window class")
	}
	state.PID = os.Getpid()
	var lf w32.LOGFONT
	lf.Height = -32
	lf.Weight = 600
	copy(lf.FaceName[:], windows.StringToUTF16("Segoe UI"))
	font = w32.CreateFontIndirect(&lf)
	defer w32.DeleteObject(w32.HGDIOBJ(font))
	left := leftEdge() - width - 200
	h := w32.CreateWindowEx(w32.WS_EX_NOACTIVATE, c.ClassName, windows.StringToUTF16Ptr(title), w32.WS_POPUP|w32.WS_CLIPCHILDREN, left, 0, width, height, 0, 0, c.Instance, nil)
	if h == 0 || !w32.SetWindowPos(h, 0, left, 0, width, height, w32.SWP_NOACTIVATE|w32.SWP_NOZORDER|w32.SWP_SHOWWINDOW) || !w32.IsWindowVisible(h) || int(w32.GetWindowRect(h).Right) > leftEdge() {
		log.Fatal("cannot place fixture outside the desktop")
	}
	// Read back the published title before advertising a ready window.
	w32.SetWindowText(h, title)
	state.Title = w32.GetWindowText(h)
	if state.Title != title {
		log.Fatalf("unexpected witness title %q", state.Title)
	}
	client := w32.GetClientRect(h)
	state.ClientWidth = client.Right
	state.ClientHeight = client.Bottom
	state.WindowID = uint64(h)
	list = w32.CreateWindowEx(0, windows.StringToUTF16Ptr("ListBox"), windows.StringToUTF16Ptr("Scroll rows"),
		w32.WS_CHILD|w32.WS_VISIBLE|w32.WS_VSCROLL|w32.WS_BORDER, 230, 400, 440, 190, h, 101, c.Instance, nil)
	if list == 0 {
		log.Fatal("create list box")
	}
	w32.SendMessage(list, w32.WM_SETFONT, uintptr(font), 0)
	for row := rowBase; row < rowBase+25; row++ {
		text := windows.StringToUTF16Ptr(fmt.Sprintf("Scroll row   %03d", row))
		w32.SendMessage(list, lbAddString, 0, uintptr(unsafe.Pointer(text)))
		runtime.KeepAlive(text)
	}
	w32.SendMessage(list, lbSetTopIndex, 100-rowBase, 0)
	state.FirstRow = firstRow()
	if state.FirstRow != 100 {
		log.Fatal("set initial scroll position")
	}
	if w32.SetTimer(h, 1, 100, 0) == 0 {
		log.Fatal("create timer")
	}
	publish(h)
	var msg w32.MSG
	for w32.GetMessage(&msg, 0, 0, 0) > 0 {
		w32.TranslateMessage(&msg)
		w32.DispatchMessage(&msg)
	}
}

func firstRow() int {
	return rowBase + int(w32.SendMessage(list, lbGetTopIndex, 0, 0))
}

// UI Automation scrolls the child directly. Count only changes in displayed
// content, whether triggered through its scroll pattern or the parent wheel.
func syncScroll(h w32.HWND) {
	if row := firstRow(); row != state.FirstRow {
		state.FirstRow = row
		state.Scrolls++
		publish(h)
	}
}

func publish(h w32.HWND) {
	w32.InvalidateRect(h, nil, false)
	w32.UpdateWindow(h)
	w32.UpdateWindow(list)
	data, _ := json.Marshal(state)
	tmp := filepath.Join(directory, "state.tmp")
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		log.Fatal(err)
	}
	// A reader may briefly deny replacement. Retry on the next timer tick.
	dirty = os.Rename(tmp, filepath.Join(directory, "state.json")) != nil
}

func wndProc(raw uintptr, msg uint32, wp, lp uintptr) uintptr {
	h := w32.HWND(raw)
	switch msg {
	case w32.WM_ACTIVATE:
		if uint16(wp) != 0 {
			state.Activated = true
			dirty = true
		}
		return w32.DefWindowProc(h, msg, wp, lp)
	case w32.WM_MOUSEACTIVATE:
		return 3 // MA_NOACTIVATE: deliver the click without taking focus.
	case w32.WM_LBUTTONUP:
		x, y := int32(int16(lp)), int32(int16(lp>>16))
		if x >= button.Left && x < button.Right && y >= button.Top && y < button.Bottom {
			state.Clicks++
			publish(h)
		}
	case w32.WM_MOUSEWHEEL, w32.WM_MOUSEHWHEEL:
		delta := 1
		if int16(wp>>16) > 0 {
			delta = -1
		}
		w32.SendMessage(list, lbSetTopIndex, uintptr(max(0, firstRow()-rowBase+delta)), 0)
		syncScroll(h)
	case w32.WM_PAINT:
		var ps w32.PAINTSTRUCT
		draw(w32.BeginPaint(h, &ps))
		w32.EndPaint(h, &ps)
	case w32.WM_PRINTCLIENT:
		draw(w32.HDC(wp))
	case w32.WM_TIMER:
		if _, err := os.Stat(filepath.Join(directory, "close")); err == nil || int(w32.GetWindowRect(h).Right) > leftEdge() {
			w32.DestroyWindow(h)
		} else if dirty {
			publish(h)
		} else {
			syncScroll(h)
		}
	case w32.WM_DESTROY:
		w32.PostQuitMessage(0)
	default:
		return w32.DefWindowProc(h, msg, wp, lp)
	}
	return 0
}

func draw(dc w32.HDC) {
	canvas := w32.RECT{Right: width, Bottom: height}
	w32.FillRect(dc, &canvas, w32.GetSysColorBrush(w32.COLOR_WINDOW))
	prev := w32.SelectObject(dc, w32.HGDIOBJ(font))
	defer w32.SelectObject(dc, prev)
	w32.SetBkMode(dc, w32.TRANSPARENT)
	label := func(s string, y int32, color int) {
		r := w32.RECT{Top: y - 27, Bottom: y + 27, Right: width}
		w32.SetTextColor(dc, w32.GetSysColor(color))
		w32.DrawText(dc, windows.StringToUTF16(s), -1, &r, w32.DT_SINGLELINE|w32.DT_CENTER|w32.DT_VCENTER)
	}
	label(title, 65, w32.COLOR_WINDOWTEXT)
	label(fmt.Sprintf("Clicks: %d       Scrolls: %d", state.Clicks, state.Scrolls), 140, w32.COLOR_WINDOWTEXT)
	w32.FillRect(dc, &button, w32.GetSysColorBrush(w32.COLOR_HIGHLIGHT))
	label(fmt.Sprintf("Click here   ·   %d", state.Clicks), 300, w32.COLOR_HIGHLIGHTTEXT)
}
