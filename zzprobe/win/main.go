package main

import (
	"fmt"
	"os"
	"time"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

var (
	u           = windows.NewLazySystemDLL("user32.dll")
	findWindow  = u.NewProc("FindWindowW")
	post        = u.NewProc("PostMessageW")
	send        = u.NewProc("SendMessageW")
	itemRect    = u.NewProc("GetMenuItemRect")
	setCursor   = u.NewProc("SetCursorPos")
	mouseEvent  = u.NewProc("mouse_event")
	keyEvent    = u.NewProc("keybd_event")
	getSubMenu  = u.NewProc("GetSubMenu")
	windowRect  = u.NewProc("GetWindowRect")
	isVisible   = u.NewProc("IsWindowVisible")
	findWindowX = u.NewProc("FindWindowExW")
)

type rect struct{ L, T, R, B int32 }

func class(s string) uintptr { p, _ := windows.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }

func popups() (out []uintptr) {
	var h uintptr
	for {
		h, _, _ = findWindowX.Call(0, h, class("#32768"), 0)
		if h == 0 {
			return
		}
		if v, _, _ := isVisible.Call(h); v != 0 {
			out = append(out, h)
		}
	}
}

func watch(name string, m *systray.MenuItem) {
	go func() {
		for range m.ClickedCh {
			fmt.Println("   CLICKED", name)
		}
	}()
}

func open() uintptr {
	w, _, _ := findWindow.Call(class("SystrayClass"), 0)
	setCursor.Call(200, 400)
	post.Call(w, 0x0401, 0, 0x0205)
	time.Sleep(time.Second)
	p := popups()
	if len(p) == 0 {
		fmt.Println("   no menu window")
		return 0
	}
	return p[0]
}

func point(hwnd uintptr, index int) {
	menu, _, _ := send.Call(hwnd, 0x01E1, 0, 0)
	var r rect
	ok, _, err := itemRect.Call(0, menu, uintptr(index), uintptr(unsafe.Pointer(&r)))
	fmt.Println("   item", index, r, ok, err)
	setCursor.Call(uintptr(r.L+20), uintptr((r.T+r.B)/2))
	mouseEvent.Call(1, 1, 0, 0, 0)
}

func click() {
	mouseEvent.Call(2, 0, 0, 0, 0)
	time.Sleep(60 * time.Millisecond)
	mouseEvent.Call(4, 0, 0, 0, 0)
	time.Sleep(time.Second)
	fmt.Println("   menus still open:", len(popups()))
}

func escape() {
	for range 3 {
		keyEvent.Call(0x1B, 0, 0, 0)
		keyEvent.Call(0x1B, 0, 2, 0)
		time.Sleep(200 * time.Millisecond)
	}
}

func main() {
	icon, _ := os.ReadFile(os.Args[1])
	systray.Run(func() {
		systray.SetIcon(icon)
		p := systray.AddMenuItem("ZZParent", "")
		c := p.AddSubMenuItem("ZZFirst", "")
		o := systray.AddMenuItem("ZZPlain", "")
		watch("parent", p)
		watch("first", c)
		watch("plain", o)
		go func() {
			time.Sleep(time.Second)
			fmt.Println("== plain")
			if h := open(); h != 0 {
				point(h, 1)
				click()
				escape()
			}
			fmt.Println("== parent, quickly")
			if h := open(); h != 0 {
				point(h, 0)
				click()
				escape()
			}
			fmt.Println("== parent once its submenu is open, then the submenu's first entry")
			if h := open(); h != 0 {
				point(h, 0)
				time.Sleep(time.Second)
				fmt.Println("   menus open before the click:", len(popups()))
				click()
				for _, w := range popups() {
					if w != h {
						point(w, 0)
						click()
						break
					}
				}
				escape()
			}
			os.Exit(0)
		}()
	}, nil)
}
