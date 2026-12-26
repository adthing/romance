package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// errReload makes main replace this process with the program now on disk.
var errReload = errors.New("reload")

// listenReload answers on a Unix socket so `make reload` can restart romance.
// "id" returns an ID that is new for each start; "reload" also asks for a restart.
func listenReload(path string) (net.Listener, <-chan struct{}, error) {
	if _, err := ask(path, "id"); err == nil {
		return nil, nil, fmt.Errorf("another romance is already using %s", path)
	}
	// A crash leaves the socket behind. Never remove any other kind of file.
	if fi, err := os.Lstat(path); err == nil && fi.Mode().Type() == fs.ModeSocket {
		os.Remove(path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, nil, err
	}
	id := strconv.FormatInt(time.Now().UnixNano(), 10)
	reload := make(chan struct{}, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetDeadline(time.Now().Add(time.Second))
			msg, _ := bufio.NewReader(c).ReadString('\n')
			fmt.Fprintln(c, id)
			c.Close()
			if msg == "reload\n" {
				select {
				case reload <- struct{}{}:
				default: // already asked
				}
			}
		}
	}()
	return l, reload, nil
}

func ask(path, msg string) (string, error) {
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := fmt.Fprintln(c, msg); err != nil {
		return "", err
	}
	id, err := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(id), err
}

// requestReload restarts the romance listening on path and waits until the new
// one answers.
func requestReload(path string, wait time.Duration) error {
	old, err := ask(path, "reload")
	if err != nil {
		return fmt.Errorf("can't reach a running romance: start one with make run (%w)", err)
	}
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if id, err := ask(path, "id"); err == nil && id != old {
			return nil
		}
	}
	return fmt.Errorf("romance didn't come back within %s: look at the terminal running make run", wait)
}
