package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"romance/internal/config"
	"romance/internal/jobs"
	"romance/internal/web"
)

func TestAppURL(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:8080": "http://127.0.0.1:8080",
		":8080":          "http://127.0.0.1:8080",
		"0.0.0.0:9000":   "http://127.0.0.1:9000",
		"[::]:9000":      "http://127.0.0.1:9000",
		"[::1]:9000":     "http://[::1]:9000",
		"localhost:80":   "http://localhost:80",
	} {
		if got := appURL(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// A taken address must stop romance before it opens the data folder.
func TestListenTaken(t *testing.T) {
	cfg := &config.Config{DataDir: "/data/a", File: "config.toml"}
	reply := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, reply) }))
	defer srv.Close()
	cfg.Listen = srv.Listener.Addr().String()
	for _, x := range []struct{ reply, want string }{
		{"<html>something else", "change listen"},
		{web.AppID("/data/b"), "different data folder"},
		{web.AppID("/data/a"), "already running"},
	} {
		reply = x.reply
		l, err := listen(cfg, false)
		if err == nil {
			l.Close()
			t.Fatal("shared an address")
		}
		if !strings.Contains(err.Error(), x.want) {
			t.Errorf("%v, want %q", err, x.want)
		}
	}
}

// Until its jobs end, a stopping romance must keep its address: without it, a
// second one could start on the same data folder.
func TestShutdownKeepsAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.NotFoundHandler()}
	go srv.Serve(ln)
	j := jobs.New()
	stopping, finish := make(chan bool), make(chan bool)
	j.Start("export", "Export", func(ctx context.Context, _ jobs.Handle) error {
		<-ctx.Done()
		close(stopping)
		<-finish
		return ctx.Err()
	})
	done := make(chan bool)
	go func() { shutdown(srv, j); close(done) }()
	<-stopping
	time.Sleep(50 * time.Millisecond)
	if l, err := net.Listen("tcp", ln.Addr().String()); err == nil {
		l.Close()
		t.Error("the address was free while a job was still running")
	}
	close(finish)
	<-done
	l, err := net.Listen("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal("the address is still taken: ", err)
	}
	l.Close()
}
