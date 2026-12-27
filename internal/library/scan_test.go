package library

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"romance/internal/config"
	"romance/internal/store"
)

func put(t testing.TB, p, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func open(t testing.TB, lib string) (*Library, *store.Store) {
	t.Helper()
	cfg, err := config.Load(t.TempDir(), lib)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, st), st
}

func scan(t testing.TB, l *Library) Report {
	t.Helper()
	r, err := l.Scan(context.Background(), func(int, int, string) {})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func byPath(st *store.Store) map[string]*store.Game {
	m := map[string]*store.Game{}
	for _, g := range st.Games() {
		m[g.Path] = g
	}
	return m
}

func TestDiscGames(t *testing.T) {
	lib := t.TempDir()
	ps := lib + "/Roms/Sony PlayStation (PS)/"
	put(t, ps+"Xeno/Xeno (Disc 1).cue", `FILE "Xeno (Disc 1).bin" BINARY`)
	put(t, ps+"Xeno/Xeno (Disc 2).cue", `FILE "XENO (disc 2).bin" BINARY`)
	put(t, ps+"Xeno/Xeno (Disc 1).bin", "1")
	put(t, ps+"Xeno/Xeno (Disc 2).bin", "2")
	put(t, ps+"Xeno/Xeno.m3u", "Xeno (Disc 1).cue\r\nXeno (Disc 2).cue\r\n")
	put(t, ps+"Xeno/Xeno (Disc 1).srm", "save")
	put(t, ps+"Broken/Broken.cue", `FILE "Nope.bin" BINARY`)
	put(t, ps+"Loose.cue", "\ufeffFILE Loose.bin BINARY")
	put(t, ps+"Loose.bin", "l")
	put(t, ps+"Two games/A.cue", `FILE "A.bin" BINARY`)
	put(t, ps+"Two games/A.bin", "a")
	put(t, ps+"Two games/B.cue", `FILE "B.bin" BINARY`)
	put(t, ps+"Two games/B.bin", "b")
	put(t, ps+"Single.chd", "c")
	put(t, lib+"/Roms/Sega Genesis (MD)/Sonic.bin", "a rom, not a disc")
	put(t, lib+"/Roms/Mystery/x.rom", "?")
	put(t, lib+"/Bios/PS/bios.bin", "b")
	l, st := open(t, lib)
	r := scan(t, l)
	g := byPath(st)
	p := "Sony PlayStation (PS)/"
	if len(g) != 7 {
		t.Fatalf("%d games: %v", len(g), g)
	}
	x := g[p+"Xeno"]
	if x == nil || x.Launch != p+"Xeno/Xeno.m3u" || len(x.Files) != 5 || kinds(x) != "case" {
		t.Fatalf("%+v", x)
	}
	if b := g[p+"Broken"]; kinds(b) != "missing" {
		t.Fatalf("%+v", b)
	}
	if o := g[p+"Loose.cue"]; o == nil || len(o.Files) != 2 {
		t.Fatalf("%+v", o)
	}
	if g[p+"Two games/A.cue"] == nil || g[p+"Two games/B.cue"] == nil || g["Sega Genesis (MD)/Sonic.bin"] == nil {
		t.Fatal(g)
	}
	if len(r.Unknown) != 1 || r.Unknown[0] != "Mystery" {
		t.Fatal(r.Unknown)
	}
}

func TestMegaDriveMD(t *testing.T) {
	lib := t.TempDir()
	put(t, lib+"/Sega Genesis (MD)/Sonic.md", "rom")
	put(t, lib+"/Sega Genesis (MD)/Hacks/Notes.md", "text")
	put(t, lib+"/Sega Genesis (MD)/README.md", "text")
	put(t, lib+"/gb/A.gb", "a")
	put(t, lib+"/gb/List.md", "text")
	l, st := open(t, lib)
	scan(t, l)
	g := byPath(st)
	if len(g) != 2 || g["Sega Genesis (MD)/Sonic.md"] == nil || g["gb/A.gb"] == nil {
		t.Fatal(g)
	}
}

func TestRenameKeepsChoices(t *testing.T) {
	lib := t.TempDir()
	put(t, lib+"/gb/Old.gb", "content")
	put(t, lib+"/gb/Stay.gb", "stay")
	l, st := open(t, lib)
	scan(t, l)
	id := byPath(st)["gb/Old.gb"].ID
	st.UpdateGame(id, func(g *store.Game) error { g.Select(store.BoxArt, "chosen"); return nil })
	os.Rename(lib+"/gb/Old.gb", lib+"/gb/New.gb")
	put(t, lib+"/gb/Old.gb2", "x")
	r := scan(t, l)
	n := byPath(st)["gb/New.gb"]
	if r.Renamed != 1 || n == nil || n.ID != id || n.Selected[store.BoxArt] != "chosen" {
		t.Fatalf("%+v %+v", r, n)
	}
	put(t, lib+"/gb/Old.gb", "a different game")
	scan(t, l)
	if g := byPath(st); g["gb/Old.gb"].ID == id || g["gb/New.gb"].ID != id {
		t.Fatal("IDs were mixed up")
	}
	os.Remove(lib + "/gb/New.gb")
	scan(t, l)
	if g, _ := st.Game(id); !g.Missing || g.Selected[store.BoxArt] != "chosen" {
		t.Fatal("a missing game must be kept")
	}
}

func TestEmptyLibraryChangesNothing(t *testing.T) {
	lib := t.TempDir()
	put(t, lib+"/gb/A.gb", "a")
	l, st := open(t, lib)
	scan(t, l)
	os.RemoveAll(lib + "/gb")
	if _, err := l.Scan(context.Background(), func(int, int, string) {}); err == nil {
		t.Fatal("expected an error")
	}
	if st.Games()[0].Missing {
		t.Fatal("marked as missing")
	}
}

func TestLargeLibrary(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	for _, n := range []int{200, 25000} {
		lib := t.TempDir()
		for i := range n {
			d := []string{"gb", "gba", "snes", "nes"}[i%4]
			if i < 4 {
				os.MkdirAll(lib+"/"+d, 0o755)
			}
			if err := os.WriteFile(fmt.Sprintf("%s/%s/Game %05d (USA).rom", lib, d, i), fmt.Append(nil, "rom", i), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		l, st := open(t, lib)
		t0 := time.Now()
		if r := scan(t, l); r.Added != n {
			t.Fatalf("%+v", r)
		}
		t1 := time.Now()
		if r := scan(t, l); r.Added+r.Changed+r.Renamed+r.Missing != 0 || r.Total != n {
			t.Fatalf("%+v", r)
		}
		t2 := time.Now()
		re, err := store.Open(filepath.Dir(st.ArtDir()))
		if err != nil || len(re.Games()) != n {
			t.Fatal(err, len(re.Games()))
		}
		t.Logf("%d games: first scan %v, rescan %v, startup %v", n, t1.Sub(t0), t2.Sub(t1), time.Since(t2))
	}
}

func TestLooseGameFiles(t *testing.T) {
	lib := t.TempDir()
	put(t, lib+"/dos/Doom.zip", "d")
	put(t, lib+"/dos/setup.exe", "s")
	put(t, lib+"/dos/readme.txt", "r")
	put(t, lib+"/dos/Quake/quake.exe", "q")
	put(t, lib+"/dos/Quake/id1/pak0.bin", "p")
	put(t, lib+"/dos/Shooters/Heretic.zip", "h")
	put(t, lib+"/dos/Myst/Myst.cue", `FILE "Myst.bin" BINARY`)
	put(t, lib+"/dos/Myst/Myst.bin", "m")
	put(t, lib+"/wiiu/Zelda.wua", "z")
	put(t, lib+"/wiiu/Mario/code/game.rpx", "m")
	put(t, lib+"/wiiu/Mario/content/a.pack", "m")
	put(t, lib+"/ps2/Ico.iso", "i")
	l, st := open(t, lib)
	r := scan(t, l)
	g := byPath(st)
	for _, p := range []string{"dos/Doom.zip", "dos/Shooters/Heretic.zip", "dos/Myst", "wiiu/Zelda.wua", "ps2/Ico.iso"} {
		if g[p] == nil {
			t.Error("missing", p)
		}
	}
	if len(g) != 5 {
		t.Errorf("%d games: %v", len(g), g)
	}
	if m := g["dos/Myst"]; m != nil && len(m.Files) != 2 {
		t.Errorf("%+v", m)
	}
	said := strings.Join(r.Problems, "\n")
	if len(r.Problems) != 3 || !strings.Contains(said, "dos/setup.exe") || !strings.Contains(said, "dos/Quake") || !strings.Contains(said, "wiiu/Mario") {
		t.Error(r.Problems)
	}
}

func TestImportsManuals(t *testing.T) {
	lib := t.TempDir()
	put(t, lib+"/gb/Tetris.gb", "tetris")
	put(t, lib+"/downloaded_media/gb/manuals/Tetris.pdf", "%PDF-1.4")
	l, st := open(t, lib)
	scan(t, l)
	g := byPath(st)["gb/Tetris.gb"]
	if g == nil {
		t.Fatal("no game")
	}
	if c := g.Pick(store.Manual); c == nil || c.Source != "library" {
		t.Fatalf("%+v", g.Candidates)
	}
}
