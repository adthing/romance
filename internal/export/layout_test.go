package export

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"romance/internal/store"
)

func cannoli(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/cannoli.toml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// custom prepares a card for a frontend described by a layout file.
func custom(t *testing.T, layout string, systems ...string) *env {
	t.Helper()
	e := setup(t, "custom:mine", systems...)
	e.layout(layout)
	return e
}

func (e *env) layout(s string) {
	put(e.t, filepath.Join(e.st.FrontendsDir(), "mine.toml"), s)
}

func (e *env) move(from, to string) {
	e.t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(e.card, to)), 0o755)
	if err := os.Rename(filepath.Join(e.card, from), filepath.Join(e.card, to)); err != nil {
		e.t.Fatal(err)
	}
}

func TestCannoli(t *testing.T) {
	e := custom(t, cannoli(t), "gb", "psx")
	before := snapshot(t, e.lib)
	e.export()
	e.wantTree("Roms/GB/Tetris (World).gb", "Roms/GB/Hacks/Mario.gb", "Art/GB/Tetris (World).png",
		"Roms/PS/Gran Tursimo/Gran Turismo.cue", "Roms/PS/Gran Tursimo/Gran Turismo.bin", "Art/PS/Gran Tursimo.png")
	if p := e.plan(); p.Changes() != 0 || len(p.Of(Conflict)) != 0 || len(p.Warnings) != 0 {
		t.Fatalf("a second export should have nothing to do: %+v", p)
	}
	if snapshot(t, e.lib) != before {
		t.Fatal("the library was modified")
	}
}

// People copy the example from the docs, so it must be the tested one.
func TestDocsHaveCannoli(t *testing.T) {
	b, err := os.ReadFile("../../docs/frontends.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "```toml\n"+cannoli(t)+"```") {
		t.Error("the Cannoli example in docs/frontends.md differs from testdata/cannoli.toml")
	}
}

func TestGoneFilesAreLeft(t *testing.T) {
	e := custom(t, cannoli(t), "gb", "psx")
	e.export()
	// Cannoli renames a game with its picture, and moves discs into folders.
	e.move("Roms/GB/Tetris (World).gb", "Roms/GB/Tetris.gb")
	e.move("Art/GB/Tetris (World).png", "Art/GB/Tetris.png")
	e.move("Roms/PS/Gran Tursimo/Gran Turismo.bin", "Roms/PS/Moved/Gran Turismo.bin")
	left := []string{"Roms/GB/Tetris.gb", "Art/GB/Tetris.png", "Roms/GB/Hacks/Mario.gb",
		"Roms/PS/Gran Tursimo/Gran Turismo.cue", "Roms/PS/Moved/Gran Turismo.bin", "Art/PS/Gran Tursimo.png"}
	p := e.plan()
	if len(p.Of(Gone)) != 2 || p.Changes() != 0 {
		t.Fatalf("%+v", p.Ops)
	}
	// Another export must not forget them.
	e.systems("gb")
	e.export()
	e.systems("gb", "psx")
	e.export()
	if p := e.plan(); len(p.Of(Gone)) != 1 { // the disc was deselected, then copied anew
		t.Fatalf("%+v", p.Ops)
	}
	e.layout(strings.Replace(cannoli(t), `"leave"`, `"copy"`, 1))
	e.export()
	e.wantTree(append(left, "Roms/GB/Tetris (World).gb", "Art/GB/Tetris (World).png", "Roms/PS/Gran Tursimo/Gran Turismo.bin")...)
}

func TestSystemWithoutFolder(t *testing.T) {
	e := custom(t, cannoli(t), "gb", "psx")
	e.export()
	e.layout(strings.Replace(cannoli(t), `psx = "PS"`, "", 1))
	p := e.export()
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "Sony PlayStation") || !strings.Contains(p.Warnings[0], "will be removed") {
		t.Fatal(p.Warnings)
	}
	e.wantTree("Roms/GB/Tetris (World).gb", "Roms/GB/Hacks/Mario.gb", "Art/GB/Tetris (World).png")
	if p := e.plan(); len(p.Warnings) != 1 || strings.Contains(p.Warnings[0], "removed") {
		t.Fatal(p.Warnings)
	}
}

func TestLayoutChangesNeedANewPreview(t *testing.T) {
	e := custom(t, cannoli(t), "gb")
	e.export()
	old := e.plan().Token
	e.layout(strings.Replace(cannoli(t), "art_format", "art_width = 100\nart_format", 1))
	if e.plan().Token == old {
		t.Fatal("the token didn't change")
	}
	e.export()
	if c, _, err := image.DecodeConfig(strings.NewReader(e.read("Art/GB/Tetris (World).png"))); err != nil || c.Width != 100 {
		t.Fatal(c, err)
	}
	// Moving folders only touches romance's own files.
	put(t, e.card+"/Roms/GB/Mine.gb", "mine")
	e.layout(strings.Replace(cannoli(t), `"Roms"`, `"Games"`, 1))
	e.export()
	e.wantTree("Roms/GB/Mine.gb", "Games/GB/Tetris (World).gb", "Games/GB/Hacks/Mario.gb", "Art/GB/Tetris (World).png")
}

