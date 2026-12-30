package main

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"log"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed packaging/romance.ico
var iconFile []byte

const trayClass = "romance tray"

// Messages from other threads, and from the icon, to the tray's window.
const (
	trayIcon = 0x8000 + iota // WM_APP
	trayStopping
	trayRemove
)

// Window messages.
const (
	wmNull          = 0x0
	wmDestroy       = 0x2
	wmCommand       = 0x111
	wmLeftUp        = 0x202
	wmLeftDoubleClk = 0x203
	wmRightUp       = 0x205
)

const (
	menuOpen = 1 + iota
	menuQuit
)

const (
	iconAdd = iota
	iconModify
	iconDelete
)

// notifyIcon is Windows' NOTIFYICONDATAW.
type notifyIcon struct {
	size        uint32
	window      uintptr
	id          uint32
	flags       uint32
	message     uint32
	icon        uintptr
	tip         [128]uint16
	state, mask uint32
	info        [256]uint16
	version     uint32
	infoTitle   [64]uint16
	infoFlags   uint32
	item        guid
	balloonIcon uintptr
}

// tray is romance's icon beside the clock. One thread owns its window, icon and
// menu, and is the only one to use the fields below window.
type tray struct {
	open, quit func()
	active     func() []string // what quitting would stop
	done       chan struct{}
	window     uintptr // never shown

	icon      uintptr
	doubled   bool // the next release of the button ends a double-click
	busy      bool // the menu or the question is open
	stopping  bool
	restarted uint32 // the message Windows sends when it has made a new taskbar
}

// trays finds the tray of a window.
var trays sync.Map

// trayClassOnce registers the window class once: romance can start again in the
// same process, and Go never frees a callback.
var trayClassOnce = sync.OnceValue(func() error {
	name, _ := syscall.UTF16PtrFromString(trayClass)
	class := struct {
		size, style             uint32
		proc                    uintptr
		classExtra, windowExtra int32
		instance, icon, cursor  uintptr
		background              uintptr
		menu, name              *uint16
		smallIcon               uintptr
	}{name: name}
	class.size = uint32(unsafe.Sizeof(class))
	class.proc = syscall.NewCallback(func(w uintptr, msg uint32, wp, lp uintptr) uintptr {
		if t, ok := trays.Load(w); ok && t.(*tray).handle(msg, uint32(lp)) {
			return 0
		}
		r, _, _ := user32.NewProc("DefWindowProcW").Call(w, uintptr(msg), wp, lp)
		return r
	})
	if r, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return err
	}
	return nil
})

// startTray shows the icon. Clicking it calls open. Its menu can also call quit,
// after asking if active names anything. Remove it with remove.
func startTray(open, quit func(), active func() []string) (*tray, error) {
	t := &tray{open: open, quit: quit, active: active, done: make(chan struct{})}
	ready := make(chan error)
	go t.run(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return t, nil
}

func (t *tray) run(ready chan<- error) {
	defer close(t.done)
	runtime.LockOSThread() // for good: the thread ends with this function
	// A sharp icon and menu on high-resolution screens. Windows before 2017 lacks this.
	if p := user32.NewProc("SetThreadDpiAwarenessContext"); p.Find() == nil {
		const perMonitorV2 = ^uintptr(3) // -4
		p.Call(perMonitorV2)
	}
	if err := trayClassOnce(); err != nil {
		ready <- err
		return
	}
	restarted, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(restarted)))
	t.restarted = uint32(r)
	// Not a message-only window: those don't hear about a new taskbar.
	class, _ := syscall.UTF16PtrFromString(trayClass)
	w, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if w == 0 {
		ready <- err
		return
	}
	t.window = w
	trays.Store(w, t)
	defer trays.Delete(w)
	if !t.add() {
		log.Print("can't show the tray icon yet: it appears once Windows has a taskbar")
	}
	ready <- nil

	var msg struct {
		window  uintptr
		message uint32
		w, l    uintptr
		time    uint32
		x, y    int32
		private uint32
	}
	for {
		r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
	if t.icon != 0 {
		user32.NewProc("DestroyIcon").Call(t.icon)
	}
}

// showStopping says that romance is stopping. The icon then ignores clicks.
func (t *tray) showStopping() {
	if t != nil {
		t.post(trayStopping)
	}
}

// remove takes the icon away. A menu or question that won't close can't hold up
// romance for long.
func (t *tray) remove() {
	if t == nil {
		return
	}
	t.post(trayRemove)
	select {
	case <-t.done:
	case <-time.After(2 * time.Second):
	}
}

func (t *tray) post(msg uintptr) {
	user32.NewProc("PostMessageW").Call(t.window, msg, 0, 0)
}

// handle reports whether it dealt with a message. Windows also calls it while the
// menu or the question is open.
func (t *tray) handle(msg, event uint32) bool {
	switch msg {
	case trayIcon:
		if !t.stopping {
			t.click(event)
		}
	case trayStopping:
		t.stopping = true
		t.notify(iconModify)
		t.dismiss()
	case trayRemove:
		t.notify(iconDelete)
		t.dismiss()
		user32.NewProc("DestroyWindow").Call(t.window)
	case wmDestroy:
		user32.NewProc("PostQuitMessage").Call(0)
	case t.restarted:
		t.add()
	default:
		return false
	}
	return true
}

