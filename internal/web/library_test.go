package web

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"romance/internal/jobs"
)

func TestChooseLibrary(t *testing.T) {
	s, h := newServer(t)
	old := s.Cfg.Library
	s.Cfg.Library, s.Cfg.LibraryFlag = "", false // as on first run
	const at = "/settings/library"
	b := do(h, "GET", "/", nil).Body.String()
	if !strings.Contains(b, `action="/settings/library"`) || strings.Contains(b, "restart") {
		t.Error("first page:", b)
	}

	// A mistake keeps what was typed, on the page it was typed on.
	for _, page := range []string{"/", "/settings"} {
		l := do(h, "POST", at, url.Values{"library": {"/no/<such>"}, "back": {page}}).Header().Get("Location")
		if !strings.HasPrefix(l, page+"?") {
			t.Fatal(l)
		}
		b := do(h, "GET", l, nil).Body.String()
		if !strings.Contains(b, `value="/no/&lt;such&gt;"`) || strings.Count(b, `role="alert"`) != 1 || !strings.Contains(b, `id="library-error"`) {
			t.Error(page, b)
		}
	}

	next := t.TempDir()
	os.Mkdir(filepath.Join(next, "nes"), 0o755)
	os.WriteFile(filepath.Join(next, "nes", "N.nes"), []byte("N"), 0o644)
	form := url.Values{"library": {next}, "back": {"/"}}
	if w := do(h, "POST", at, form, "Origin", "http://evil.example", "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Error("another website can change the folder:", w.Code)
	}
	id, _ := s.Jobs.Start("x", "X", func(ctx context.Context, _ jobs.Handle) error { <-ctx.Done(); return ctx.Err() })
	if l := do(h, "POST", at, form).Header().Get("Location"); !strings.Contains(l, "busy") || s.Cfg.LibraryDir() != "" {
		t.Error("changed during a job:", l)
	}
	s.Jobs.Cancel(id)
	wait := func() {
		for s.Jobs.List()[0].Active() {
			time.Sleep(time.Millisecond)
		}
	}
	wait()

	if l := do(h, "POST", at, form).Header().Get("Location"); !strings.HasPrefix(l, "/activity?ok=") {
		t.Fatal(l)
	}
	wait()
	if total := s.Lib.Report().Total; total != 1 || len(s.St.Games()) != 4 {
		t.Errorf("found %d games, keeps %d", total, len(s.St.Games()))
	}
	if b := do(h, "GET", "/settings", nil).Body.String(); !strings.Contains(b, "Change folder") {
		t.Error(b)
	}
	// Going back finds the old games again.
	do(h, "POST", at, url.Values{"library": {old}})
	wait()
	for _, g := range s.St.Games() {
		if g.Missing != (g.System == "nes") {
			t.Errorf("%s: missing %v", g.Path, g.Missing)
		}
	}

	s.Cfg.LibraryFlag = true
	if b := do(h, "GET", "/settings", nil).Body.String(); strings.Contains(b, `action="/settings/library"`) {
		t.Error("offers to change what -library sets")
	}
}

func TestBrowse(t *testing.T) {
	s, h := newServer(t)
	s.Cfg.LibraryFlag = false
	const at = "/settings/library/browse"
	get := func(dir string) string {
		w := do(h, "GET", at+"?"+url.Values{"back": {"/"}, "library": {dir}}.Encode(), nil)
		if w.Code != 200 {
			t.Fatal(dir, w.Code)
		}
		return w.Body.String()
	}
	dir := t.TempDir()
	for _, d := range []string{"B & c", "a", ".hidden", "$RECYCLE.BIN", "roms/gb", "roms/nes"} {
		os.MkdirAll(filepath.Join(dir, d), 0o755)
	}
	os.WriteFile(filepath.Join(dir, "file.txt"), nil, 0o644)

	b := get(`"` + dir + `"`)
	for _, want := range []string{"B &amp; c", "B%20%26%20c", "2 console folders", "Up one folder", `name="back" value="/"`} {
		if !strings.Contains(b, want) {
			t.Errorf("no %q in\n%s", want, b)
		}
	}
	for _, no := range []string{"hidden<", "RECYCLE", "file.txt"} {
		if strings.Contains(b, no) {
			t.Error("lists", no)
		}
	}
	if strings.Index(b, ">a<") > strings.Index(b, ">B &amp; c<") {
		t.Error("not sorted")
	}
	if b := get(filepath.Join(dir, "roms", "gb")); !strings.Contains(b, "folder for Game Boy only") || !strings.Contains(b, "no folders in here") {
		t.Error("console folder:", b)
	}
	if b := get(""); strings.Contains(b, "Use this folder") || strings.Contains(b, `role="alert"`) || !strings.Contains(b, "set-row") {
		t.Error("start:", b)
	}
	if b := get(filepath.Join(dir, "none")); !strings.Contains(b, "none</code>") || !strings.Contains(b, "There is no folder here") || !strings.Contains(b, "set-row") {
		t.Error("missing folder:", b)
	}
	s.Cfg.LibraryFlag = true
	if w := do(h, "GET", at, nil); w.Code != 303 {
		t.Error("browses for a folder that -library sets:", w.Code)
	}
}

