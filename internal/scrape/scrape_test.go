package scrape

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"romance/internal/config"
	"romance/internal/jobs"
	"romance/internal/romname"
	"romance/internal/store"
)

func TestNormalize(t *testing.T) {
	for a, b := range map[string]string{
		"Castlevania 2 - Simon's Quest (U)":      "Castlevania II - Simon's Quest (USA)",
		"The Legend of Zelda - Link's Awakening": "Legend of Zelda, The - Link's Awakening (USA, Europe)",
		"1266 - Double Dragon Advance (U)":       "Double Dragon Advance (USA)",
		"Megaman Battle Network 3 Blue (U)":      "Mega Man Battle Network 3 Blue (USA)",
		"Game & Watch Gallery":                   "Game _ Watch Gallery (USA)",
		"Sonic and Knuckles (W) [!]":             "Sonic & Knuckles (World)",
		"Pokemon Red Version":                    "Pokémon - Red Version (USA, Europe)",
		"Wario Land - Super Mario Land 3":        "Wario Land - Super Mario Land 3 (World)",
		"Phantasy Star II (USA, Europe) (Rev A)": "Phantasy Star 2",
	} {
		if romname.Normalize(a) != romname.Normalize(b) {
			t.Errorf("%q=%q, %q=%q", a, romname.Normalize(a), b, romname.Normalize(b))
		}
	}
	for a, b := range map[string]string{"Mega Man X (U)": "Mega Man (U)", "Street Fighter": "Street Fighter II", "Final Fantasy V": "Final Fantasy VI"} {
		if romname.Normalize(a) == romname.Normalize(b) {
			t.Errorf("%q and %q should differ", a, b)
		}
	}
	for n, want := range map[string]string{"X (U) [!]": "us", "X (UE)": "us,eu", "X (USA, Europe) (En,Fr)": "us,eu", "X (JU) (REV 01)": "jp,us", "X (M6)": ""} {
		got := romname.Regions(n)
		slices.Sort(got)
		w := strings.Split(want, ",")
		slices.Sort(w)
		if strings.Join(got, ",") != strings.Join(w, ",") && !(want == "" && len(got) == 0) {
			t.Errorf("%q: %v", n, got)
		}
	}
}

func pic() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4)))
	return b.Bytes()
}

type world struct {
	m   *Manager
	st  *store.Store
	dir string
}

func newWorld(t *testing.T, games ...*store.Game) *world {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	roms := t.TempDir()
	for _, g := range games {
		os.MkdirAll(filepath.Dir(filepath.Join(roms, g.Path)), 0o755)
		os.WriteFile(filepath.Join(roms, g.Path), []byte("hello"), 0o644)
		g.Launch, g.Files = g.Path, []store.File{{Path: g.Path, Size: 5}}
		st.PutGame(g)
	}
	m := New(&config.Config{DataDir: dir}, st, func(p string) string { return filepath.Join(roms, p) })
	return &world{m, st, dir}
}

func game(id, sys, path string) *store.Game {
	return &store.Game{ID: id, System: sys, Folder: sys, Path: sys + "/" + path}
}

func (w *world) get(id string) *store.Game { g, _ := w.st.Game(id); return g }

func serve(t *testing.T, h http.HandlerFunc) string {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL + "/"
}

func fast(c *client) *client { c.gap = 0; return c }

func (w *world) libretro(t *testing.T, files string, calls *int) *libretro {
	l := newLibretro(w.dir)
	u := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/git/trees/"):
			*calls++
			var e []string
			for f := range strings.SplitSeq(files, "|") {
				e = append(e, fmt.Sprintf(`{"path":%q,"sha":"x"}`, f))
			}
			fmt.Fprintf(rw, `{"tree":[%s],"truncated":false}`, strings.Join(e, ","))
		case strings.HasSuffix(r.URL.Path, "Linked (USA).png"):
			fmt.Fprint(rw, "Real (USA).png")
		default:
			rw.Write(pic())
		}
	})
	l.api, l.raw = u, u
	fast(l.list)
	fast(l.images)
	return l
}

