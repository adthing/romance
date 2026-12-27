package main

import (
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

// detach has nothing to do: on Windows a browser outlives the program that started it.
func detach(*exec.Cmd) {}

func showError(msg string) {
	text, err := syscall.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	title, _ := syscall.UTF16PtrFromString("romance can't start")
	const iconError = 0x10
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), iconError)
}
