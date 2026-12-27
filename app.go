package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"romance/internal/config"
	"romance/internal/web"
)

// reloadedEnv tells a romance started by a reload not to open another window.
const reloadedEnv = "ROMANCE_RELOADED"

// errOpened means romance was already running, and its window was opened.
var errOpened = errors.New("already running")

// appURL is where a browser on this computer finds romance.
func appURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// listen takes romance's address. It comes before anything touches the data
// folder: opening romance twice must not run two copies on one folder.
func listen(cfg *config.Config, app bool) (net.Listener, error) {
	l, err := net.Listen("tcp", cfg.Listen)
	if err == nil {
		return l, nil
	}
	url := appURL(cfg.Listen)
	switch id := runningID(url); {
	case id == "":
		return nil, fmt.Errorf("can't use the address %s: %w. If another program uses it, change listen in %s", cfg.Listen, err, cfg.File)
	case id != web.AppID(cfg.DataDir):
		return nil, fmt.Errorf("another romance with a different data folder is using %s. Quit it, or change listen in %s", cfg.Listen, cfg.File)
	case !app:
		return nil, fmt.Errorf("romance is already running at %s", url)
	}
	if err := openWindow(url); err != nil {
		return nil, err
	}
	return nil, errOpened
}

// runningID asks what is at url which romance it is, or returns "" if it isn't one.
func runningID(url string) string {
	c := http.Client{Timeout: 2 * time.Second}
	r, err := c.Get(url + "/app/id")
	if err != nil {
		return ""
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 200))
	if id := string(b); r.StatusCode == http.StatusOK && strings.HasPrefix(id, "romance ") {
		return id
	}
	return ""
}

// openWindow shows url in a window of its own if a browser here can do that,
// or else in a tab of the default browser.
func openWindow(url string) error {
	for _, c := range append(windowCommands(url), tabCommand(url)) {
		cmd := exec.Command(c[0], c[1:]...)
		detach(cmd)
		if cmd.Start() == nil {
			go cmd.Wait()
			return nil
		}
	}
	return fmt.Errorf("couldn't open a browser. Open %s yourself", url)
}

// logToFile keeps the log in the data folder: a desktop app has no terminal.
// The function it returns closes the file.
func logToFile(dataDir string) func() {
	f, err := os.OpenFile(filepath.Join(dataDir, "romance.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		log.Print("can't keep a log file: ", err)
		return func() {}
	}
	// The file comes first: without a terminal, writing to stderr can fail.
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	return func() {
		log.SetOutput(os.Stderr)
		f.Close()
	}
}
