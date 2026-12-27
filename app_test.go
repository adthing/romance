package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"romance/internal/config"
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
