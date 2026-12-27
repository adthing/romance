package web

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"romance/internal/cleanup"
	"romance/internal/jobs"
	"romance/internal/store"
)

var tokenField = regexp.MustCompile(`name="token" value="([0-9a-f]+)"`)

func confirmed(t *testing.T, page string) url.Values {
	t.Helper()
	m := tokenField.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no token in", page)
	}
	return url.Values{"token": {m[1]}, "confirm": {"1"}}
}

func tree(t *testing.T, dir string) (out []string) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	return
}

func TestDeleteMissing(t *testing.T) {
	s, h := newServer(t)
	const at = "/settings/delete/missing"
	if b := do(h, "GET", at, nil).Body.String(); !strings.Contains(b, "Nothing to delete") {
		t.Error("nothing is missing yet:", b)
	}
	games := map[string]*store.Game{}
	for _, g := range s.St.Games() {
		games[g.Title()] = g
		store.WriteFile(filepath.Join(s.St.ArtDir(), g.ID[:2], g.ID, "x.png"), []byte("image"))
	}
	a, b := games["A"], games["B"]
	set, _ := s.St.UpdateSet("", func(c *store.Set) error {
		c.Name, c.Games, c.Excluded = "Mine", []string{a.ID, b.ID}, []string{a.ID}
		return nil
	})
	scan := func() {
		if _, err := s.Lib.Scan(context.Background(), func(int, int, string) {}); err != nil {
			t.Fatal(err)
		}
	}
	rom := s.Lib.Abs(a.Path)
	os.Remove(rom)
	scan()
	before := tree(t, s.Cfg.DataDir)

	page := do(h, "GET", at, nil).Body.String()
	if !strings.Contains(page, a.Path) || strings.Contains(page, b.Path) || !strings.Contains(page, "1 image, in “Mine”") {
		t.Error("preview:", page)
	}
	form := confirmed(t, page)
	refused := func(why string, f url.Values) {
		t.Helper()
		if l := do(h, "POST", at, f).Header().Get("Location"); !strings.Contains(l, "error=") || !slices.Equal(before, tree(t, s.Cfg.DataDir)) {
			t.Errorf("%s: %s", why, l)
		}
	}
	refused("not confirmed", url.Values{"token": form["token"]})
	refused("another list", url.Values{"token": {"0"}, "confirm": {"1"}})
	id, _ := s.Jobs.Start("x", "X", func(ctx context.Context, _ jobs.Handle) error { <-ctx.Done(); return ctx.Err() })
	refused("a job is running", form)
	s.Jobs.Cancel(id)
	for s.Jobs.List()[0].Active() {
		time.Sleep(time.Millisecond)
	}
	os.WriteFile(rom, []byte("A"), 0o644)
	refused("the file came back", form)
	os.Remove(rom)
	root := s.Lib.Root()
	os.Rename(root, root+"-away")
	refused("the library is gone", form)
	os.Rename(root+"-away", root)

	if l := do(h, "POST", at, form).Header().Get("Location"); !strings.Contains(l, "ok=Deleted+romance%27s+data+for+1+missing+game") {
		t.Fatal(l)
	}
	want := slices.DeleteFunc(before, func(p string) bool { return strings.Contains(p, a.ID) })
	if got := tree(t, s.Cfg.DataDir); !slices.Equal(got, want) {
		t.Errorf("left:\n%v\nwant:\n%v", got, want)
	}
	again, err := store.Open(s.Cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []*store.Store{s.St, again} {
		c, _ := st.Set(set.ID)
		if _, ok := st.Game(a.ID); ok || len(st.Games()) != 2 || !slices.Equal(c.Games, []string{b.ID}) || len(c.Excluded) != 0 {
			t.Errorf("after deleting: %d games, set %+v", len(st.Games()), c)
		}
	}
	if n, err := s.St.DeleteMissing([]string{b.ID}); n != 0 || err != nil || len(s.St.Games()) != 2 {
		t.Error("deleted a game that isn't missing", n, err)
	}
}

func TestMissingFolderWarns(t *testing.T) {
	s, h := newServer(t)
	other := filepath.Join(s.Cfg.Library, "nes")
	os.Mkdir(other, 0o755)
	os.WriteFile(other+"/N.nes", []byte("N"), 0o644)
	scan := func() { s.Lib.Scan(context.Background(), func(int, int, string) {}) }
	scan()
	os.RemoveAll(other)
	scan()
	if b := do(h, "GET", "/settings/delete/missing", nil).Body.String(); !strings.Contains(b, "Every game in “nes” is missing") {
		t.Error(b)
	}
}

func TestDeleteCache(t *testing.T) {
	s, h := newServer(t)
	store.WriteFile(filepath.Join(s.Cfg.DataDir, "cache", "libretro", "GB.json"), []byte("{}"))
	const at = "/settings/delete/cache"
	page := do(h, "GET", at, nil).Body.String()
	if !strings.Contains(page, "libretro artwork lists") || !strings.Contains(page, "1 file, 2 B") {
		t.Error(page)
	}
	if l := do(h, "POST", at, confirmed(t, page)).Header().Get("Location"); !strings.Contains(l, "ok=") {
		t.Fatal(l)
	}
	if _, err := os.Stat(filepath.Join(s.Cfg.DataDir, "cache")); !os.IsNotExist(err) {
		t.Error("the cache is still there", err)
	}
	if len(s.St.Games()) != 3 {
		t.Error("games were deleted too")
	}
}

func TestDeleteEverything(t *testing.T) {
	s, h := newServer(t)
	reset := make(chan bool, 1)
	s.Reset = func() { reset <- true }
	dir := s.Cfg.DataDir
	os.WriteFile(filepath.Join(dir, "diary.txt"), []byte("mine"), 0o600)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "my.css"), []byte("x"), 0o600)
	os.RemoveAll(s.St.ThemesDir())
	linked := os.Symlink(outside, s.St.ThemesDir()) == nil
	roms := tree(t, s.Cfg.Library)

	const at = "/settings/delete/everything"
	page := do(h, "GET", at, nil).Body.String()
	if !strings.Contains(page, "config.toml") || !strings.Contains(page, "diary.txt") || strings.Contains(page, "SECRET") || linked && !strings.Contains(page, "Only the link") {
		t.Error("preview:", page)
	}
	do(h, "POST", at, url.Values{"token": confirmed(t, page)["token"]})
	select {
	case <-reset:
		t.Fatal("not confirmed")
	case <-time.After(1200 * time.Millisecond):
	}
	if b := do(h, "POST", at, confirmed(t, page)).Body.String(); !strings.Contains(b, "starting again") || !strings.Contains(b, `http-equiv="refresh"`) {
		t.Error(b)
	}
	select {
	case <-reset:
	case <-time.After(5 * time.Second):
		t.Fatal("didn't start again")
	}

	if p := cleanup.DeleteEverything(dir); p != nil {
		t.Error(p)
	}
	if got := tree(t, dir); !slices.Equal(got, []string{"diary.txt"}) {
		t.Error("left:", got)
	}
	if len(tree(t, outside)) != 1 || !slices.Equal(roms, tree(t, s.Cfg.Library)) {
		t.Error("deleted something outside the data folder")
	}
}

func TestDeleteUnknown(t *testing.T) {
	_, h := newServer(t)
	for _, m := range []string{"GET", "POST"} {
		if w := do(h, m, "/settings/delete/roms", url.Values{"confirm": {"1"}}); !strings.HasPrefix(w.Header().Get("Location"), "/settings?error=") {
			t.Error(m, w.Code, w.Header())
		}
	}
}