func TestPickFolder(t *testing.T) {
	s, h := newServer(t)
	s.Cfg.LibraryFlag = false
	const at = "/settings/library/pick"
	post := func(addr string) *url.URL {
		r := httptest.NewRequest("POST", at, strings.NewReader(url.Values{"back": {"/"}, "library": {"typed"}}.Encode()))
		r.Host, r.RemoteAddr = "localhost:8080", addr
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		u, err := url.Parse(w.Header().Get("Location"))
		if w.Code != 303 || err != nil {
			t.Fatal(w.Code, err)
		}
		return u
	}
	check := func(what string, u *url.URL, page, dir string) {
		t.Helper()
		if u.Path != page || u.Query().Get("library") != dir {
			t.Errorf("%s: %s", what, u)
		}
	}
	const here, browse = "127.0.0.1:5000", "/settings/library/browse"
	check("without a window", post(here), browse, "typed")

	opened, reply, fail := "", "/picked & <x>", error(nil)
	s.PickFolder = func(start string) (string, error) { opened = start; return reply, fail }
	check("picked", post(here), browse, reply)
	if opened != s.Cfg.Library {
		t.Error("opened at", opened)
	}
	opened = ""
	check("from another computer", post("192.168.1.9:5000"), browse, "typed")
	if opened != "" {
		t.Error("opened a window for another computer")
	}
	reply = ""
	u := post(here)
	check("cancelled", u, "/", "typed")
	if b := do(h, "GET", "/settings?library=typed", nil).Body.String(); !strings.Contains(b, `value="typed"`) || strings.Contains(b, `role="alert"`) {
		t.Error("cancelling loses what was typed:", b)
	}
	fail = errors.New("x")
	check("failed", post(here), browse, "typed")
	s.picking.Lock()
	if u := post(here); !strings.Contains(u.Query().Get("error"), "already open") {
		t.Error("opened twice:", u)
	}
	s.picking.Unlock()
	if w := do(h, "POST", at, nil, "Origin", "http://evil.example", "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Error("another website can open a window:", w.Code)
	}
}

func TestOpenDataFolder(t *testing.T) {
	s, h := newServer(t)
	send := func(method, at, addr string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, at, nil)
		r.Host, r.RemoteAddr = "localhost:8080", addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const here, away, at, button = "127.0.0.1:5000", "192.168.1.9:5000", "/settings/folder", "Open folder"
	page := func(addr string) string { return send("GET", "/settings", addr).Body.String() }
	refused := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		if u, err := url.Parse(w.Header().Get("Location")); w.Code != 303 || err != nil || !strings.Contains(u.Query().Get("error"), s.Cfg.DataDir) {
			t.Errorf("%s: %d %s", what, w.Code, w.Header().Get("Location"))
		}
	}
	if b := page(here); strings.Contains(b, button) || !strings.Contains(b, "Data folder") {
		t.Error("without a window:", b)
	}
	refused("without a window", send("POST", at, here))

	opened, fail := "", error(nil)
	s.OpenFolder = func(dir string) error { opened = dir; return fail }
	if strings.Contains(page(away), button) {
		t.Error("offers to open a folder on another computer")
	}
	refused("from another computer", send("POST", at, away))
	if w := do(h, "POST", at, nil, "Origin", "http://evil.example", "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Error("another website can open a folder:", w.Code)
	}
	if opened != "" {
		t.Error("opened", opened)
	}
	if !strings.Contains(page(here), button) {
		t.Error("no button")
	}
	if w := send("POST", at, here); w.Code != 204 || opened != s.Cfg.DataDir {
		t.Error("open:", w.Code, opened)
	}
	fail = errors.New("x")
	refused("failed", send("POST", at, here))
}
