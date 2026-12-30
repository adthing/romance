package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

// windowCommands lists ways to open url in a window without tabs. Edge comes
// with Windows, so it is the last resort.
func windowCommands(url string) (cmds [][]string) {
	for _, exe := range []string{`Google\Chrome\Application\chrome.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`, `Microsoft\Edge\Application\msedge.exe`} {
		for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			dir := os.Getenv(v)
			if dir == "" {
				continue
			}
			p := filepath.Join(dir, exe)
			if _, err := os.Stat(p); err == nil {
				cmds = append(cmds, []string{p, "--app=" + url})
			}
		}
	}
	return cmds
}

func tabCommand(url string) []string {
	return []string{"rundll32", "url.dll,FileProtocolHandler", url}
}

// openFolder shows dir in File Explorer. It doesn't run explorer.exe, which
// misreads some names, such as those with commas.
func openFolder(dir string) error {
	path, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("explore")
	const showNormal = 1
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(path)), 0, 0, showNormal)
	if r <= 32 {
		return fmt.Errorf("Windows error %d", r)
	}
	return nil
}

// detach has nothing to do: on Windows a browser outlives the program that started it.
func detach(*exec.Cmd) {}

func showError(heading, msg string) {
	text, err := syscall.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	title, err := syscall.UTF16PtrFromString(heading)
	if err != nil {
		return
	}
	const iconError = 0x10
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), iconError)
}
