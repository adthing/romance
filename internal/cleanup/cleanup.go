// Package cleanup works out what can be deleted from the data folder, and
// deletes it. It never touches the ROM library or a card.
package cleanup

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"romance/internal/store"
)

// Item is one line of a preview.
type Item struct {
	Name  string
	Note  string
	Path  string // inside the data folder
	Files int
	Size  int64
}

// Plan lists what would be deleted. Its token stands for exactly this list.
type Plan struct {
	Items    []Item
	Files    int
	Size     int64
	Warnings []string
	Kept     []string // what else is in the data folder, and stays
	Games    []string // IDs, for missing games
	sum      []string
}

func (p *Plan) add(i Item, parts ...any) {
	p.Items = append(p.Items, i)
	p.Files += i.Files
	p.Size += i.Size
	p.sum = append(p.sum, fmt.Sprintf("%q %d %d %q", i.Path, i.Files, i.Size, fmt.Sprint(parts...)))
}

// Token changes when the plan does.
func (p *Plan) Token() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(p.sum, "\n"))))
}

// measure counts the files under a path. A link counts as one empty file:
// deleting it leaves what it points to alone.
func measure(p string) (files int, size int64, err error) {
	err = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		files++
		if fi, err := d.Info(); err == nil && d.Type().IsRegular() {
			size += fi.Size()
		}
		return nil
	})
	return
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Missing lists the games the last scan didn't find and that still aren't in
// root, the folder holding the system folders.
func Missing(dataDir, root string, st *store.Store) (*Plan, error) {
	p := &Plan{}
	all := st.Games()
	if !slices.ContainsFunc(all, func(g *store.Game) bool { return g.Missing }) {
		return p, nil
	}
	if es, err := os.ReadDir(root); err != nil || len(es) == 0 {
		return nil, errors.New("can't read your ROM folder, so romance can't tell which games are really gone. Is the drive connected?")
	}
	sets := st.Sets()
	present, gone, back := map[string]bool{}, map[string]int{}, 0
	for _, g := range all {
		if !g.Missing {
			present[g.Folder] = true
			continue
		}
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(g.Path))); !errors.Is(err, fs.ErrNotExist) {
			back++
			continue
		}
		dir, err := store.ArtPath(g.ID)
		if err != nil {
			return nil, err
		}
		files, size, err := measure(filepath.Join(dataDir, filepath.FromSlash(dir)))
		if err != nil {
			return nil, errors.New("can't read the artwork folder")
		}
		var in []string
		for _, c := range sets {
			if slices.Contains(c.Games, g.ID) {
				in = append(in, "“"+c.Name+"”")
			}
		}
		note := plural(files, "file", "files")
		if len(in) > 0 {
			note += ", in " + strings.Join(in, ", ")
		}
		gone[g.Folder]++
		p.Games = append(p.Games, g.ID)
		p.add(Item{Name: g.Title(), Note: note, Path: g.Path, Files: files, Size: size}, g.ID, note)
	}
	for f, n := range gone {
		if !present[f] {
			p.Warnings = append(p.Warnings, fmt.Sprintf("Every game in “%s” is missing (%s). If that folder is on another drive, connect it and scan again before you delete anything.", f, plural(n, "game", "games")))
		}
	}
	slices.Sort(p.Warnings)
	if back > 0 {
		p.Warnings = append(p.Warnings, plural(back, "missing game isn't", "missing games aren't")+" listed, because there is a file with that name in your ROM folder. Scan the library to update the list.")
	}
	return p, nil
}

var cacheNames = map[string]string{"launchbox": "LaunchBox game lists", "libretro": "libretro artwork lists"}

// Cache lists the downloads that romance can get again.
func Cache(dataDir string) (*Plan, error) {
	p := &Plan{}
	es, err := os.ReadDir(filepath.Join(dataDir, "cache"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("can't read the cache folder")
	}
	for _, e := range es {
		i := Item{Name: cacheNames[e.Name()], Path: "cache/" + e.Name()}
		if i.Name == "" {
			i.Name = e.Name()
		}
		if i.Files, i.Size, err = measure(filepath.Join(dataDir, "cache", e.Name())); err != nil {
			return nil, errors.New("can't read the cache folder")
		}
		if i.Files > 0 {
			p.add(i)
		}
	}
	return p, nil
}

// owned is everything romance keeps in its data folder. Only these are ever
// deleted: -data may point at a folder that holds other things too.
var owned = []struct{ path, name, note string }{
	{"config.toml", "Configuration", "Your library folder, address and source keys"},
	{"games", "Games", "Artwork and description choices, and their history"},
	{"art", "Artwork and manuals", "Found, imported and uploaded"},
	{"sets", "Sets", ""},
	{"collections", "Sets from an earlier version", ""},
	{"devices", "Devices", "Their cards are left as they are"},
	{"frontends", "Frontends", "The ones you designed or added"},
	{"themes", "Themes", "The ones you added"},
	{"settings.json", "Settings", "Your chosen theme"},
	{"batches", "Unfinished artwork searches", ""},
	{"cache", "Cached files", "Lists downloaded from LaunchBox and libretro"},
	{"romance.log", "Log", ""},
}

// Everything lists all of romance's own files.
func Everything(dataDir string) (*Plan, error) {
	es, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, errors.New("can't read the data folder")
	}
	p := &Plan{}
	known := map[string]bool{}
	for _, o := range owned {
		known[o.path] = true
		full := filepath.Join(dataDir, o.path)
		i := Item{Name: o.name, Note: o.note, Path: o.path}
		if i.Files, i.Size, err = measure(full); err != nil {
			return nil, fmt.Errorf("can't read %s in the data folder", o.path)
		}
		if i.Files == 0 {
			continue
		}
		if fi, err := os.Lstat(full); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			i.Note = "This is a link. Only the link is deleted, not what it points to"
		}
		p.add(i, i.Note)
		if o.path == "romance.log" { // it may grow while the user reads the preview
			p.sum = p.sum[:len(p.sum)-1]
		}
	}
	for _, e := range es {
		if !known[e.Name()] {
			p.Kept = append(p.Kept, e.Name())
		}
	}
	return p, nil
}

// DeleteEverything deletes what Everything lists. romance must not be using
// the folder. It goes on after a failure and returns what couldn't be deleted.
func DeleteEverything(dataDir string) (problems []string) {
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return []string{"The data folder couldn't be opened, so nothing was deleted."}
	}
	defer root.Close()
	for _, o := range owned {
		if err := root.RemoveAll(o.path); err != nil {
			reason := err.Error()
			var pe *fs.PathError
			if errors.As(err, &pe) {
				reason = pe.Err.Error()
			}
			problems = append(problems, fmt.Sprintf("%s couldn't be deleted: %s. Delete it yourself.", path.Join(filepath.ToSlash(dataDir), o.path), reason))
		}
	}
	return problems
}
