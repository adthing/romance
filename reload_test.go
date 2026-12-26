package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.sock")
	if err := requestReload(path, time.Second); err == nil {
		t.Fatal("reload succeeded with nothing running")
	}
	l, reload, err := listenReload(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := listenReload(path); err == nil {
		t.Fatal("two servers shared a socket")
	}
	// The old server answers but never restarts.
	if err := requestReload(path, 100*time.Millisecond); err == nil {
		t.Fatal("reload succeeded without a new server")
	}
	<-reload

	done := make(chan error, 1)
	go func() { done <- requestReload(path, 5*time.Second) }()
	<-reload
	l.Close()
	l, _, err = listenReload(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestReloadKeepsOtherFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes")
	if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := listenReload(path); err == nil {
		t.Fatal("listened over a regular file")
	}
	if b, _ := os.ReadFile(path); string(b) != "keep" {
		t.Fatal("the file was changed")
	}
}
