package web

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"romance/internal/export"
	"romance/internal/jobs"
	"romance/internal/store"
)

func TestQuit(t *testing.T) {
	s, h := newServer(t)
	if w := do(h, "POST", "/quit", nil); w.Code < 400 {
		t.Error("a server without a window can be stopped:", w.Code)
	}
	if strings.Contains(do(h, "GET", "/", nil).Body.String(), `action="/quit"`) {
		t.Error("a server without a window has a Quit button")
	}

	quit := make(chan bool, 2)
	s.Quit = func() { quit <- true }
	h = s.Handler()
	if !strings.Contains(do(h, "GET", "/", nil).Body.String(), `action="/quit"`) {
		t.Error("no Quit button")
	}
	if w := do(h, "POST", "/quit", nil, "Origin", "http://evil.example", "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Error("another website can stop romance:", w.Code)
	}
	if _, err := s.Jobs.Start("export:x", "Export to <Brick>", func(ctx context.Context, _ jobs.Handle) error {
		<-ctx.Done()
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	b := do(h, "POST", "/quit", nil).Body.String()
	if !strings.Contains(b, "Export to &lt;Brick&gt;") || !strings.Contains(b, "Quit anyway") {
		t.Error("doesn't say what quitting stops:", b)
	}
	select {
	case <-quit:
		t.Fatal("interrupted an export without asking")
	case <-time.After(1200 * time.Millisecond):
	}
	if b := do(h, "POST", "/quit", url.Values{"anyway": {"1"}}).Body.String(); !strings.Contains(b, "has stopped") || strings.Contains(b, `href="/sets"`) {
		t.Error("last page:", b)
	}
	select {
	case <-quit:
	case <-time.After(5 * time.Second):
		t.Fatal("didn't quit")
	}
}

func TestDriveSuggestions(t *testing.T) {
	s, _ := newServer(t)
	w := httptest.NewRecorder()
	s.partial(w, "devices", "device-fields", map[string]any{"Form": &store.Device{}, "Wrong": map[string]string(nil), "Drives": []export.Drive{{Path: "/media/<you>/SD", Free: 1 << 30, Total: 2 << 30}, {Path: `E:\`, Total: 1 << 30}}})
	b := w.Body.String()
	for _, want := range []string{`<option value="/media/&lt;you&gt;/SD">1.0 GB free of 2.0 GB</option>`, `<code>/media/&lt;you&gt;/SD</code> (2.0 GB), <code>E:\</code> (1.0 GB)`, "</fieldset>"} {
		if !strings.Contains(b, want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
}
