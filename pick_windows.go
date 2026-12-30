package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user32  = syscall.NewLazyDLL("user32.dll")
	ole32   = syscall.NewLazyDLL("ole32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")
)

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

var (
	clsidFileOpenDialog = guid{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = guid{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidShellItem        = guid{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

// comObject is a Windows COM object: its methods are called by position.
type comObject struct{ methods *[32]uintptr }

const (
	comRelease      = 2
	dialogShow      = 3
	dialogSetOpts   = 9
	dialogGetOpts   = 10
	dialogSetFolder = 12
	dialogSetTitle  = 17
	dialogGetResult = 20
	itemGetName     = 5
)

//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return failure(r)
}

type hresult uint32

func (h hresult) Error() string { return fmt.Sprintf("Windows error %#x", uint32(h)) }

func failure(r uintptr) error {
	if int32(r) < 0 {
		return hresult(r)
	}
	return nil
}

// pickFolder shows Windows' own window for choosing a folder, opened at start if
// that isn't empty. It returns "" if the user cancels.
var pickFolder = func(start string) (string, error) {
	runtime.LockOSThread() // COM and windows belong to one thread
	defer runtime.UnlockOSThread()
	// Sharp text on high-resolution screens. Windows before 2017 lacks this.
	if p := user32.NewProc("SetThreadDpiAwarenessContext"); p.Find() == nil {
		const perMonitorV2 = ^uintptr(3) // -4
		old, _, _ := p.Call(perMonitorV2)
		defer p.Call(old)
	}
	const apartmentThreaded, disableOLE1DDE = 0x2, 0x4
	if r, _, _ := ole32.NewProc("CoInitializeEx").Call(0, apartmentThreaded|disableOLE1DDE); failure(r) != nil {
		return "", failure(r)
	}
	defer ole32.NewProc("CoUninitialize").Call()

	var dialog *comObject
	const inProcess = 1
	r, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dialog)))
	if err := failure(r); err != nil {
		return "", err
	}
	defer dialog.call(comRelease)
	var opts uint32
	if err := dialog.call(dialogGetOpts, uintptr(unsafe.Pointer(&opts))); err != nil {
		return "", err
	}
	const noChangeDir, pickFolders, forceFileSystem = 0x8, 0x20, 0x40
	if err := dialog.call(dialogSetOpts, uintptr(opts|noChangeDir|pickFolders|forceFileSystem)); err != nil {
		return "", err
	}
	title, _ := syscall.UTF16PtrFromString("Choose your ROM folder")
	dialog.call(dialogSetTitle, uintptr(unsafe.Pointer(title)))
	if p, err := syscall.UTF16PtrFromString(start); err == nil && start != "" {
		var item *comObject
		r, _, _ := shell32.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(p)), 0,
			uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
		if failure(r) == nil {
			dialog.call(dialogSetFolder, uintptr(unsafe.Pointer(item)))
			item.call(comRelease)
		}
	}

	owner := ownerWindow()
	defer user32.NewProc("DestroyWindow").Call(owner)
	err := dialog.call(dialogShow, owner)
	if err == hresult(0x800704C7) { // cancelled
		return "", nil
	} else if err != nil {
		return "", err
	}
	var item *comObject
	if err := dialog.call(dialogGetResult, uintptr(unsafe.Pointer(&item))); err != nil {
		return "", err
	}
	defer item.call(comRelease)
	var name *uint16
	const fileSystemPath = 0x80058000
	if err := item.call(itemGetName, fileSystemPath, uintptr(unsafe.Pointer(&name))); err != nil {
		return "", err
	}
	defer ole32.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(name)))
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(name), 2*n)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(name, n)), nil
}

// ownerWindow makes an empty window that keeps the dialog above the browser.
// Windows doesn't let a program in the background just move to the front.
func ownerWindow() uintptr {
	var box struct{ left, top, right, bottom int32 }
	browser, _, _ := user32.NewProc("GetForegroundWindow").Call()
	user32.NewProc("GetWindowRect").Call(browser, uintptr(unsafe.Pointer(&box)))
	class, _ := syscall.UTF16PtrFromString("STATIC")
	const topmost, toolWindow, popup, visible = 0x8, 0x80, 0x80000000, 0x10000000
	w, _, _ := user32.NewProc("CreateWindowExW").Call(topmost|toolWindow, uintptr(unsafe.Pointer(class)), 0, popup|visible,
		uintptr(box.left+(box.right-box.left)/2), uintptr(box.top+(box.bottom-box.top)/2), 0, 0, 0, 0, 0, 0)
	user32.NewProc("SetForegroundWindow").Call(w)
	return w
}
