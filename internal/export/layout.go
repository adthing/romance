package export

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"

	"romance/internal/store"
	"romance/internal/systems"
)

// Layout is a frontend designed by the user, kept as a TOML file. It can't
// name ROM files: they always keep their own names.
type Layout struct {
	Name      string            `toml:"name"`
	ROMs      string            `toml:"roms"`       // folder holding the console folders
	Art       string            `toml:"art"`        // pattern without extension; empty for no artwork
	ArtFormat string            `toml:"art_format"` // FormatPNG or FormatOriginal
	ArtWidth  int               `toml:"art_width"`  // 0 keeps the size
	Manual    string            `toml:"manual"`     // like Art, for PDF manuals; empty for none
	Gone      string            `toml:"gone"`       // GoneLeave or GoneCopy
	Systems   map[string]string `toml:"systems"`    // console ID -> folder
}

const (
	FormatPNG      = "png"
	FormatOriginal = "original"
	GoneLeave      = "leave" // don't copy a file again once it is gone from the card
	GoneCopy       = "copy"

	customPrefix = "custom:"
	maxArtWidth  = 4000
)

// LayoutError is a problem with one setting of a layout. Field is its TOML
// name, or "systems." and a console ID.
type LayoutError struct{ Field, Msg string }

func (e *LayoutError) Error() string { return e.Msg }

