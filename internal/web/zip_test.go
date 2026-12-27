package web

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"romance/internal/jobs"
	"romance/internal/store"
)

func zipDevice(t *testing.T, s *Server, h http.Handler) (dev string) {
	t.Helper()
	set, err := s.St.UpdateSet("", func(c *store.Set) error { c.Name, c.Systems = "All", []string{"gb"}; return nil })
	if err != nil {
		t.Fatal(err)
	}
	w := do(h, "POST", "/devices", url.Values{"name": {"My/Brick é"}, "zip": {"1"}, "preset": {"nextui"}, "set": {set.ID}})
	dev = strings.Split(w.Header().Get("Location"), "?")[0]
	if !strings.HasPrefix(dev, "/devices/") {
		t.Fatal(w.Header())
	}
	return dev
}

var zipTokenField = regexp.MustCompile(`name="token" value="(\w+)"`)

func zipToken(t *testing.T, h http.Handler, dev string) url.Values {
	t.Helper()
	b := do(h, "GET", dev+"/preview", nil).Body.String()
	m := zipTokenField.FindStringSubmatch(b)
	if m == nil || !strings.Contains(b, "Download zip") || strings.Contains(b, "Free now") {
		t.Fatal(b)
	}
	return url.Values{"token": {m[1]}}
}

func TestZipDownload(t *testing.T) {
	s, h := newServer(t)
	dev := zipDevice(t, s, h)
	for _, p := range []string{dev, "/export"} {
		if b := do(h, "GET", p, nil).Body.String(); !strings.Contains(b, "zip") || strings.Contains(b, "-1 B") || strings.Contains(b, "Set up") {
			t.Error(p, b)
		}
	}
	form := zipToken(t, h, dev)
	w := do(h, "POST", dev+"/zip", form)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal(w.Code, w.Header())
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	want := 2 // the name that can't be on a card is left out
	if oddOnCard {
		want = 3
	}
	if err != nil || len(z.File) != want {
		t.Fatal(err, z)
	}
	w = do(h, "POST", dev+"/zip", url.Values{"token": {"old"}})
	if to := w.Header().Get("Location"); w.Code != 303 || !strings.HasPrefix(to, dev+"/preview?error=") {
		t.Error(w.Code, to)
	}
	if w := do(h, "POST", dev+"/zip", form, "Origin", "http://evil.example"); w.Code != 403 {
		t.Error("another site started a download:", w.Code)
	}
}

func TestZipDeviceForm(t *testing.T) {
	s, h := newServer(t)
	dev := zipDevice(t, s, h)
	id := strings.TrimPrefix(dev, "/devices/")
	w := do(h, "POST", dev, url.Values{"name": {"D"}, "zip": {""}, "path": {""}, "preset": {"nextui"}})
	if to := w.Header().Get("Location"); !strings.Contains(to, "field=path") {
		t.Error("a card needs a folder:", to)
	}
	card := t.TempDir()
	do(h, "POST", dev, url.Values{"name": {"D"}, "zip": {""}, "path": {card}, "preset": {"nextui"}})
	do(h, "POST", dev, url.Values{"name": {"D"}, "zip": {"1"}, "path": {""}, "preset": {"nextui"}})
	if d, _ := s.St.Device(id); !d.Zip || d.Path != card {
		t.Errorf("the card folder was forgotten: %+v", d)
	}
}

// Losing the browser ends the job, even when it isn't reading.
func TestZipCanceled(t *testing.T) {
	s, h := newServer(t)
	big := s.Cfg.Library + "/gb/Big.gb"
	f, _ := os.Create(big)
	f.Truncate(64 << 20)
	f.Close()
	s.StartScan()
	wait := func() jobs.Status {
		t.Helper()
		for range 1000 {
			if j := s.Jobs.List()[0]; !j.Active() {
				return j
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("the job never ended")
		return jobs.Status{}
	}
	wait()
	dev := zipDevice(t, s, h)
	form := zipToken(t, h, dev)
	srv := httptest.NewServer(h)
	defer srv.Close()

	for _, how := range []string{"browser", "activity"} {
		r, err := http.PostForm(srv.URL+dev+"/zip", form)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadFull(r.Body, make([]byte, 1000))
		if how == "activity" {
			if w := do(h, "POST", dev+"/zip", form); w.Code != 303 {
				t.Error("two downloads at once:", w.Code)
			}
			s.Jobs.Cancel(s.Jobs.List()[0].ID)
		} else {
			r.Body.Close()
		}
		if j := wait(); j.State != jobs.Canceled {
			t.Error(how, j.State, j.Message)
		}
		if how == "activity" {
			if _, err := io.Copy(io.Discard, r.Body); err == nil {
				t.Error("a stopped download looked complete")
			}
			r.Body.Close()
		}
	}
}