func TestLibretro(t *testing.T) {
	w := newWorld(t, game("aa01", "gb", "Tetris (U).gb"), game("aa02", "gb", "Linked.gb"), game("aa03", "gbc", "Tetris.gb"), game("aa04", "gb", "Nothing.gb"))
	calls := 0
	l := w.libretro(t, "Named_Boxarts/Tetris (Japan).png|Named_Boxarts/Tetris (USA).png|Named_Snaps/Tetris (World).png|Named_Boxarts/Linked (USA).png", &calls)
	ctx := context.Background()
	if n, err := w.m.Run(ctx, l, "aa01", ""); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	g := w.get("aa01")
	if g.Pick(store.BoxArt) != nil {
		t.Error("an uncertain match was chosen")
	}
	if p := g.Pick(store.Screenshot); p == nil || p.File == "" {
		t.Error("a certain match wasn't chosen")
	}
	if g.Candidates[0].Title != "Tetris (USA)" || !g.Review {
		t.Errorf("%+v", g.Candidates)
	}
	// A linked image is followed, and a lone match is used.
	if _, err := w.m.Run(ctx, l, "aa02", ""); err != nil || w.get("aa02").Pick(store.BoxArt) == nil {
		t.Fatal(err)
	}
	// A .gb file in the Game Boy Color folder.
	if n, err := w.m.Run(ctx, l, "aa03", ""); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := w.m.Run(ctx, l, "aa04", ""); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if lk, ok := w.get("aa04").Lookups["libretro"]; !ok || lk.Found {
		t.Error("the miss wasn't remembered")
	}
	if n, _ := w.m.Run(ctx, l, "aa04", "tetr jap"); n != 1 {
		t.Error("manual search found", n)
	}
	if calls != 1 {
		t.Errorf("asked for the file list %d times", calls)
	}
}

func TestChoicesAreKept(t *testing.T) {
	w := newWorld(t, game("bb01", "gb", "A.gb"))
	if err := w.m.Upload("bb01", store.BoxArt, "a.png", pic()); err != nil {
		t.Fatal(err)
	}
	first := w.get("bb01").Selected[store.BoxArt]
	calls := 0
	l := w.libretro(t, "Named_Boxarts/A (USA).png", &calls)
	w.m.scrapers = []Scraper{l}
	if _, err := w.m.Run(context.Background(), l, "bb01", ""); err != nil {
		t.Fatal(err)
	}
	g := w.get("bb01")
	if g.Selected[store.BoxArt] != first || len(g.Candidates) != 2 || !g.Review {
		t.Fatalf("%+v", g)
	}
	c, err := w.m.Ensure(context.Background(), "bb01", g.Candidates[1].ID)
	if err != nil || c.File == "" {
		t.Fatal(c, err)
	}
	if err := w.m.Upload("bb01", store.BoxArt, "x", []byte("<svg/>")); err == nil {
		t.Error("accepted something that isn't an image")
	}
}

