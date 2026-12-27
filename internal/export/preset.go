package export

import (
	"fmt"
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

var esdeMedia = map[string]string{store.BoxArt: "covers", store.Screenshot: "screenshots", store.TitleShot: "titlescreens", store.Logo: "marquees", store.Manual: "manuals"}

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

// artDest maps a game's picture onto the card. It is empty if this frontend
// takes none for the game. Only ES-DE keeps each kind of artwork apart.
func (p Preset) artDest(g *store.Game, kind, folder, ext string) string {
	switch {
	case p.layout != nil:
		if p.layout.Art == "" {
			return ""
		}
		return fill(p.layout.Art, g, folder, ext)
	case p.esde:
		name := strings.TrimSuffix(path.Base(g.Launch), path.Ext(g.Launch))
		return path.Join("ES-DE", "downloaded_media", folder, esdeMedia[kind], subfolder(g), name+ext)
	case strings.HasSuffix(strings.ToLower(g.Path), ".p8.png"): // these are their own picture
		return ""
	}
	return path.Join(p.romDir, p.art(g, folder, subfolder(g)))
}

// Manuals reports whether this frontend can show manuals.
func (p Preset) Manuals() bool { return p.esde || p.layout != nil && p.layout.Manual != "" }

// manualDest maps a game's manual onto the card, or is empty if this frontend
// takes none.
func (p Preset) manualDest(g *store.Game, folder string) string {
	switch {
	case !p.Manuals():
		return ""
	case p.layout != nil:
		return fill(p.layout.Manual, g, folder, ".pdf")
	}
	return p.artDest(g, store.Manual, folder, ".pdf")
}

// ManualExample returns where a game's manual would go on an empty card, or "".
func (p Preset) ManualExample(g *store.Game) string {
	folder := p.Folder(g)
	if folder == "" {
		return ""
	}
	return p.manualDest(g, folder)
}

// Folder names the console folder a game goes in on an empty card, or "" if
// the frontend has none for its console.
func (p Preset) Folder(g *store.Game) string { return p.folder(g, nil) }

// Example returns where a game and its box art would go on an empty card. Both
// are empty if the frontend has no folder for its console.
func (p Preset) Example(g *store.Game) (rom, art string) {
	folder := p.Folder(g)
	if folder == "" {
		return "", ""
	}
	return p.dest(g, folder, g.Launch), p.artDest(g, store.BoxArt, folder, p.artExt(g.Pick(store.BoxArt)))
}

// Summary says in one line where ROMs and artwork go.
func (p Preset) Summary() string {
	if p.layout == nil {
		return p.Note
	}
	s := "Console folders at the top of the card"
	if p.romDir != "" {
		s = "Console folders in " + p.romDir
	}
	if p.layout.Art == "" {
		s += ", no artwork"
	} else {
		s += ", artwork in " + p.layout.Art
	}
	if p.layout.Manual != "" {
		s += ", manuals in " + p.layout.Manual
	}
	return s
}

// Fact is one thing to know about how a frontend's export works.
type Fact struct{ Label, Text string }

// Facts explains how a built-in frontend's export works.
func (p Preset) Facts() (out []Fact) {
	add := func(label, text string) { out = append(out, Fact{label, text}) }
	if p.tagged {
		add("ROMs", "In "+p.romDir+", with a folder for each console. The short name in brackets tells "+p.Name+" which emulator to use. If the card already has a folder with that short name, romance uses it.")
	} else {
		add("ROMs", "In "+p.romDir+", with a folder for each console.")
	}
	if p.esde {
		add("Games in a folder", "The folder is named after the file that starts the game, so it shows as one game.")
	}
	add("File names", "Never changed, because save files are matched by name.")
	switch {
	case p.esde:
		add("Artwork", "Every kind you have chosen, in the format it was downloaded in.")
		add("Manuals", "The one you chose for each game, as a PDF, if the device includes game manuals.")
		add("Game details", "Written to gamelist.xml. Missing details are filled in, and your own edits are kept.")
	case p.artWidth > 0:
		add("Artwork", fmt.Sprintf("One picture for each game, as a PNG %d pixels wide. You choose the kind on the device.", p.artWidth))
	default:
		add("Artwork", "One picture for each game, as a PNG in its original size. You choose the kind on the device.")
	}
	if p.ID == "cocoon" {
		add("In Cocoon", "Link the ES-DE folder in Cocoon's settings.")
	}
	return out
}

func subfolder(g *store.Game) string {
	s := path.Dir(strings.TrimPrefix(g.Path, g.Folder+"/"))
	if s == "." {
		return ""
	}
	return s
}
