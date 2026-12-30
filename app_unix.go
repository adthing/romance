//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

// windowCommands lists ways to open url in a window without tabs. Only
// browsers based on Chromium can.
func windowCommands(url string) (cmds [][]string) {
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		for _, n := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Chromium"} {
			for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
				app := filepath.Join(dir, n+".app")
				if _, err := os.Stat(app); err == nil {
					cmds = append(cmds, []string{"open", "-na", app, "--args", "--app=" + url})
				}
			}
		}
		return cmds
	}
	for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser"} {
		if p, err := exec.LookPath(n); err == nil {
			cmds = append(cmds, []string{p, "--app=" + url})
		}
	}
	return cmds
}

func tabCommand(url string) []string {
	if runtime.GOOS == "darwin" {
		return []string{"open", url}
	}
	return []string{"xdg-open", url}
}

// openFolder shows dir in the system's file manager.
func openFolder(dir string) error {
	c := tabCommand(dir) // opens folders too
	cmd := exec.Command(c[0], c[1:]...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// detach keeps Ctrl-C in romance's terminal from closing the user's browser.
func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// showError shows a dialog, if there is a way to.
func showError(title, msg string) {
	cmds := [][]string{
		{"zenity", "--error", "--no-markup", "--title=" + title, "--text=" + msg},
		{"kdialog", "--title", title, "--error", msg},
	}
	if runtime.GOOS == "darwin" {
		cmds = [][]string{{"osascript", "-e", "on run argv", "-e", `display alert "` + title + `" message (item 1 of argv)`, "-e", "end run", msg}}
	}
	for _, c := range cmds {
		if p, err := exec.LookPath(c[0]); err == nil {
			exec.Command(p, c[1:]...).Run()
			return
		}
	}
}

// pickFolder would show the system's window for choosing a folder. Without it,
// romance shows folders on a page.
var pickFolder func(start string) (string, error)

// tray would be an icon beside the clock. Only Windows has one so far.
type tray struct{}

func startTray(open, quit func(), active func() []string) (*tray, error) { return nil, nil }

func (*tray) showStopping() {}
func (*tray) remove()       {}