func TestBrokenLayoutRemovesNothing(t *testing.T) {
	e := custom(t, cannoli(t), "gb")
	e.export()
	for _, s := range []string{"name = [", "", cannoli(t) + "nope = \"X\"\n", strings.Replace(cannoli(t), `"Roms"`, `"../Roms"`, 1)} {
		e.layout(s)
		if _, err := e.ex.Plan(e.device()); err == nil {
			t.Errorf("planned with %q", s[:min(len(s), 20)])
		}
	}
	os.Remove(filepath.Join(e.st.FrontendsDir(), "mine.toml"))
	if _, err := e.ex.Plan(e.device()); err == nil || !strings.Contains(err.Error(), "mine.toml") {
		t.Error(err)
	}
	e.read("Roms/GB/Tetris (World).gb")
}

func TestLayoutChecks(t *testing.T) {
	for _, x := range []struct {
		field string
		edit  func(*Layout)
	}{
		{"", func(l *Layout) {}},
		{"", func(l *Layout) { l.ROMs, l.Art = "", "" }},
		{"", func(l *Layout) { l.Art = "a/{system}/{subfolder}/{file}/ " }},
		{"name", func(l *Layout) { l.Name = " " }},
		{"roms", func(l *Layout) { l.ROMs = "/Roms" }},
		{"roms", func(l *Layout) { l.ROMs = "../Roms" }},
		{"roms", func(l *Layout) { l.ROMs = "a/../b" }},
		{"roms", func(l *Layout) { l.ROMs = "Roms/{system}" }},
		{"roms", func(l *Layout) { l.ROMs = ".ROMANCE/x" }},
		{"roms", func(l *Layout) { l.ROMs = "a:b" }},
		{"art", func(l *Layout) { l.Art = "Art/{system}" }},
		{"art", func(l *Layout) { l.Art = "Art/{game}/{name}" }},
		{"art", func(l *Layout) { l.Art = "Art/{name}/{" }},
		{"art", func(l *Layout) { l.Art = ".romance/{name}" }},
		{"", func(l *Layout) { l.Manual = "Guides/{system}/{name}/Manual" }},
		{"manual", func(l *Layout) { l.Manual = "Guides/{system}/Manual" }},
		{"", func(l *Layout) { l.Manual = "{launch}" }},
		{"manual", func(l *Layout) { l.Manual = "../{name}" }},
		{"art_format", func(l *Layout) { l.ArtFormat = "bmp" }},
		{"art_width", func(l *Layout) { l.ArtWidth = -1 }},
		{"art_width", func(l *Layout) { l.ArtFormat, l.ArtWidth = FormatOriginal, 100 }},
		{"gone", func(l *Layout) { l.Gone = "?" }},
		{"systems", func(l *Layout) { l.Systems = nil }},
		{"systems", func(l *Layout) { l.Systems["nope"] = "x" }},
		{"systems.gb", func(l *Layout) { l.Systems["gb"] = ".." }},
		{"systems.gb", func(l *Layout) { l.ROMs, l.Systems["gb"] = "", ".romance" }},
	} {
		l := StartLayout("X", false)
		x.edit(&l)
		l.tidy()
		err := l.check()
		var le *LayoutError
		if x.field == "" && err != nil || x.field != "" && (!errors.As(err, &le) || le.Field != x.field) {
			t.Errorf("want a problem with %q, got %v", x.field, err)
		}
	}
}

func TestSaveLayout(t *testing.T) {
	dir := t.TempDir()
	f, err := SaveLayout(dir, "", "", StartLayout("My Handheld!", false))
	if err != nil || f != "my-handheld" {
		t.Fatal(f, err)
	}
	l, sum, err := ReadLayout(dir, f)
	if err != nil || l.Systems["nes"] != "FC" {
		t.Fatal(l, err)
	}
	var le *LayoutError
	for _, n := range []string{"my handheld!", "NextUI"} {
		if _, err := SaveLayout(dir, "", "", StartLayout(n, true)); !errors.As(err, &le) || le.Field != "name" {
			t.Error(n, err)
		}
	}
	if g, err := SaveLayout(dir, "", "", StartLayout("My handheld", true)); err != nil || g != "my-handheld-2" {
		t.Error(g, err)
	}
	l.ROMs = "Games"
	if _, err := SaveLayout(dir, f, sum, l); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveLayout(dir, f, sum, l); !errors.Is(err, ErrLayoutChanged) {
		t.Error("saved over a newer file:", err)
	}
	if err := DeleteLayout(dir, f); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{f, "../x", "a/b", ""} {
		if _, _, err := ReadLayout(dir, f); !errors.Is(err, store.ErrNotFound) {
			t.Error(f, err)
		}
		if err := DeleteLayout(dir, f); !errors.Is(err, store.ErrNotFound) {
			t.Error(f, err)
		}
	}
	if ps := Presets(dir); !slices.ContainsFunc(ps, func(p Preset) bool { return p.ID == "custom:my-handheld-2" && p.Problem == "" }) {
		t.Error(ps)
	}
}
