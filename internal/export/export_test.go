package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"romance/internal/config"
	"romance/internal/jobs"
	"romance/internal/library"
	"romance/internal/scrape"
	"romance/internal/store"
)

type env struct {
	t         *testing.T
	lib, card string
	cfg       *config.Config
	st        *store.Store
	l         *library.Library
	ex        *Exporter
	sc        *scrape.Manager
	dev       string
}

func put(t *testing.T, p, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pic(w, h int, jpg bool) string {
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if jpg {
		jpeg.Encode(&b, img, nil)
	} else {
		png.Encode(&b, img)
	}
	return b.String()
}

func setup(t *testing.T, preset string, systems ...string) *env {
	t.Helper()
	e := &env{t: t, lib: t.TempDir(), card: t.TempDir()}
	r := e.lib + "/Roms/"
	put(t, r+"Game Boy (GB)/Tetris (World).gb", "tetris")
	put(t, r+"Game Boy (GB)/.media/Tetris (World).png", pic(400, 200, false))
	put(t, r+"Game Boy (GB)/Hacks/Mario.gb", "mario hack")
	put(t, r+"Sony PlayStation (PS)/Gran Tursimo/Gran Turismo.cue", `FILE "Gran Turismo.bin" BINARY`)
	put(t, r+"Sony PlayStation (PS)/Gran Tursimo/Gran Turismo.bin", "disc")
	put(t, r+"Sony PlayStation (PS)/.media/Gran Tursimo.png", pic(30, 30, false))
	var err error
	if e.cfg, err = config.Load(t.TempDir(), e.lib); err != nil {
		t.Fatal(err)
	}
	if e.st, err = store.Open(e.cfg.DataDir); err != nil {
		t.Fatal(err)
	}
	e.l = library.New(e.cfg, e.st)
	e.ex = &Exporter{Cfg: e.cfg, St: e.st, Abs: e.l.Abs}
	e.sc = scrape.New(e.cfg, e.st, e.l.Abs)
	e.scan()
	c, _ := e.st.UpdateSet("", func(c *store.Set) error { c.Name, c.Systems = "All", systems; return nil })
	d, err := e.st.UpdateDevice("", func(d *store.Device) error {
		d.Name, d.Path, d.Preset, d.Sets = "Test", e.card, preset, []string{c.ID}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	e.dev = d.ID
	return e
}

func (e *env) scan() {
	e.t.Helper()
	if _, err := e.l.Scan(context.Background(), func(int, int, string) {}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) device() *store.Device { d, _ := e.st.Device(e.dev); return d }

func (e *env) systems(ids ...string) {
	e.st.UpdateSet(e.device().Sets[0], func(c *store.Set) error { c.Systems = ids; return nil })
}

func (e *env) plan() *Plan {
	e.t.Helper()
	p, err := e.ex.Plan(e.device())
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) export() *Plan {
	e.t.Helper()
	if e.device().CardID == "" {
		if err := Setup(e.cfg, e.st, e.dev); err != nil {
			e.t.Fatal(err)
		}
	}
	p := e.plan()
	j := jobs.New()
	id, _ := j.Start("x", "x", func(ctx context.Context, h jobs.Handle) error { return e.ex.Apply(ctx, e.device(), p.Token, h) })
	for {
		if s, _ := j.Get(id); !s.Active() {
			if s.State != jobs.Done {
				e.t.Fatalf("export %s: %s %v", s.State, s.Message, s.Problems)
			}
			return p
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		if err == nil && !d.IsDir() && !strings.HasPrefix(rel, ".romance") {
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	slices.Sort(out)
	return out
}

func (e *env) wantTree(want ...string) {
	e.t.Helper()
	slices.Sort(want)
	if got := tree(e.t, e.card); !slices.Equal(got, want) {
		e.t.Fatalf("card holds:\n %s\nwant:\n %s", strings.Join(got, "\n "), strings.Join(want, "\n "))
	}
}

func (e *env) read(p string) string {
	b, err := os.ReadFile(filepath.Join(e.card, p))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func TestNextUI(t *testing.T) {
	e := setup(t, "nextui", "gb", "psx")
	before := snapshot(t, e.lib)
	e.export()
	e.wantTree(
		"Roms/Game Boy (GB)/Tetris (World).gb", "Roms/Game Boy (GB)/.media/Tetris (World).png", "Roms/Game Boy (GB)/Hacks/Mario.gb",
		"Roms/Sony PlayStation (PS)/Gran Tursimo/Gran Turismo.cue", "Roms/Sony PlayStation (PS)/Gran Tursimo/Gran Turismo.bin",
		"Roms/Sony PlayStation (PS)/.media/Gran Tursimo.png")
	if p := e.plan(); p.Changes() != 0 || len(p.Of(Conflict)) != 0 {
		t.Fatalf("a second export should have nothing to do: %+v", p.Ops)
	}
	wantUnmodified(t, e.lib, before)
}

// snapshot describes every file and folder in dir, one per line.
func snapshot(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Not d.Info: on Windows it comes from the folder's listing, which can be out of date.
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		var c []byte
		if !d.IsDir() {
			if c, err = os.ReadFile(p); err != nil {
				return err
			}
		}
		out = append(out, fmt.Sprintf("%s %d %s %s %x", p, fi.Size(), fi.ModTime(), fi.Mode(), sha256.Sum256(c)))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantUnmodified(t *testing.T, dir string, before []string) {
	t.Helper()
	after := snapshot(t, dir)
	for _, l := range before {
		if !slices.Contains(after, l) {
			t.Errorf("the library was modified, before: %s", l)
		}
	}
	for _, l := range after {
		if !slices.Contains(before, l) {
			t.Errorf("the library was modified, after: %s", l)
		}
	}
}

func TestMinUIResizes(t *testing.T) {
	e := setup(t, "minui", "gb")
	e.export()
	c, _, err := image.DecodeConfig(strings.NewReader(e.read("Roms/Game Boy (GB)/.res/Tetris (World).gb.png")))
	if err != nil || c.Width != 300 || c.Height != 150 {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestOnlyRemovesItsOwnUnchangedFiles(t *testing.T) {
	e := setup(t, "nextui", "gb", "psx")
	put(t, e.card+"/Saves/GB/Tetris (World).gb.sav", "save")
	put(t, e.card+"/Roms/Game Boy (GB)/Homebrew.gb", "mine")
	put(t, e.card+"/Roms/Sony PlayStation (PS)/Gran Tursimo/notes.txt", "mine")
	e.export()
	put(t, e.card+"/Roms/Game Boy (GB)/Hacks/Mario.gb", "edited on the card")
	e.systems()
	p := e.export()
	if n := len(p.Of(Remove)); n != 5 {
		t.Fatalf("planned %d removals, want 5", n)
	}
	e.wantTree("Saves/GB/Tetris (World).gb.sav", "Roms/Game Boy (GB)/Homebrew.gb",
		"Roms/Sony PlayStation (PS)/Gran Tursimo/notes.txt", "Roms/Game Boy (GB)/Hacks/Mario.gb")
}

func TestUnknownFiles(t *testing.T) {
	e := setup(t, "nextui", "gb")
	// Same name in another letter case, as FAT would see it.
	put(t, e.card+"/Roms/Game Boy (GB)/TETRIS (world).gb", "other!")
	put(t, e.card+"/Roms/Game Boy (GB)/Hacks/Mario.gb", "mario hack")
	p := e.export()
	if len(p.Of(Conflict)) != 1 || len(p.Of(Present)) != 1 {
		t.Fatalf("%+v", p.Ops)
	}
	if e.read("Roms/Game Boy (GB)/TETRIS (world).gb") != "other!" {
		t.Fatal("overwrote an unknown file")
	}
	e.systems()
	e.export()
	if e.read("Roms/Game Boy (GB)/Hacks/Mario.gb") != "mario hack" {
		t.Fatal("deleted a file romance didn't write")
	}
}

func TestReusesFolderWithSameTag(t *testing.T) {
	e := setup(t, "nextui", "gb")
	put(t, e.card+"/Roms/Handheld (GB)/x.gb", "x")
	e.export()
	e.read("Roms/Handheld (GB)/Tetris (World).gb")
}

func TestCardIdentity(t *testing.T) {
	e := setup(t, "nextui", "gb")
	if _, err := e.ex.Plan(e.device()); err == nil {
		t.Fatal("planned before setup")
	}
	e.export()
	other := t.TempDir()
	os.Rename(e.card, other+"/away")
	if _, err := e.ex.Plan(e.device()); err == nil {
		t.Fatal("planned with no card")
	}
	os.Mkdir(e.card, 0o755) // the mount point of an unmounted card
	if s := Check(e.cfg, e.device()); s.OK || s.Setup || s.Problem == "" {
		t.Fatalf("%+v", s)
	}
	put(t, e.card+"/.romance/card.json", `{"id":"someone-else","name":"Other"}`)
	if s := Check(e.cfg, e.device()); s.OK || s.Setup {
		t.Fatalf("%+v", s)
	}
	for _, bad := range []string{"/", e.lib, e.lib + "/Roms", filepath.Dir(e.lib), e.cfg.DataDir, "relative"} {
		if checkPath(e.cfg, bad) == nil {
			t.Errorf("allowed %s", bad)
		}
	}
}

func TestStalePreviewIsRefused(t *testing.T) {
	e := setup(t, "nextui", "gb")
	Setup(e.cfg, e.st, e.dev)
	p := e.plan()
	e.systems("gb", "psx")
	j := jobs.New()
	j.Start("x", "x", func(ctx context.Context, h jobs.Handle) error {
		if err := e.ex.Apply(ctx, e.device(), p.Token, h); err != ErrChanged {
			t.Errorf("got %v", err)
		}
		return nil
	})
	time.Sleep(50 * time.Millisecond)
	j.Shutdown()
	e.wantTree()
}

func TestCancelledExportCanContinue(t *testing.T) {
	e := setup(t, "nextui", "gb", "psx")
	Setup(e.cfg, e.st, e.dev)
	p := e.plan()
	j := jobs.New()
	j.Start("x", "x", func(ctx context.Context, h jobs.Handle) error {
		ctx, cancel := context.WithCancel(ctx)
		cancel()
		return e.ex.Apply(ctx, e.device(), p.Token, h)
	})
	time.Sleep(50 * time.Millisecond)
	j.Shutdown()
	if _, err := os.Stat(e.card + "/.romance/tmp"); err == nil {
		t.Error("left temporary files behind")
	}
	e.export()
	if e.plan().Changes() != 0 {
		t.Fatal("not complete")
	}
}

func TestNewArtworkReplacesOwn(t *testing.T) {
	e := setup(t, "nextui", "gb")
	e.export()
	var g *store.Game
	for _, x := range e.st.Games() {
		if x.Base() == "Tetris (World)" {
			g = x
		}
	}
	if err := e.sc.Upload(g.ID, store.BoxArt, "mine.jpg", []byte(pic(20, 10, true))); err != nil {
		t.Fatal(err)
	}
	if p := e.export(); len(p.Of(Update)) != 1 {
		t.Fatalf("%+v", p.Ops)
	}
	c, f, err := image.DecodeConfig(strings.NewReader(e.read("Roms/Game Boy (GB)/.media/Tetris (World).png")))
	if err != nil || f != "png" || c.Width != 20 {
		t.Fatal(c, f, err)
	}
}

func TestESDE(t *testing.T) {
	e := setup(t, "esde", "gb", "psx")
	put(t, e.card+"/ES-DE/gamelists/gb/gamelist.xml", `<?xml version="1.0"?>
<alternativeEmulator><label>Gambatte</label></alternativeEmulator>
<gameList><game><path>./Tetris (World).gb</path><name>My Tetris &amp; co</name><playcount>7</playcount></game>
<game><path>./Other.gb</path><name>Other</name></game></gameList>`)
	for _, g := range e.st.Games() {
		e.st.UpdateGame(g.ID, func(g *store.Game) error {
			g.AddCandidate(store.Candidate{ID: "m", Kind: store.MetaKind, Meta: &store.Meta{Title: g.Base() + "!", Released: "1989", Rating: .5}})
			g.Select(store.MetaKind, "m")
			return nil
		})
	}
	e.export()
	e.wantTree("ROMs/gb/Tetris (World).gb", "ROMs/gb/Hacks/Mario.gb", "ROMs/psx/Gran Turismo.cue/Gran Turismo.cue", "ROMs/psx/Gran Turismo.cue/Gran Turismo.bin",
		"ES-DE/downloaded_media/gb/covers/Tetris (World).png", "ES-DE/downloaded_media/psx/covers/Gran Turismo.png",
		"ES-DE/gamelists/gb/gamelist.xml", "ES-DE/gamelists/psx/gamelist.xml")
	gl := e.read("ES-DE/gamelists/gb/gamelist.xml")
	for _, want := range []string{"<label>Gambatte</label>", "<name>My Tetris &amp; co</name>", "<playcount>7</playcount>", "./Other.gb",
		"<name>Mario!</name>", "<releasedate>19890101T000000</releasedate>", "<rating>0.50</rating>", "./Hacks/Mario.gb"} {
		if !strings.Contains(gl, want) {
			t.Errorf("gamelist lacks %s:\n%s", want, gl)
		}
	}
	if p := e.plan(); p.Changes() != 0 {
		t.Fatalf("not stable: %+v", p.Ops)
	}
	// A later change in romance reaches the card, except where the user edited.
	for _, g := range e.st.Games() {
		e.st.UpdateGame(g.ID, func(g *store.Game) error {
			g.AddCandidate(store.Candidate{ID: "n", Kind: store.MetaKind, Meta: &store.Meta{Title: "New " + g.Base()}})
			g.Select(store.MetaKind, "n")
			return nil
		})
	}
	e.export()
	gl = e.read("ES-DE/gamelists/gb/gamelist.xml")
	if !strings.Contains(gl, "<name>New Mario</name>") || !strings.Contains(gl, "My Tetris") {
		t.Fatal(gl)
	}
}

func TestDamagedGamelistIsLeftAlone(t *testing.T) {
	e := setup(t, "esde", "gb")
	put(t, e.card+"/ES-DE/gamelists/gb/gamelist.xml", "<gameList><game>")
	e.export()
	if e.read("ES-DE/gamelists/gb/gamelist.xml") != "<gameList><game>" {
		t.Fatal("overwrote it")
	}
}

func TestLibraryUnavailableRemovesNothing(t *testing.T) {
	e := setup(t, "nextui", "gb", "psx")
	e.export()
	os.Rename(e.lib+"/Roms", e.lib+"/gone")
	p := e.plan()
	for _, o := range p.Of(Remove) {
		if !strings.Contains(o.Dest, ".media") {
			t.Fatalf("would remove %s", o.Dest)
		}
	}
	if len(p.Of(Remove)) != 0 {
		t.Fatalf("would remove %+v", p.Of(Remove))
	}
}

func TestNamesAndTimes(t *testing.T) {
	for p, ok := range map[string]bool{"Roms/a.gb": true, "Roms/a?.gb": false, "Roms/a:b": false, "../x": false, "a/b./c": false, "a/con ": false, "Pokémon mini (PKM)/é.min": true} {
		if (badName(p) == "") != ok {
			t.Errorf("%q: %q", p, badName(p))
		}
	}
	now := time.Now()
	for d, ok := range map[time.Duration]bool{0: true, 2 * time.Second: true, -time.Second: true, 5 * time.Second: false, time.Hour: true, -5*time.Hour - 30*time.Minute + time.Second: true, 7 * time.Minute: false, 72 * time.Hour: false} {
		if sameTime(now, now.Add(d)) != ok {
			t.Errorf("shift %v: want %v", d, ok)
		}
	}
}

// manuals chooses a manual for every game and includes them on the device.
func (e *env) manuals() {
	e.t.Helper()
	for _, g := range e.st.Games() {
		if err := e.sc.Upload(g.ID, store.Manual, "m.pdf", []byte("%PDF-1.4 "+g.Base())); err != nil {
			e.t.Fatal(err)
		}
	}
	e.include(true)
}

func (e *env) include(manuals bool) {
	e.st.UpdateDevice(e.dev, func(d *store.Device) error { d.Manuals = manuals; return nil })
}

func TestManuals(t *testing.T) {
	const dir = "ES-DE/downloaded_media/"
	e := setup(t, "esde", "gb", "psx")
	e.export()
	without := tree(t, e.card)
	e.manuals()
	e.export()
	e.wantTree(append(slices.Clone(without), dir+"gb/manuals/Tetris (World).pdf", dir+"gb/manuals/Hacks/Mario.pdf", dir+"psx/manuals/Gran Turismo.pdf")...)
	if got := e.read(dir + "gb/manuals/Hacks/Mario.pdf"); got != "%PDF-1.4 Mario" {
		t.Error(got)
	}
	if p := e.plan(); p.Changes() != 0 {
		t.Fatalf("not stable: %+v", p.Ops)
	}
	// Leaving them out removes only what is unchanged.
	put(t, e.card+"/"+dir+"gb/manuals/Tetris (World).pdf", "my own notes")
	e.include(false)
	e.export()
	e.wantTree(append(slices.Clone(without), dir+"gb/manuals/Tetris (World).pdf")...)
}

func TestManualsNeedAPlace(t *testing.T) {
	for _, preset := range []string{"nextui", "minui"} {
		e := setup(t, preset, "gb")
		e.export()
		without := tree(t, e.card)
		e.manuals()
		e.export()
		e.wantTree(without...)
	}
}

func TestCannoliManuals(t *testing.T) {
	e := custom(t, cannoli(t), "gb", "psx")
	e.export()
	without := tree(t, e.card)
	e.manuals()
	e.export()
	e.wantTree(append(slices.Clone(without), "Guides/GB/Tetris (World)/Manual.pdf", "Guides/GB/Mario/Manual.pdf", "Guides/PS/Gran Turismo/Manual.pdf")...)
	// A game moved on the card takes its manual with it.
	e.move("Roms/GB/Tetris (World).gb", "Roms/GB/Tetris.gb")
	e.move("Guides/GB/Tetris (World)/Manual.pdf", "Guides/GB/Tetris/Manual.pdf")
	if p := e.plan(); p.Changes() != 0 {
		t.Fatalf("%+v", p.Ops)
	}
}
