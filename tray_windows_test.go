package main

import (
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestTrayIconSizes(t *testing.T) {
	for want, in := range map[int]int{16: 16, 20: 18, 24: 24, 32: 32, 48: 48} {
		b, err := icoImage(iconFile, in)
		if err != nil {
			t.Fatal(err)
		}
		if got := int(b[19]); got != want { // the width in a PNG
			t.Errorf("size %d uses the %d pixel image, want %d", in, got, want)
		}
	}
	if b, _ := icoImage(iconFile, 64); b == nil || b[19] != 48 {
		t.Error("a size above the biggest doesn't use the biggest")
	}
	if _, err := icoImage(iconFile[:40], 16); err == nil {
		t.Error("accepted a broken file")
	}
	icon, err := loadIcon(iconFile, 16)
	if err != nil {
		t.Fatal(err)
	}
	user32.NewProc("DestroyIcon").Call(icon)
}

// This shows a real icon, menu and question for a moment.
func TestTray(t *testing.T) {
	for range 2 { // Delete data starts romance again in the same process
		opened, quit := make(chan bool, 9), make(chan bool, 9)
		icon, err := startTray(func() { opened <- true }, func() { quit <- true }, func() []string { return []string{"Export to Brick"} })
		if err != nil {
			t.Fatal(err)
		}
		event := func(e uintptr) { user32.NewProc("PostMessageW").Call(icon.window, trayIcon, 0, e) }
		event(wmLeftUp)
		event(wmLeftDoubleClk)
		event(wmLeftUp)
		<-opened
		time.Sleep(100 * time.Millisecond)
		if len(opened) > 0 {
			t.Error("a double-click opened two windows")
		}

		// Choose Quit, the last item, then leave the question unanswered.
		event(wmRightUp)
		time.Sleep(300 * time.Millisecond)
		const keyDown, up, enter = 0x100, 0x26, 0x0D
		user32.NewProc("PostMessageW").Call(icon.window, keyDown, up, 0)
		user32.NewProc("PostMessageW").Call(icon.window, keyDown, enter, 0)
		asked := question(3 * time.Second)
		start := time.Now()
		icon.showStopping()
		if asked {
			for question(0) && time.Since(start) < time.Second {
				time.Sleep(10 * time.Millisecond)
			}
			if question(0) {
				t.Error("the question stays open while romance stops")
			}
		}
		event(wmLeftUp)
		icon.remove()
		select {
		case <-icon.done:
		default:
			t.Error("the tray didn't stop")
		}
		if len(quit) > 0 || len(opened) > 0 {
			t.Error("an unanswered question or a click while stopping did something")
		}
		if !asked {
			t.Skip("this Windows session can't show menus")
		}
	}
}

// question waits for the question about quitting to show.
func question(wait time.Duration) bool {
	title, _ := syscall.UTF16PtrFromString("Quit romance?")
	for end := time.Now().Add(wait); ; time.Sleep(20 * time.Millisecond) {
		if w, _, _ := user32.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(title))); w != 0 {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
	}
}