func TestBatchResumesAndRemembers(t *testing.T) {
	var gs []*store.Game
	var ids []string
	for i := range 5 {
		id := fmt.Sprintf("cc%02d", i)
		ids = append(ids, id)
		gs = append(gs, game(id, "gb", fmt.Sprintf("G%d.gb", i)))
	}
	w := newWorld(t, gs...)
	f := &fake{}
	w.m.scrapers = []Scraper{f}
	wait := func(j *jobs.Manager) jobs.Status {
		for {
			if s := j.List()[0]; !s.Active() {
				return s
			}
			time.Sleep(time.Millisecond)
		}
	}
	// Stop romance halfway.
	j := jobs.New()
	f.hook = func(n int) {
		if n == 3 {
			go j.Shutdown()
			time.Sleep(50 * time.Millisecond)
		}
	}
	w.m.StartBatch(j, []string{"fake"}, ids, false, false)
	wait(j)
	if files, _ := filepath.Glob(w.dir + "/batches/*.json"); len(files) != 1 {
		t.Fatal("the batch wasn't kept")
	}
	f.hook = nil
	j = jobs.New()
	w.m.Resume(j)
	wait(j)
	j.Shutdown()
	if files, _ := filepath.Glob(w.dir + "/batches/*.json"); len(files) != 0 {
		t.Error("a finished batch was kept")
	}
	for _, id := range ids {
		if _, ok := w.get(id).Lookups["fake"]; !ok {
			t.Error("not asked:", id)
		}
	}
	before := f.n
	j = jobs.New()
	w.m.StartBatch(j, []string{"fake"}, ids, false, false)
	wait(j)
	if f.n != before {
		t.Error("asked again")
	}
	w.m.StartBatch(j, []string{"fake"}, ids, true, false)
	wait(j)
	if f.n != before+5 {
		t.Error("refresh didn't ask again")
	}
	f.err = stopf("quota")
	n := f.n
	w.m.StartBatch(j, []string{"fake"}, ids, true, false)
	if s := wait(j); s.State != jobs.Failed || f.n != n+1 {
		t.Errorf("should stop after the quota is used up: %+v, %d calls", s, f.n-n)
	}
}

type fake struct {
	n    int
	hook func(int)
	err  error
}

func (f *fake) ID() string    { return "fake" }
func (f *fake) Name() string  { return "Fake" }
func (f *fake) Ready() string { return "" }
func (f *fake) Search(ctx context.Context, q Query) (Result, error) {
	f.n++
	if f.hook != nil {
		f.hook(f.n)
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	return Result{}, f.err
}
func (f *fake) Image(context.Context, store.Candidate) ([]byte, error) { return pic(), nil }

func TestIGDB(t *testing.T) {
	w := newWorld(t, game("dd01", "gb", "Tetris (World).gb"))
	logins := 0
	u := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			logins++
			fmt.Fprintf(rw, `{"access_token":"tok%d","expires_in":5000}`, logins)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/img/") {
			rw.Write(pic())
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok2" { // the first token expired early
			rw.WriteHeader(401)
			return
		}
		b := new(bytes.Buffer)
		b.ReadFrom(r.Body)
		if s := b.String(); !strings.Contains(s, `search "Tetris"`) || !strings.Contains(s, "platforms = (33)") {
			t.Error(s)
		}
		fmt.Fprint(rw, `[{"id":2,"name":"Tetris 2"},{"id":1,"name":"Tetris","summary":"Blocks","first_release_date":612921600,"rating":88.5,
		"cover":{"id":5,"image_id":"co1"},"genres":[{"name":"Puzzle"}],"involved_companies":[{"company":{"name":"Nintendo"},"developer":true,"publisher":true}],
		"game_localizations":[{"name":"テトリス","cover":{"image_id":"co2"},"region":{"name":"Japan"}}]}]`)
	})
	i := newIGDB(config.IGDB{ClientID: "id", ClientSecret: "secret"})
	i.auth, i.api, i.imageHost = u+"token", u+"games", u+"img/"
	fast(i.c)
	fast(i.images)
	if n, err := w.m.Run(context.Background(), i, "dd01", ""); n != 4 || err != nil {
		t.Fatal(n, err)
	}
	g := w.get("dd01")
	m := g.Pick(store.MetaKind)
	if m == nil || m.Meta.Released != "1989-06-04" || m.Meta.Developer != "Nintendo" || g.Title() != "Tetris" || g.Pick(store.BoxArt) == nil {
		t.Fatalf("%+v", m)
	}
}