var (
	layoutFile = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9 _-]*$`)
	variable   = regexp.MustCompile(`\{[^{}]*\}`)
	notInFile  = regexp.MustCompile(`[^a-z0-9]+`)
	layoutLock sync.Mutex // held while changing layout files
)

// ErrLayoutChanged means the file was edited since the user opened it.
var ErrLayoutChanged = errors.New("this frontend's file changed since you opened the page, so nothing was saved. Open the page again to see the new version")

// StartLayout returns settings for a new frontend. Folders are named after
// NextUI tags or, with esde, ES-DE's folders.
func StartLayout(name string, esde bool) Layout {
	l := Layout{Name: name, ROMs: "Roms", Art: "Art/{system}/{name}", ArtFormat: FormatPNG, Gone: GoneLeave, Systems: map[string]string{}}
	for _, s := range systems.All() {
		l.Systems[s.ID] = s.ID
		if !esde {
			l.Systems[s.ID] = s.Tags[0]
		}
	}
	return l
}

// tidy trims what was typed and fills in defaults.
func (l *Layout) tidy() {
	folder := func(s string) string { return strings.TrimSuffix(strings.TrimSpace(s), "/") }
	l.Name, l.ROMs, l.Art, l.Manual = strings.TrimSpace(l.Name), folder(l.ROMs), folder(l.Art), folder(l.Manual)
	if l.ArtFormat == "" {
		l.ArtFormat = FormatPNG
	}
	if l.Gone == "" {
		l.Gone = GoneLeave
	}
	folders := map[string]string{}
	for id, f := range l.Systems {
		if f = folder(f); f != "" {
			folders[id] = f
		}
	}
	l.Systems = folders
}

// badFolder explains what is wrong with a path inside the card.
func badFolder(p string) string {
	switch {
	case strings.HasPrefix(p, "/"):
		return "start from the card's top folder, without a / in front"
	case p != path.Clean(p) || p == "." || p == ".." || strings.HasPrefix(p, "../"):
		return "use plain folder names separated by /, without . or .."
	case reserved(p):
		return "romance keeps its own files in .romance; choose another folder"
	}
	return badName(p)
}

// reserved reports whether a path is inside romance's own folder.
func reserved(p string) bool {
	top, _, _ := strings.Cut(p, "/")
	return strings.EqualFold(top, metaDir)
}

func (l *Layout) check() error {
	bad := func(field, format string, a ...any) error { return &LayoutError{field, fmt.Sprintf(format, a...)} }
	if l.Name == "" {
		return bad("name", "give the frontend a name")
	}
	if strings.ContainsAny(l.ROMs, "{}") {
		return bad("roms", "enter a plain folder; romance adds the console's folder after it")
	}
	if l.ROMs != "" {
		if why := badFolder(l.ROMs); why != "" {
			return bad("roms", "%s", why)
		}
	}
	for _, f := range []struct{ field, pattern, what string }{{"art", l.Art, "picture"}, {"manual", l.Manual, "manual"}} {
		if f.pattern == "" {
			continue
		}
		for _, v := range variable.FindAllString(f.pattern, -1) {
			if !slices.Contains([]string{"{system}", "{subfolder}", "{name}", "{file}", "{launch}"}, v) {
				return bad(f.field, "%s isn't known. Use {system}, {subfolder}, {name}, {file} or {launch}", v)
			}
		}
		sample := variable.ReplaceAllString(f.pattern, "x")
		if strings.ContainsAny(sample, "{}") {
			return bad(f.field, "a { or } has no partner")
		}
		if why := badFolder(sample); why != "" {
			return bad(f.field, "%s", why)
		}
		if !strings.Contains(f.pattern, "{name}") && !strings.Contains(f.pattern, "{file}") && !strings.Contains(f.pattern, "{launch}") {
			return bad(f.field, "add {name}, {file} or {launch}, or every game would use the same %s", f.what)
		}
	}
	if l.ArtFormat != FormatPNG && l.ArtFormat != FormatOriginal {
		return bad("art_format", "the picture format must be “png” or “original”")
	}
	if l.ArtWidth < 0 || l.ArtWidth > maxArtWidth {
		return bad("art_width", "enter a width up to %d pixels, or leave it empty", maxArtWidth)
	}
	if l.ArtWidth > 0 && l.ArtFormat != FormatPNG {
		return bad("art_width", "only PNG pictures can be resized. Choose PNG, or leave the width empty")
	}
	if l.Gone != GoneLeave && l.Gone != GoneCopy {
		return bad("gone", "“gone” must be “leave” or “copy”")
	}
	for _, id := range slices.Sorted(mapKeys(l.Systems)) {
		if _, ok := systems.Get(id); !ok {
			return bad("systems", "“%s” isn't a console romance knows", id)
		}
		f := l.Systems[id]
		if strings.ContainsAny(f, "{}") {
			return bad("systems."+id, "enter a plain folder name")
		}
		if why := badFolder(f); why != "" {
			return bad("systems."+id, "%s", why)
		}
	}
	if len(l.Systems) == 0 {
		return bad("systems", "give at least one console a folder")
	}
	return nil
}

// ReadLayout loads a layout. sum identifies the file's content. A layout with
// a problem is returned with it, as far as it could be read.
func ReadLayout(dir, file string) (l Layout, sum string, err error) {
	b, err := LayoutFile(dir, file)
	if err != nil {
		return l, "", err
	}
	h := sha256.Sum256(b)
	l, err = parseLayout(file, b)
	return l, hex.EncodeToString(h[:8]), err
}

// parseLayout reads a layout file's content. file is its name without .toml.
func parseLayout(file string, b []byte) (l Layout, err error) {
	md, err := toml.Decode(string(b), &l)
	l.tidy()
	if err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return l, fmt.Errorf("%s.toml has a mistake on line %d", file, pe.Position.Line)
		}
		return l, fmt.Errorf("%s.toml has a value of the wrong type", file)
	}
	if u := md.Undecoded(); len(u) > 0 {
		return l, fmt.Errorf("%s.toml has an unknown setting: %s", file, u[0])
	}
	return l, l.check()
}

// newFile picks an unused file name for a frontend. Hold layoutLock.
func newFile(dir, name string) (string, error) {
	base := strings.Trim(notInFile.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "frontend"
	}
	base = strings.Trim(base[:min(len(base), 60)], "-")
	file := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(filepath.Join(dir, file+".toml")); errors.Is(err, os.ErrNotExist) {
			return file, nil
		} else if err != nil {
			return "", fmt.Errorf("can't save the frontend: %w", unwrapPath(err))
		}
		file = fmt.Sprintf("%s-%d", base, n)
	}
}

// ImportLayout adds a layout file someone shared, exactly as it is, and returns
// its new file name. name is what the file was called, for errors.
func ImportLayout(dir, name string, b []byte) (string, error) {
	name = strings.TrimSuffix(name, path.Ext(name))
	l, err := parseLayout(name, b)
	if le := (*LayoutError)(nil); errors.As(err, &le) {
		return "", fmt.Errorf("this file can't be used: %s.toml has a problem with “%s”: %s", name, le.Field, le.Msg)
	} else if err != nil {
		return "", fmt.Errorf("this file can't be used: %w", err)
	}
	layoutLock.Lock()
	defer layoutLock.Unlock()
	for _, p := range Presets(dir) {
		if strings.EqualFold(p.Name, l.Name) {
			return "", fmt.Errorf("there is already a frontend called “%s”. Change the name at the top of the file, then import it again", p.Name)
		}
	}
	file, err := newFile(dir, l.Name)
	if err != nil {
		return "", err
	}
	if err := store.WriteFile(filepath.Join(dir, file+".toml"), b); err != nil {
		return "", fmt.Errorf("can't save the frontend: %w", unwrapPath(err))
	}
	return file, nil
}

// LayoutFile returns a layout file's content, to share it.
func LayoutFile(dir, file string) ([]byte, error) {
	if !layoutFile.MatchString(file) {
		return nil, store.ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(dir, file+".toml"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s.toml can't be read: %w", file, unwrapPath(err))
	}
	return b, nil
}

// SaveLayout writes a layout and returns its file name. An empty file creates
// one; otherwise sum must match what the user started from.
func SaveLayout(dir, file, sum string, l Layout) (string, error) {
	l.tidy()
	if err := l.check(); err != nil {
		return file, err
	}
	layoutLock.Lock()
	defer layoutLock.Unlock()
	for _, p := range Presets(dir) {
		if p.ID != customPrefix+file && strings.EqualFold(p.Name, l.Name) {
			return file, &LayoutError{"name", "there is already a frontend called “" + p.Name + "”. Choose another name"}
		}
	}
	if file == "" {
		var err error
		if file, err = newFile(dir, l.Name); err != nil {
			return "", err
		}
	} else if _, now, err := ReadLayout(dir, file); errors.Is(err, store.ErrNotFound) {
		return file, err
	} else if now != sum {
		return file, ErrLayoutChanged
	}
	var b bytes.Buffer
	b.WriteString("# A frontend for romance. docs/frontends.md explains these settings.\n")
	if err := toml.NewEncoder(&b).Encode(l); err != nil {
		return file, err
	}
	if err := store.WriteFile(filepath.Join(dir, file+".toml"), b.Bytes()); err != nil {
		return file, fmt.Errorf("can't save the frontend: %w", unwrapPath(err))
	}
	return file, nil
}

// DeleteLayout removes a layout's file.
func DeleteLayout(dir, file string) error {
	if !layoutFile.MatchString(file) {
		return store.ErrNotFound
	}
	layoutLock.Lock()
	defer layoutLock.Unlock()
	err := os.Remove(filepath.Join(dir, file+".toml"))
	if errors.Is(err, os.ErrNotExist) {
		return store.ErrNotFound
	}
	return err
}

// customPreset loads the frontend in a layout file, noting what is wrong.
func customPreset(dir, file string) Preset {
	l, _, err := ReadLayout(dir, file)
	p := Preset{ID: customPrefix + file, Name: l.Name, Note: "Your own frontend", romDir: l.ROMs, png: l.ArtFormat == FormatPNG, artWidth: l.ArtWidth, layout: &l}
	if p.Name == "" {
		p.Name = file
	}
	if errors.Is(err, store.ErrNotFound) {
		p.Problem = "this device's frontend, " + file + ".toml, is gone. Put the file back or choose another frontend"
	} else if err != nil {
		p.Problem = "the frontend “" + p.Name + "” has a problem: " + err.Error()
	}
	return p
}

// File is the layout file's name without .toml, or "" for a built-in frontend.
func (p Preset) File() string {
	f, _ := strings.CutPrefix(p.ID, customPrefix)
	if f == p.ID {
		return ""
	}
	return f
}

// fill completes a layout's artwork or manual pattern.
func fill(pattern string, g *store.Game, folder, ext string) string {
	r := strings.NewReplacer("{system}", folder, "{subfolder}", subfolder(g), "{name}", g.Base(), "{file}", path.Base(g.Path),
		"{launch}", strings.TrimSuffix(path.Base(g.Launch), path.Ext(g.Launch)))
	return path.Join(r.Replace(pattern) + ext)
}

func (p Preset) artExt(a *store.Candidate) string {
	if p.png {
		return ".png"
	}
	if a == nil || path.Ext(a.File) == "" {
		return ".jpg"
	}
	return path.Ext(a.File)
}
