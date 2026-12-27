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
	"runtime"
	"strings"
	"testing"

	"romance/internal/config"
	"romance/internal/export"
	"romance/internal/jobs"
	"romance/internal/library"
	"romance/internal/scrape"
	"romance/internal/store"
)

// oddName is a game whose name must be escaped, and oddHTML is how a page shows
// it. It can't go on a card, unless this is Windows, which can't store it at all.
var oddName, oddHTML, oddOnCard = "<script>x", "&lt;script&gt;x", false

func init() {
	if runtime.GOOS == "windows" {
		oddName, oddHTML, oddOnCard = "&amp;script", "&amp;amp;script", true
	}
}

func newServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	lib := t.TempDir()
	os.MkdirAll(lib+"/gb", 0o755)
	for _, n := range []string{"A", "B", oddName} {
		if err := os.WriteFile(lib+"/gb/"+n+".gb", []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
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
	for _, p := range []string{"/", "/?q=a&show=warnings", "/?page=99", "/games/" + g.ID, "/covers", "/covers?system=gb&region=zz&page=9", "/sets", col, "/export", "/frontends/built-in/nextui", "/frontends/built-in/esde", dev, dev + "/preview", "/activity", "/activity/list", "/settings"} {
		w := do(h, "GET", p, nil)
		b := w.Body.String()
		if w.Code != 200 || p != "/activity/list" && !strings.Contains(b, "</html>") {
			t.Errorf("%s: %d\n%s", p, w.Code, b)
		}
		if strings.Contains(b, oddName) || strings.Contains(b, "SECRET") {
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
	do(h, "POST", "/bulk", url.Values{"q": {"b"}, "name": {"Bs"}, "do": {"add-all"}, "back": {"/"}})
	do(h, "POST", "/bulk", url.Values{"game": {g.ID}, "name": {"Ticked"}, "do": {"add"}, "back": {"/"}})
	n := 0
	for _, c := range s.St.Sets() {
		if c.Name == "Bs" || c.Name == "Ticked" {
			n++
			if len(c.Games) != 1 {
				t.Errorf("%+v", c)
			}
		}
	}
	if n != 2 {
		t.Error("sets made from the list:", n)
	}
	if l := do(h, "POST", "/bulk", url.Values{"do": {"add"}, "name": {"None"}, "back": {"/"}}).Header().Get("Location"); !strings.Contains(l, "error=") {
		t.Error("nothing was ticked:", l)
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
		if want := fmt.Sprintf("30 × 40, %d B", pic.Len()); strings.Count(b, want) != 1 {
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

func TestFormsKeepWhatWasTyped(t *testing.T) {
	s, h := newServer(t)
	follow := func(to string, v url.Values) string {
		t.Helper()
		l := do(h, "POST", to, v).Header().Get("Location")
		if !strings.Contains(l, "error=") {
			t.Fatal("no error:", l)
		}
		return do(h, "GET", l, nil).Body.String()
	}
	bad := url.Values{"name": {"My <Brick>"}, "path": {"not/full"}, "preset": {"esde"}, "art_kind": {store.Logo}, "manuals": {"1"}}
	d, err := s.St.UpdateDevice("", func(d *store.Device) error { d.Name, d.Path, d.Preset = "Saved", "/x", "nextui"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{"/devices", "/devices/" + d.ID} {
		b := follow(to, bad)
		for _, want := range []string{`value="My &lt;Brick&gt;"`, `value="not/full"`, `id="path-error"`, `value="esde" selected`, `value="` + store.Logo + `" selected`, `name="manuals" value="1" checked`} {
			if !strings.Contains(b, want) {
				t.Errorf("%s lost %s", to, want)
			}
		}
	}
	if b := follow("/devices", bad); strings.Contains(b, `class="notice notice-error"`) {
		t.Error("the error is shown twice")
	}
	if d, _ := s.St.Device(d.ID); d.Name != "Saved" {
		t.Error("the device changed:", d.Name)
	}
	if b := follow("/sets", url.Values{"name": {" "}, "system": {"gb"}}); !strings.Contains(b, `value="gb" checked`) {
		t.Error("the new set lost its systems")
	}
}

func TestBlocks(t *testing.T) {
	for _, c := range []struct {
		total, free, adding, freed int64
		used, added, over          int
	}{{4800, 4800, 0, 0, 0, 0, 0}, {4800, 2400, 1200, 0, 24, 12, 0}, {4800, 2400, 1, 0, 24, 1, 0}, {4800, 0, 2400, 2400, 24, 24, 0},
		{4800, 2400, 3000, 0, 24, 24, 6}, {4800, 0, 100, 0, 48, 0, 1}, {4800, 2400, 99999, 0, 24, 24, 24}} {
		n := map[string]int{}
		for _, x := range blocks(c.total, c.free, c.adding, c.freed) {
			n[x]++
		}
		if n["used"] != c.used || n["new"] != c.added || n["over"] != c.over || n["used"]+n["new"]+n[""] != cardBlocks {
			t.Errorf("%+v: %v", c, n)
		}
	}
	if blocks(-1, -1, 5, 0) != nil {
		t.Error("the size of the card isn't known")
	}
}

func TestJobWords(t *testing.T) {
	j := jobs.Status{Key: "export:/card", Done: 512, Total: 2048}
	if a := jobAmount(j); a != "512.0 MB of 2.0 GB" {
		t.Error(a)
	}
	j = jobs.Status{Key: "batch:1", Done: 3, Total: 9, Problems: []string{"Donkey Kong: no answer"}}
	if a := jobAmount(j); a != "3 of 9 games" || needsKeys(j) {
		t.Error(a, needsKeys(j))
	}
	for _, p := range []string{"IGDB, A: source unavailable: Twitch rejected the IGDB client ID or secret", "ScreenScraper refused access. Check your account in Settings"} {
		if !needsKeys(jobs.Status{Key: "batch:1", Problems: []string{p}}) {
			t.Error("should point to Settings:", p)
		}
	}
	if sentence("élan") != "Élan" || sentence("romance is busy") != "romance is busy" || sentence("") != "" {
		t.Error("sentence")
	}
}

func TestMissingFiles(t *testing.T) {
	s, h := newServer(t)
	page := func() string { return do(h, "GET", "/?show=missing", nil).Body.String() }
	if !strings.Contains(page(), "No files are missing") {
		t.Error("nothing is missing yet")
	}
	s.St.UpdateGame(s.St.Games()[0].ID, func(g *store.Game) error { g.Missing = true; return nil })
	if b := page(); !strings.Contains(b, "Your choices are kept") || strings.Contains(b, `value="scrape`) || strings.Contains(b, `name="game"`) {
		t.Error("missing files can't be scraped or exported")
	}
}

func TestSetNamesDiffer(t *testing.T) {
	s, h := newServer(t)
	post := func(to string, v url.Values) string { return do(h, "POST", to, v).Header().Get("Location") }
	a := strings.Split(post("/sets", url.Values{"name": {"Flow"}}), "?")[0]
	b := strings.Split(post("/sets", url.Values{"name": {"Other"}}), "?")[0]
	for _, to := range []string{"/sets", b} {
		if l := post(to, url.Values{"name": {" flow"}}); !strings.Contains(l, "error=") {
			t.Errorf("%s made a second Flow: %s", to, l)
		}
	}
	if l := post(a, url.Values{"name": {"FLOW"}}); strings.Contains(l, "error=") {
		t.Error("a set can't keep its own name:", l)
	}
	post("/bulk", url.Values{"game": {s.St.Games()[0].ID}, "name": {"flow"}, "do": {"add"}, "back": {"/"}})
	if c, _ := s.St.Set(strings.TrimPrefix(a, "/sets/")); len(s.St.Sets()) != 2 || len(c.Games) != 1 {
		t.Error("adding to a name in use should add to that set")
	}
}

func TestNewChoices(t *testing.T) {
	s, h := newServer(t)
	id := s.St.Games()[0].ID
	add := func(c string) {
		s.St.UpdateGame(id, func(g *store.Game) error {
			g.AddCandidate(store.Candidate{ID: c, Kind: store.BoxArt, Source: "launchbox", Title: "cover-" + c})
			g.Review = true
			return nil
		})
	}
	page := func() string { return do(h, "GET", "/games/"+id, nil).Body.String() }
	add("old")
	do(h, "POST", "/games/"+id+"/reviewed", nil)
	if strings.Contains(page(), ">New<") {
		t.Error("nothing is new once reviewed")
	}
	add("fresh")
	b := page()
	if !strings.Contains(b, "1 new choice below") || strings.Index(b, `alt="cover-fresh"`) > strings.Index(b, `alt="cover-old"`) {
		t.Errorf("the new choice should be counted and come first:\n%s", b)
	}
}

func TestViews(t *testing.T) {
	s, h := newServer(t)
	gs := s.St.Games()
	s.St.UpdateGame(gs[0].ID, func(g *store.Game) error { g.Review = true; return nil })
	s.St.UpdateGame(gs[1].ID, func(g *store.Game) error { g.Missing = true; return nil })
	page := func(to string) string { return do(h, "GET", to, nil).Body.String() }
	b := page("/?system=gb")
	for _, want := range []string{`All games <span class="count">2<`, `New choices <span class="badge">1<`, `Missing files <span class="count">1<`, `href="/?show=review&amp;system=gb"`} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q in:\n%s", want, b)
		}
	}
	if strings.Contains(b, "Several versions") {
		t.Error("an empty view should be left out")
	}
	if !strings.Contains(b, ">Scrape 2 games<") || !strings.Contains(b, ">Scrape ticked games<") {
		t.Error("the listed and the ticked games can both be scraped")
	}
	if strings.Contains(page("/?show=missing"), "scrape-all") {
		t.Error("missing games can't be scraped")
	}
	if b := page("/?show=versions"); !strings.Contains(b, `aria-current="true">Several versions <span class="count">0<`) {
		t.Error("the view in use should stay, even if empty")
	}
	if b := page("/?show=review"); !strings.Contains(b, `type="hidden" name="show" value="review"`) {
		t.Error("searching should stay in the same view")
	}
}

func TestKeepAllChoices(t *testing.T) {
	s, h := newServer(t)
	gs := s.St.Games()
	set := func(g *store.Game, kind string, pick, review bool) {
		s.St.UpdateGame(g.ID, func(g *store.Game) error {
			for _, c := range []string{"1", "2"} {
				g.AddCandidate(store.Candidate{ID: kind + c, Kind: kind, Source: "launchbox", Title: c})
			}
			if pick {
				g.Select(kind, kind+"1")
			}
			g.Review = review
			return nil
		})
	}
	set(gs[0], store.BoxArt, true, true)
	set(gs[0], store.Logo, false, true) // a logo is optional
	set(gs[1], store.BoxArt, true, true)
	set(gs[1], store.MetaKind, false, true)
	set(gs[2], store.BoxArt, true, false)
	page := func() string { return do(h, "GET", "/?show=review", nil).Body.String() }
	if b := page(); !strings.Contains(b, "Keep current choices for 1 game<") || !strings.Contains(b, "1 game that still needs") {
		t.Error("the list should offer to keep one game's choices:\n", b)
	}
	if strings.Contains(do(h, "GET", "/", nil).Body.String(), "keep-all") {
		t.Error("only the new choices list offers this")
	}
	keep := func(v url.Values) string {
		v.Set("do", "keep-all")
		v.Set("show", "review")
		v.Set("back", "/?show=review")
		u, _ := url.Parse(do(h, "POST", "/bulk", v).Header().Get("Location"))
		return u.Query().Get("ok")
	}
	if m := keep(url.Values{"system": {"snes"}}); !strings.Contains(m, "for 0 games.") {
		t.Error("games outside the filter were changed:", m)
	}
	if m := keep(url.Values{}); m != "Kept your current choices for 1 game. 1 game still needs a cover or details chosen." {
		t.Error(m)
	}
	a, _ := s.St.Game(gs[0].ID)
	b, _ := s.St.Game(gs[1].ID)
	c, _ := s.St.Game(gs[2].ID)
	if a.Review || a.Selected[store.BoxArt] != "boxart1" || len(a.Candidates) != 4 || len(a.History) != 1 {
		t.Errorf("keeping should only clear the mark: %+v", a)
	}
	if !b.Review || !b.Seen.IsZero() || !c.Seen.IsZero() {
		t.Error("undecided games and games without new choices should be left alone")
	}
	if b := page(); strings.Contains(b, "keep-all") || !strings.Contains(b, "Open this game to choose") {
		t.Error("only the undecided game should be left:\n", b)
	}
	s.St.UpdateGame(gs[1].ID, func(g *store.Game) error {
		g.Select(store.MetaKind, "meta1")
		g.Select(store.MetaKind, "")
		return nil
	})
	if b := page(); !strings.Contains(b, "keep-all") {
		t.Error("choosing no details is a choice")
	}
	keep(url.Values{})
	if b := page(); !strings.Contains(b, "No new choices to look at") {
		t.Error("the empty list should say so")
	}
}

func TestBySystem(t *testing.T) {
	ops := []export.Op{{System: "snes", GameID: "1", Game: "Z", Size: 1}, {System: "gb", GameID: "2", Game: "A", Size: 2},
		{System: "gb", GameID: "2", Game: "A", Size: 3}, {System: "gb", GameID: "3", Game: "A", Size: 4}, {System: "gb", Size: 5}}
	l, hidden := bySystem(ops, 3)
	if len(l) != 2 || l[0].Name != "Game Boy" || l[0].Count != 2 || l[0].Bytes != 14 || len(l[0].Games) != 2 || len(l[0].Games[0].Ops) != 2 || hidden != 1 {
		t.Fatalf("%+v, %d hidden", l[0], hidden)
	}
}

func TestTitlesAndScanMessages(t *testing.T) {
	for _, c := range [][3]string{
		{"Donkey Kong (World) (Rev 1) [!]", "Donkey Kong", "(World) (Rev 1) [!]"}, {"Tetris", "Tetris", ""},
		{"Game (A) & Watch", "Game (A) & Watch", ""}, {"(USA)", "(USA)", ""},
	} {
		if n, g := gameName(c[0]), gameTags(c[0]); n != c[1] || g != c[2] {
			t.Errorf("%q: %q, %q", c[0], n, g)
		}
	}
	if m := scanMessage(library.Report{Total: 21}); m != "21 games: no changes." {
		t.Error(m)
	}
	if m := scanMessage(library.Report{Total: 3, Added: 2, Missing: 1, Art: 1}); m != "3 games: 2 new. 1 game is missing. Artwork imported for 1 game." {
		t.Error(m)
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

func TestBuiltinThemes(t *testing.T) {
	s, h := newServer(t)
	page := do(h, "GET", "/settings", nil).Body.String()
	for _, want := range []string{`value="ps1.css"`, `value="ps2.css"`, `value="xbox.css"`, `value="wii.css"`} {
		if !strings.Contains(page, want) {
			t.Errorf("Settings doesn't offer %s", want)
		}
	}
	for _, name := range []string{"ps1.css", "ps2.css", "xbox.css", "wii.css"} {
		if w := do(h, "POST", "/settings", url.Values{"theme": {name}}); w.Code != http.StatusSeeOther {
			t.Fatalf("saving %s: got status %d", name, w.Code)
		}
		w := do(h, "GET", "/theme.css", nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "--bg:") || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
			t.Errorf("%s: status %d, type %q", name, w.Code, w.Header().Get("Content-Type"))
		}
	}
	// A file in the themes folder with the same name replaces the built-in one.
	os.WriteFile(s.St.ThemesDir()+"/ps1.css", []byte("/* mine */"), 0o644)
	if got := do(h, "GET", "/settings", nil).Body.String(); strings.Count(got, `value="ps1.css"`) != 1 {
		t.Errorf("ps1.css listed %d times, want once", strings.Count(got, `value="ps1.css"`))
	}
	do(h, "POST", "/settings", url.Values{"theme": {"ps1.css"}})
	if body := do(h, "GET", "/theme.css", nil).Body.String(); body != "/* mine */" {
		t.Errorf("user file didn't replace the built-in one: %q", body)
	}
}