func (t *tray) click(event uint32) {
	switch event {
	case wmLeftDoubleClk:
		t.doubled = true
	case wmLeftUp:
		if !t.doubled { // the first click of the two has opened a window
			go t.open()
		}
		t.doubled = false
	case wmRightUp:
		if !t.busy {
			t.busy = true
			t.showMenu()
			t.busy = false
		}
	}
}

func (t *tray) showMenu() {
	menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
	defer user32.NewProc("DestroyMenu").Call(menu)
	for i, label := range []string{"Open romance", "Quit"} {
		text, _ := syscall.UTF16PtrFromString(label)
		user32.NewProc("AppendMenuW").Call(menu, 0, uintptr(menuOpen+i), uintptr(unsafe.Pointer(text)))
	}
	user32.NewProc("SetMenuDefaultItem").Call(menu, menuOpen, 0)
	var at struct{ x, y int32 }
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&at)))
	// Without this, clicking elsewhere doesn't close the menu.
	user32.NewProc("SetForegroundWindow").Call(t.window)
	const rightButton, noNotify, returnChoice = 0x2, 0x80, 0x100
	choice, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, rightButton|noNotify|returnChoice, uintptr(at.x), uintptr(at.y), 0, t.window, 0)
	t.post(wmNull) // or the next menu may close at once
	switch {
	case t.stopping:
	case choice == menuOpen:
		go t.open()
	case choice == menuQuit && t.confirm():
		t.quit()
	}
}

const answerYes, answerNo = 6, 7

// confirm asks before quitting stops something.
func (t *tray) confirm() bool {
	active := t.active()
	if len(active) == 0 {
		return true
	}
	text, err := syscall.UTF16PtrFromString("Quitting stops what romance is doing:\n\n" + strings.Join(active, "\n") +
		"\n\nFiles already copied to a card are kept. Export again later to copy the rest.\n\nQuit anyway?")
	if err != nil {
		return false
	}
	title, _ := syscall.UTF16PtrFromString("Quit romance?")
	const yesNo, iconWarning, defaultNo, foreground, topmost = 0x4, 0x30, 0x100, 0x10000, 0x40000
	r, _, _ := user32.NewProc("MessageBoxW").Call(t.window, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)),
		yesNo|iconWarning|defaultNo|foreground|topmost)
	return r == answerYes && !t.stopping
}

// dismiss closes the menu or the question.
func (t *tray) dismiss() {
	user32.NewProc("EndMenu").Call()
	if w, _, _ := user32.NewProc("GetLastActivePopup").Call(t.window); w != 0 && w != t.window {
		user32.NewProc("PostMessageW").Call(w, wmCommand, answerNo, 0)
	}
}

// add shows the icon, at the size the screen needs now.
func (t *tray) add() bool {
	const smallIcon = 49
	size, _, _ := user32.NewProc("GetSystemMetrics").Call(smallIcon)
	if dpi, metric := user32.NewProc("GetDpiForWindow"), user32.NewProc("GetSystemMetricsForDpi"); dpi.Find() == nil && metric.Find() == nil {
		d, _, _ := dpi.Call(t.window)
		size, _, _ = metric.Call(smallIcon, d)
	}
	old := t.icon
	icon, err := loadIcon(iconFile, int(size))
	if err != nil {
		log.Print("can't load the tray icon: ", err)
	}
	t.icon = icon
	ok := t.notify(iconAdd) || t.notify(iconModify) // it may still be there
	if old != 0 {
		user32.NewProc("DestroyIcon").Call(old)
	}
	return ok
}

func (t *tray) notify(action uintptr) bool {
	const hasMessage, hasIcon, hasTip = 0x1, 0x2, 0x4
	n := notifyIcon{window: t.window, id: 1, flags: hasMessage | hasIcon | hasTip, message: trayIcon, icon: t.icon}
	n.size = uint32(unsafe.Sizeof(n))
	tip := "romance"
	if t.stopping {
		tip = "romance is stopping"
	}
	text, _ := syscall.UTF16FromString(tip)
	copy(n.tip[:], text)
	r, _, _ := shell32.NewProc("Shell_NotifyIconW").Call(action, uintptr(unsafe.Pointer(&n)))
	return r != 0
}

// loadIcon makes an icon from the image in an .ico file that suits size best: the
// smallest that is big enough, or else the biggest.
func loadIcon(ico []byte, size int) (uintptr, error) {
	image, err := icoImage(ico, size)
	if err != nil {
		return 0, err
	}
	const isIcon, version = 1, 0x30000
	r, _, err := user32.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&image[0])), uintptr(len(image)),
		isIcon, version, uintptr(size), uintptr(size), 0)
	if r == 0 {
		return 0, err
	}
	return r, nil
}

func icoImage(ico []byte, size int) ([]byte, error) {
	var best []byte
	bestWidth := 0
	for i := 0; len(ico) >= 6 && i < int(binary.LittleEndian.Uint16(ico[4:])); i++ {
		if len(ico) < 6+16*(i+1) {
			break
		}
		e := ico[6+16*i:]
		width := int(e[0])
		n, start := int(binary.LittleEndian.Uint32(e[8:])), int(binary.LittleEndian.Uint32(e[12:]))
		if n == 0 || start+n > len(ico) {
			break
		}
		if best == nil || bestWidth < size && width > bestWidth || width >= size && width < bestWidth {
			best, bestWidth = ico[start:start+n], width
		}
	}
	if best == nil {
		return nil, errors.New("not an icon file")
	}
	return best, nil
}