func TestScreenScraper(t *testing.T) {
	w := newWorld(t, game("ee01", "gb", "Tetris (U).gb"), game("ee02", "gb", "Unknown.gb"))
	var base string
	base = serve(t, func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("devid") != "DEV" || q.Get("devpassword") != "DEVPASS" || q.Get("sspassword") != "USERPASS" {
			t.Error("credentials weren't sent to", r.URL.Path)
		}
		switch {
		case r.URL.Path == "/media.php":
			rw.Write(pic())
		case q.Get("romnom") == "Unknown.gb":
			rw.WriteHeader(404)
			fmt.Fprint(rw, "Erreur : Rom non trouvée !")
		default:
			if q.Get("md5") != "5d41402abc4b2a76b9719d911017c592" || q.Get("crc") != "3610A686" || q.Get("systemeid") != "9" {
				t.Error(q)
			}
			media := func(kind, region string) string {
				return fmt.Sprintf(`{"type":%q,"region":%q,"url":"%smedia.php?devid=DEV&devpassword=DEVPASS&ssid=USER&sspassword=USERPASS&media=%s(%s)"}`, kind, region, base, kind, region)
			}
			fmt.Fprintf(rw, `{"response":{"jeu":{"id":"77","noms":[{"region":"us","text":"Tetris"}],"synopsis":[{"langue":"fr","text":"Blocs"},{"langue":"en","text":"Blocks"}],
			"dates":[{"region":"us","text":"1989-08-01"}],"editeur":{"id":"1","text":"Nintendo"},"joueurs":{"text":"1-2"},"note":{"text":"16"},
			"rom":{"rommd5":"5D41402ABC4B2A76B9719D911017C592"},"medias":[%s,%s,%s,%s]}}}`, media("box-2D", "jp"), media("box-2D", "us"), media("ss", ""), media("video", ""))
		}
	})
	s := newScreenScraper(config.ScreenScraper{DevID: "DEV", DevPassword: "DEVPASS", User: "USER", Password: "USERPASS"})
	s.api = base
	fast(s.c)
	if n, err := w.m.Run(context.Background(), s, "ee01", ""); n != 4 || err != nil {
		t.Fatal(n, err)
	}
	g := w.get("ee01")
	if b := g.Pick(store.BoxArt); b == nil || b.Region != "us" {
		t.Fatalf("%+v", b)
	}
	if m := g.Pick(store.MetaKind).Meta; m.Description != "Blocks" || m.Rating != .8 || m.Publisher != "Nintendo" {
		t.Fatalf("%+v", m)
	}
	if n, err := w.m.Run(context.Background(), s, "ee02", ""); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	// Nothing saved may contain a credential.
	filepath.Walk(w.dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			for _, secret := range []string{"DEVPASS", "USERPASS", "devid"} {
				if bytes.Contains(b, []byte(secret)) {
					t.Errorf("%s contains %s", p, secret)
				}
			}
		}
		return nil
	})
	if _, err := s.Image(context.Background(), store.Candidate{URL: "https://evil.example/x"}); err == nil {
		t.Error("would send credentials to another site")
	}
	s.api = "http://127.0.0.1:1/"
	if _, err := s.Search(context.Background(), w.m.query(g, "")); err == nil || strings.Contains(err.Error(), "DEV") {
		t.Errorf("error leaks credentials: %v", err)
	}
	if !errors.Is(stopf("x"), ErrStop) {
		t.Error("stopf")
	}
}

func TestScreenScraperRejected(t *testing.T) {
	w := newWorld(t, game("ee01", "gb", "Tetris (U).gb"))
	var body string
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(403)
		fmt.Fprint(rw, body)
	})
	s := newScreenScraper(config.ScreenScraper{DevID: "DEV", DevPassword: "DEVPASS", User: "USER", Password: "USERPASS"})
	s.api = base
	fast(s.c)
	for _, c := range []struct{ body, want string }{
		{"Erreur de login : Vérifier vos identifiants développeur !  ", "rejected the developer credentials"},
		{"Erreur de login : V\xe9rifier vos identifiants d\xe9veloppeur !", "rejected the developer credentials"},
		{"Erreur de login : Vérifier les identifiants utilisateurs !", "rejected your account"},
		{"<html>Forbidden DEVPASS</html>", "refused access"},
	} {
		body = c.body
		_, search := s.Search(context.Background(), w.m.query(w.get("ee01"), ""))
		_, image := s.Image(context.Background(), store.Candidate{URL: base + "media.php"})
		for _, err := range []error{search, image} {
			if !errors.Is(err, ErrStop) || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "DEVPASS") {
				t.Errorf("%q: %v", c.body, err)
			}
		}
	}
}

