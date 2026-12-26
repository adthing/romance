package export

import (
	"os"
	"path"
	"slices"
	"strings"

	"romance/internal/store"
	"romance/internal/systems"
)

// Preset describes how one frontend lays out its card.
type Preset struct {
	ID, Name, Note string
	Untested       bool
	Problem        string // why it can't be used, if it can't

	romDir   string
	tagged   bool // folders are named "Name (TAG)"
	artWidth int  // resize to this width, 0 to keep the size
	png      bool // artwork must be PNG
	art      func(g *store.Game, folder, sub string) string
	esde     bool    // write gamelist.xml and downloaded_media
	layout   *Layout // set for the user's own frontends, which don't use art
}

var presets = []Preset{
	{ID: "nextui", Name: "NextUI", Note: "Roms/Name (TAG), artwork in .media", romDir: "Roms", tagged: true, png: true,
		art: func(g *store.Game, folder, sub string) string {
			return path.Join(folder, sub, ".media", g.Base()+".png")
		}},
	{ID: "minui", Name: "MinUI", Note: "Roms/Name (TAG), artwork in .res, 300 pixels wide", romDir: "Roms", tagged: true, png: true, artWidth: 300,
		art: func(g *store.Game, folder, sub string) string {
			return path.Join(folder, sub, ".res", path.Base(g.Path)+".png")
		}},
	{ID: "esde", Name: "ES-DE", Note: "ROMs and ES-DE folders, with gamelist.xml and downloaded_media", romDir: "ROMs", esde: true},
	{ID: "cocoon", Name: "Cocoon", Note: "Same files as ES-DE; link the ES-DE folder in Cocoon's settings", romDir: "ROMs", esde: true, Untested: true},
}

// AllArt reports whether every kind of artwork is exported, not just one.
func (p Preset) AllArt() bool { return p.esde }

// Presets lists the built-in frontends, then the user's own from dir.
func Presets(dir string) []Preset {
	out := slices.Clone(presets)
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if f, ok := strings.CutSuffix(e.Name(), ".toml"); ok && !e.IsDir() && layoutFile.MatchString(f) {
			out = append(out, customPreset(dir, f))
		}
	}
	return out
}

// GetPreset finds a frontend. If it can't be used, Problem says why.
func GetPreset(dir, id string) Preset {
	for _, p := range presets {
		if p.ID == id {
			return p
		}
	}
	if f, ok := strings.CutPrefix(id, customPrefix); ok {
		return customPreset(dir, f)
	}
	return Preset{ID: id, Name: "No frontend", Problem: "choose a frontend for this device"}
}

var esdeMedia = map[string]string{store.BoxArt: "covers", store.Screenshot: "screenshots", store.TitleShot: "titlescreens", store.Logo: "marquees"}

// folder names the system folder on the card, reusing one with the same tag if
// the card already has it. It is empty if the frontend has none for this system.
func (p Preset) folder(g *store.Game, existing []string) string {
	if p.layout != nil {
		return p.layout.Systems[g.System]
	}
	sys, _ := systems.Get(g.System)
	if !p.tagged {
		return sys.ID
	}
	want := sys.Folder()
	// Keep the library's own name, which may choose another emulator.
	if t := systems.Tag(g.Folder); t != "" {
		if s, ok := systems.Identify("x ("+t+")", nil); ok && s.ID == g.System {
			want = g.Folder
		}
	}
	match := ""
	for _, e := range existing {
		if strings.EqualFold(e, want) {
			return e
		}
		if systems.Tag(e) == systems.Tag(want) {
			if match != "" {
				return want // several folders share this tag; don't guess
			}
			match = e
		}
	}
	if match != "" {
		return match
	}
	return want
}

// dest maps a game's file onto the card. ES-DE treats a folder as one game
// when it is named after the file inside, so disc folders take that name. The
// files themselves always keep their names, because saves depend on them.
func (p Preset) dest(g *store.Game, folder, file string) string {
	rel := strings.TrimPrefix(file, g.Folder+"/")
	if p.esde && g.IsDir {
		inside := strings.TrimPrefix(file, g.Path+"/")
		parent := path.Dir(strings.TrimPrefix(g.Path, g.Folder+"/"))
		rel = path.Join(parent, path.Base(g.Launch), inside)
	}
	return path.Join(p.romDir, folder, rel)
}

func subfolder(g *store.Game) string {
	s := path.Dir(strings.TrimPrefix(g.Path, g.Folder+"/"))
	if s == "." {
		return ""
	}
	return s
}
