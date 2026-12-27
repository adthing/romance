package web

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"romance/internal/store"
)

func TestManual(t *testing.T) {
	s, h := newServer(t)
	g := s.St.Games()[0]
	upload := func(kind, content string) string {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		m.WriteField("kind", kind)
		f, _ := m.CreateFormFile("image", "Mine.pdf")
		f.Write([]byte(content))
		m.Close()
		r := httptest.NewRequest("POST", "/games/"+g.ID+"/upload", &b)
		r.Host = "localhost:8080"
		r.Header.Set("Content-Type", m.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Header().Get("Location")
	}
	if l := upload(store.Manual, "<script>"); !strings.Contains(l, "error=") {
		t.Error("not a PDF:", l)
	}
	if l := upload(store.Manual, "%PDF-1.4 "+strings.Repeat("x", 45<<20)); strings.Contains(l, "error=") { // more than other forms allow
		t.Fatal(l)
	}
	g, _ = s.St.Game(g.ID)
	c := g.Pick(store.Manual)
	if c == nil {
		t.Fatal("the manual wasn't chosen")
	}
	page := "/games/" + g.ID
	w := do(h, "GET", page+"/manual/"+c.ID, nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") {
		t.Error(w.Code, w.Header())
	}
	if w := do(h, "GET", page+"/image/"+c.ID, nil); w.Code != 404 {
		t.Error("served as an image:", w.Code)
	}
	if w := do(h, "GET", page+"/art/manual", nil); w.Code != 404 {
		t.Error("served as artwork:", w.Code)
	}
	if b := do(h, "GET", page, nil).Body.String(); !strings.Contains(b, "Read manual") || !strings.Contains(b, "45.0 MB") {
		t.Error("the page lacks the manual")
	}
	do(h, "POST", page+"/select", url.Values{"kind": {store.Manual}, "candidate": {""}})
	if g, _ := s.St.Game(g.ID); g.Pick(store.Manual) != nil {
		t.Error("still chosen")
	}
	// A lost file is explained on the game's page.
	os.Remove(s.Scrape.ArtPath(*c))
	if l := do(h, "GET", page+"/manual/"+c.ID, nil).Header().Get("Location"); !strings.HasPrefix(l, page+"?error=") {
		t.Error(l)
	}
}