func TestManuals(t *testing.T) {
	w := newWorld(t, game("ee01", "gb", "Tetris (U).gb"), game("ee02", "gb", "Unknown.gb"))
	asked, files, body := 0, 0, "%PDF-1.4 manual"
	var base string
	base = serve(t, func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/manual.php":
			if r.URL.Query().Get("devpassword") != "DEVPASS" {
				t.Error("credentials weren't sent")
			}
			files++
			fmt.Fprint(rw, body)
		case r.URL.Query().Get("romnom") == "Unknown.gb":
			asked++
			rw.WriteHeader(404)
		default:
			asked++
			media := func(region string) string {
				return fmt.Sprintf(`{"type":"manuel","region":%q,"url":"%smanual.php?devid=DEV&devpassword=DEVPASS&media=manuel(%s)"}`, region, base, region)
			}
			fmt.Fprintf(rw, `{"response":{"jeu":{"id":"77","noms":[{"region":"us","text":"Tetris"}],"medias":[%s,%s]}}}`, media("eu"), media("us"))
		}
	})
	s := newScreenScraper(config.ScreenScraper{DevID: "DEV", DevPassword: "DEVPASS"})
	s.api = base
	fast(s.c)
	w.m.scrapers = []Scraper{s, &fake{}}
	batch := func(manuals bool) jobs.Status {
		t.Helper()
		j := jobs.New()
		defer j.Shutdown()
		if err := w.m.StartBatch(j, []string{"screenscraper"}, []string{"ee01", "ee02"}, false, manuals); err != nil {
			t.Fatal(err)
		}
		for {
			if x := j.List()[0]; !x.Active() {
				return x
			}
			time.Sleep(time.Millisecond)
		}
	}
	// Without the choice, manuals are only listed.
	batch(false)
	g := w.get("ee01")
	if asked != 2 || files != 0 || g.Pick(store.Manual) != nil || g.Review || len(g.Candidates) != 3 {
		t.Fatalf("%d asked, %d files, %+v", asked, files, g)
	}
	// A page instead of a PDF is a problem, and is tried again next time.
	body = "NOMEDIA"
	if x := batch(true); len(x.Problems) != 1 || !strings.Contains(x.Problems[0], "didn't send a PDF") || w.get("ee01").Pick(store.Manual) != nil {
		t.Fatalf("%+v", x)
	}
	// The recent answer didn't cover manuals, so the game is asked again. The unknown one isn't.
	body = "%PDF-1.4 manual"
	batch(true)
	c := w.get("ee01").Pick(store.Manual)
	if asked != 4 || files != 2 || c == nil || c.Region != "us" || !strings.HasSuffix(c.File, ".pdf") || strings.Contains(c.URL, "DEV") {
		t.Fatalf("%d asked, %d files, %+v", asked, files, c)
	}
	batch(true)
	if asked != 4 || files != 2 {
		t.Error("asked again:", asked, files)
	}
	// A choice is kept, even if it is none.
	w.st.UpdateGame("ee01", func(g *store.Game) error { g.Select(store.Manual, ""); return nil })
	w.m.run(context.Background(), s, "ee01", "", true)
	if files != 2 || w.get("ee01").Selected[store.Manual] != "" {
		t.Error("a choice was replaced")
	}
	if err := w.m.StartBatch(jobs.New(), []string{"fake"}, []string{"ee01"}, false, true); err == nil {
		t.Error("manuals need ScreenScraper")
	}
	if err := w.m.Upload("ee01", store.Manual, "x.pdf", pic()); err == nil {
		t.Error("an image was accepted as a manual")
	}
	if err := w.m.Upload("ee01", store.BoxArt, "x.png", []byte("%PDF-1.4")); err == nil {
		t.Error("a PDF was accepted as an image")
	}
}
