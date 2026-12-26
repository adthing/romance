package web

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"romance/internal/config"
	"romance/internal/export"
	"romance/internal/jobs"
	"romance/internal/library"
	"romance/internal/scrape"
	"romance/internal/store"
)

func newServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	lib := t.TempDir()
	os.MkdirAll(lib+"/gb", 0o755)
	for _, n := range []string{"A", "B", "<script>x"} {
		os.WriteFile(lib+"/gb/"+n+".gb", []byte(n), 0o644)
	}
	cfg, err := config.Load(t.TempDir(), lib)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ScreenScraper.DevPassword, cfg.IGDB.ClientSecret = "SECRET1", "SECRET2"
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	l := library.New(cfg, st)
	if _, err := l.Scan(context.Background(), func(int, int, string) {}); err != nil {
		t.Fatal(err)
	}
	s := &Server{Cfg: cfg, St: st, Lib: l, Jobs: jobs.New(), Scrape: scrape.New(cfg, st, l.Abs), Export: &export.Exporter{Cfg: cfg, St: st, Abs: l.Abs}}
	t.Cleanup(s.Jobs.Shutdown)
	return s, s.Handler()
}

func do(h http.Handler, method, target string, form url.Values, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	r.Host = "localhost:8080"
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			r.Host = hdr[i+1]
		} else {
			r.Header.Set(hdr[i], hdr[i+1])
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestPages(t *testing.T) {
	s, h := newServer(t)
	w := do(h, "POST", "/sets", url.Values{"name": {"C"}, "system": {"gb"}})
	col := strings.Split(w.Header().Get("Location"), "?")[0]
	w = do(h, "POST", "/devices", url.Values{"name": {"D"}, "path": {t.TempDir()}, "preset": {"esde"}, "set": {strings.TrimPrefix(col, "/sets/")}})
	dev := strings.Split(w.Header().Get("Location"), "?")[0]
	do(h, "POST", dev+"/setup", nil)
	g := s.St.Games()[0]
	for _, p := range []string{"/", "/?q=a&show=warnings", "/?page=99", "/games/" + g.ID, "/covers", "/covers?system=gb&region=zz&page=9", "/sets", col, "/devices", dev, dev + "/preview", "/activity", "/activity/list", "/settings"} {
		w := do(h, "GET", p, nil)
		b := w.Body.String()
		if w.Code != 200 || p != "/activity/list" && !strings.Contains(b, "</html>") {
			t.Errorf("%s: %d\n%s", p, w.Code, b)
		}
		if strings.Contains(b, "<script>x") || strings.Contains(b, "SECRET") {
			t.Errorf("%s leaks or doesn't escape", p)
		}
	}
	// Take one game out of a whole system, then put it back.
	id := strings.TrimPrefix(col, "/sets/")
	do(h, "POST", col+"/game", url.Values{"game": {g.ID}, "back": {"/"}})
	if n := len(s.St.GamesIn([]string{id})); n != 2 {
		t.Error("after taking out:", n)
	}
	do(h, "POST", col+"/game", url.Values{"game": {g.ID}, "in": {"1"}, "back": {"/"}})
	if n := len(s.St.GamesIn([]string{id})); n != 3 {
		t.Error("after putting back:", n)
	}
	do(h, "POST", "/bulk", url.Values{"all": {"1"}, "q": {"b"}, "name": {"Bs"}, "do": {"add"}, "back": {"/"}})
	for _, c := range s.St.Sets() {
		if c.Name == "Bs" && len(c.Games) != 1 {
			t.Errorf("%+v", c)
		}
	}
}

func TestCompareCovers(t *testing.T) {
	s, h := newServer(t)
	g := s.St.Games()[0]
	art := func(id, region string) store.Candidate {
		return store.Candidate{ID: id, Kind: store.BoxArt, Source: "upload", Title: "cover-" + id, Region: region, File: id + ".png"}
	}
	os.MkdirAll(s.St.ArtDir(), 0o755)
	for _, id := range []string{"mine", "us", "jp", "igdb"} {
		os.WriteFile(s.St.ArtDir()+"/"+id+".png", []byte("x"), 0o644)
	}
	s.St.UpdateGame(g.ID, func(g *store.Game) error {
		for _, c := range []store.Candidate{art("mine", ""), art("us", "us, eu"), art("jp", "jp"), art("igdb", "Japan")} {
			g.AddCandidate(c)
		}
		g.Select(store.BoxArt, "mine")
		return nil
	})
	check := func(used string) {
		t.Helper()
		b := do(h, "GET", "/covers?system=gb&region=jp", nil).Body.String()
		a, j, i := strings.Index(b, `alt="cover-mine"`), strings.Index(b, `alt="cover-jp"`), strings.Index(b, `alt="cover-igdb"`)
		if a < 0 || j < a || i < j || strings.Contains(b, "cover-us") || !strings.Contains(b, "2 other games have") {
			t.Errorf("wrong covers:\n%s", b)
		}
		if strings.Count(b, "In use") != 1 || strings.Contains(b, `name="candidate" value="`+used+`"`) {
			t.Errorf("%s should be in use", used)
		}
	}
	check("mine")
	all := do(h, "GET", "/covers?system=gb&region=all", nil).Body.String()
	for _, id := range []string{"mine", "us", "jp", "igdb"} {
		if strings.Count(all, `alt="cover-`+id+`"`) != 1 {
			t.Errorf("all covers should show %s once", id)
		}
	}
	if !strings.Contains(all, `value="all" selected`) || strings.Count(all, "In use") != 1 || !strings.Contains(all, "2 other games have nothing") {
		t.Errorf("all covers:\n%s", all)
	}
	for _, q := range []string{"", "&region=zz"} {
		if b := do(h, "GET", "/covers?system=gb"+q, nil).Body.String(); !strings.Contains(b, `value="all" selected`) {
			t.Errorf("%q should show all covers", q)
		}
	}
	var pic bytes.Buffer
	png.Encode(&pic, image.NewGray(image.Rect(0, 0, 30, 40)))
	os.WriteFile(s.St.ArtDir()+"/us.png", pic.Bytes(), 0o644)
	for _, p := range []string{"/covers?system=gb", "/games/" + g.ID} {
		b := do(h, "GET", p, nil).Body.String()
		if want := fmt.Sprintf("30 × 40 · %d B", pic.Len()); strings.Count(b, want) != 1 {
			t.Errorf("%s is missing %q:\n%s", p, want, b)
		}
	}
	if w := do(h, "HEAD", "/games/"+g.ID+"/image/us", nil); w.Header().Get("Content-Length") != fmt.Sprint(pic.Len()) {
		t.Error("the script can't learn the file size:", w.Code, w.Header())
	}
	to := "/covers?system=gb&region=jp#g-" + g.ID
	for _, id := range []string{"jp", "igdb", "mine"} {
		w := do(h, "POST", "/games/"+g.ID+"/select", url.Values{"kind": {store.BoxArt}, "candidate": {id}, "back": {to}})
		if l := w.Header().Get("Location"); !strings.HasPrefix(l, "/covers?") || !strings.HasSuffix(l, "#g-"+g.ID) {
			t.Error(l)
		}
		check(id)
	}
	w := do(h, "POST", "/games/"+g.ID+"/select", url.Values{"kind": {store.BoxArt}, "candidate": {"gone"}, "back": {to}})
	if l := w.Header().Get("Location"); !strings.Contains(l, "error=") || strings.Contains(l, "#") {
		t.Error("the error would be scrolled out of view:", l)
	}
}

func TestKeys(t *testing.T) {
	s, h := newServer(t)
	igdb, _ := s.Scrape.Scraper("igdb")
	if igdb.Ready() == "" {
		t.Fatal("ready without keys")
	}
	w := do(h, "POST", "/settings/keys/igdb", url.Values{"client_id": {" MYID "}, "client_secret": {"MYSECRET"}})
	if l := w.Header().Get("Location"); strings.Contains(l, "MY") || !strings.Contains(l, "ok=") {
		t.Fatal(l)
	}
	if igdb.Ready() != "" {
		t.Error("the keys aren't used until a restart")
	}
	do(h, "POST", "/settings/keys/igdb", url.Values{"client_id": {"NEWID"}, "client_secret": {""}})
	c, err := config.Load(s.Cfg.DataDir, "")
	if err != nil || c.IGDB.ClientID != "NEWID" || c.IGDB.ClientSecret != "MYSECRET" {
		t.Errorf("an empty field should keep the saved key: %v", err)
	}
	b := do(h, "GET", "/settings", nil).Body.String()
	if strings.Contains(b, "MYSECRET") || strings.Contains(b, "NEWID") || !strings.Contains(b, "Leave empty to keep") {
		t.Error("the page shows a key, or not that one is saved")
	}
	if n := strings.Count(b, "<details >"); n != 3 {
		t.Errorf("%d closed sources with keys, want 3", n)
	}
	w = do(h, "POST", "/settings/keys/igdb", url.Values{"client_id": {""}})
	if b := do(h, "GET", w.Header().Get("Location"), nil).Body.String(); strings.Count(b, "<details open>") != 1 {
		t.Error("the form with the error should stay open")
	}
	do(h, "POST", "/settings/keys/igdb", url.Values{"do": {"remove"}})
	if igdb.Ready() == "" {
		t.Error("still ready after removing the keys")
	}
	if w := do(h, "POST", "/settings/keys/igdb", url.Values{"client_id": {"x"}}, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Error("another site could change keys")
	}
}

func TestOtherSitesAreRefused(t *testing.T) {
	_, h := newServer(t)
	if w := do(h, "GET", "/", nil, "Host", "evil.example"); w.Code != http.StatusForbidden {
		t.Error("rebinding:", w.Code)
	}
	if w := do(h, "POST", "/scan", nil, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Error("cross-site:", w.Code)
	}
	for _, to := range []string{"https://evil.example/", "//evil.example/", "/\\evil.example"} {
		w := do(h, "POST", "/bulk", url.Values{"back": {to}})
		if l := w.Header().Get("Location"); strings.Contains(l, "evil") && !strings.HasPrefix(l, "/%5C") {
			t.Errorf("redirects to %s", l)
		}
	}
}
