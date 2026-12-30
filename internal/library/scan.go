// Package library reads the ROM folder. It never writes to it.
package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"romance/internal/artwork"
	"romance/internal/config"
	"romance/internal/store"
	"romance/internal/systems"
)

type Library struct {
	cfg *config.Config
	st  *store.Store

	mu     sync.Mutex
	report Report
}

// Report summarises the last scan.
type Report struct {
	At       time.Time
	Total    int
	Added    int
	Changed  int
	Renamed  int
	Missing  int
	Art      int
	Unknown  []string // folders with files that no system matches
	Problems []string
}

func New(cfg *config.Config, st *store.Store) *Library { return &Library{cfg: cfg, st: st} }

func (l *Library) Report() Report {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.report
}

// Root is the folder that holds the system folders.
func (l *Library) Root() string { return ROMRoot(l.cfg.LibraryDir()) }

// ROMRoot finds the ROM folder inside a library or card.
func ROMRoot(dir string) string {
	if des, err := os.ReadDir(dir); err == nil {
		for _, d := range des {
			if d.IsDir() && strings.EqualFold(d.Name(), "roms") {
				return filepath.Join(dir, d.Name())
			}
		}
	}
	return dir
}

// Abs turns a stored path into a real one.
func (l *Library) Abs(rel string) string { return filepath.Join(l.Root(), filepath.FromSlash(rel)) }

func reason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// Scan brings the store up to date with the folder.
func (l *Library) Scan(ctx context.Context, progress func(done, total int, current string)) (Report, error) {
	r := Report{At: time.Now()}
	if l.cfg.LibraryDir() == "" {
		return r, errors.New("no ROM folder is set. Choose one in Settings")
	}
	root := l.Root()
	tops, err := os.ReadDir(root)
	if err != nil {
		return r, fmt.Errorf("can't read the library: %s", reason(err))
	}

	type found struct {
		entry
		system, folder string
	}
	var all []found
	w := &walker{root: root}
	for _, d := range tops {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		if n := strings.ToLower(d.Name()); n == "bios" || n == "saves" || n == "es-de" || ignoredDirs[n] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return r, err
		}
		sys, ok := systems.Identify(d.Name(), l.cfg.Folders)
		w.system = sys.ID
		es, err := w.walk(d.Name(), true)
		if err != nil {
			w.problem(d.Name() + ": " + reason(err))
			w.failed = append(w.failed, d.Name())
			continue
		}
		if !ok {
			if len(es) > 0 {
				r.Unknown = append(r.Unknown, d.Name())
			}
			continue
		}
		for _, e := range es {
			all = append(all, found{e, sys.ID, d.Name()})
		}
	}
	known := map[string]*store.Game{}
	for _, g := range l.st.Games() {
		known[g.Path] = g
	}
	// An unmounted library looks empty. Don't declare everything missing.
	if len(all) == 0 && len(known) > 0 {
		return r, errors.New("the library looks empty. Is the drive mounted? Nothing was changed")
	}

	onDisk := map[string]bool{}
	for _, f := range all {
		onDisk[f.path] = true
	}
	// Games whose file is gone, by content, so that a rename keeps its choices.
	gone := map[string][]*store.Game{}
	for p, g := range known {
		if !onDisk[p] {
			gone[g.Quick] = append(gone[g.Quick], g)
		}
	}

	var changed []*store.Game
	flush := func(force bool) error {
		if len(changed) == 0 || !force && len(changed) < 500 {
			return nil
		}
		err := l.st.PutGames(changed)
		changed = nil
		return err
	}
	claimed := map[string]bool{}
	for i, f := range all {
		if err := ctx.Err(); err != nil {
			return r, errors.Join(err, flush(true))
		}
		progress(i, len(all), f.path)
		old := known[f.path]
		var content []store.Issue // found by reading the files, which is only done once
		checked := 0
		if old != nil && old.Checked == checkVersion && old.System == f.system && sameFiles(old.Files, f.files) {
			checked = checkVersion
			for _, i := range old.Issues {
				if readsContent(i) {
					content = append(content, i)
				}
			}
		} else if is, err := contentIssues(root, f.system, f.files); err != nil {
			w.problem(f.path + ": " + reason(err))
		} else {
			content, checked = is, checkVersion
		}
		issues := slices.Concat(f.issues, nameIssues(f.system, f.entry), content)
		if old == nil || !sameFiles(old.Files, f.files) {
			quick, err := quickHash(root, f.files)
			if err != nil {
				w.problem(f.path + ": " + reason(err))
				continue
			}
			g := &store.Game{ID: store.HashID(f.path), Path: f.path, Added: time.Now().UTC()}
			switch m := gone[quick]; {
			case old != nil:
				g = old.Clone()
				g.Ignored = nil // it may be another file now
				r.Changed++
			case len(m) == 1 && m[0].System == f.system && !claimed[m[0].ID]:
				g = m[0].Clone()
				claimed[g.ID] = true
				r.Renamed++
			default:
				if _, taken := l.st.Game(g.ID); taken {
					g.ID = store.NewID()
				}
				r.Added++
			}
			g.Files, g.Quick = f.files, quick
			old = g
		} else if old.Missing || old.System != f.system || old.Checked != checked || !slices.Equal(old.Issues, issues) {
			old = old.Clone()
		}
		g := old
		if g != known[f.path] {
			g.Path, g.IsDir, g.Launch = f.path, f.isDir, f.launch
			g.System, g.Folder, g.Missing = f.system, f.folder, false
			g.Issues, g.Checked = issues, checked
		}
		n, err := l.importArt(g, g != known[f.path])
		if err != nil {
			w.problem(f.path + ": artwork: " + reason(err))
		}
		if n != nil {
			g = n
			r.Art++
		}
		if g != known[f.path] {
			changed = append(changed, g)
			if err := flush(false); err != nil {
				return r, err
			}
		}
	}
	for p, g := range known {
		// A folder that could not be read says nothing about its games.
		unreadable := slices.ContainsFunc(w.failed, func(d string) bool { return strings.HasPrefix(p, d+"/") })
		if !onDisk[p] && !claimed[g.ID] && !unreadable {
			r.Missing++
			if !g.Missing {
				g = g.Clone()
				g.Missing = true
				changed = append(changed, g)
			}
		}
	}
	if err := flush(true); err != nil {
		return r, err
	}
	r.Total, r.Problems = len(all), w.problems
	l.mu.Lock()
	l.report = r
	l.mu.Unlock()
	return r, nil
}

func sameFiles(a, b []store.File) bool {
	return slices.EqualFunc(a, b, func(x, y store.File) bool {
		return x.Path == y.Path && x.Size == y.Size && x.MTime.Equal(y.MTime)
	})
}

// quickHash samples the largest file. It is fast enough for big disc images
// and good enough to recognise a renamed or duplicated game.
func quickHash(root string, files []store.File) (string, error) {
	if len(files) == 0 {
		return "", errors.New("no files")
	}
	big := files[0]
	for _, f := range files {
		if f.Size > big.Size {
			big = f
		}
	}
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(big.Path)))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	fmt.Fprintf(h, "%d:", big.Size)
	const chunk, parts = 64 << 10, 5
	if big.Size <= chunk*parts {
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	} else {
		for i := range int64(parts) {
			off := (big.Size - chunk) * i / (parts - 1)
			if _, err := io.Copy(h, io.NewSectionReader(f, off, chunk)); err != nil {
				return "", err
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}

type artFile struct{ kind, abs string }

// libraryArt lists artwork and manuals already stored next to the ROMs.
func (l *Library) libraryArt(g *store.Game) []artFile {
	root := l.Root()
	dir := filepath.Join(root, filepath.FromSlash(path.Dir(g.Path)))
	base, file := g.Base(), path.Base(g.Path)
	out := []artFile{
		{store.BoxArt, filepath.Join(dir, ".media", base+".png")},
		{store.BoxArt, filepath.Join(dir, ".res", file+".png")},
	}
	media := l.cfg.ESDEMedia
	if media == "" {
		for _, p := range []string{"downloaded_media", "ES-DE/downloaded_media"} {
			p = filepath.Join(l.cfg.LibraryDir(), filepath.FromSlash(p))
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				media = p
				break
			}
		}
	}
	if media != "" {
		sub := strings.TrimPrefix(strings.TrimPrefix(path.Dir(g.Path), g.Folder), "/")
		name := strings.TrimSuffix(strings.TrimSuffix(base, ".m3u"), ".cue")
		for _, k := range []struct{ kind, dir string }{
			{store.BoxArt, "covers"}, {store.Screenshot, "screenshots"}, {store.TitleShot, "titlescreens"}, {store.Logo, "marquees"},
		} {
			for _, ext := range []string{".png", ".jpg", ".webp"} {
				out = append(out, artFile{k.kind, filepath.Join(media, g.Folder, k.dir, filepath.FromSlash(sub), name+ext)})
			}
		}
		out = append(out, artFile{store.Manual, filepath.Join(media, g.Folder, "manuals", filepath.FromSlash(sub), name+".pdf")})
	}
	return out
}

// importArt copies artwork and manuals from the library into romance's own folder. It
// returns the changed game, or nil. owned says g may be modified directly.
func (l *Library) importArt(g *store.Game, owned bool) (*store.Game, error) {
	added := false
	for _, a := range l.libraryArt(g) {
		fi, err := os.Stat(a.abs)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > artwork.Limit(a.kind) {
			continue
		}
		origin := fmt.Sprintf("%s|%d|%d", a.abs, fi.Size(), fi.ModTime().Unix())
		if slices.ContainsFunc(g.Candidates, func(c store.Candidate) bool { return c.Origin == origin }) {
			continue
		}
		b, err := os.ReadFile(a.abs)
		if err != nil {
			return changedOr(g, added), err
		}
		id := store.HashID("library", a.kind, artwork.ContentID(b))
		if g.Candidate(id) != nil {
			continue
		}
		file, err := artwork.Save(l.st.ArtDir(), g.ID, a.kind, id, b)
		if err != nil {
			return changedOr(g, added), err
		}
		if !owned {
			g, owned = g.Clone(), true
		}
		g.AddCandidate(store.Candidate{ID: id, Kind: a.kind, Source: "library", Title: filepath.Base(a.abs), File: file, Origin: origin})
		if _, chosen := g.Selected[a.kind]; !chosen {
			g.Select(a.kind, id)
		}
		added = true
	}
	return changedOr(g, added), nil
}

func changedOr(g *store.Game, changed bool) *store.Game {
	if changed {
		return g
	}
	return nil
}

// Duplicates groups present games that look identical, keyed by game ID.
func Duplicates(games []*store.Game) map[string][]*store.Game {
	by := map[string][]*store.Game{}
	for _, g := range games {
		if !g.Missing && g.Size() > 0 { // empty files are a problem of their own
			by[g.Quick] = append(by[g.Quick], g)
		}
	}
	out := map[string][]*store.Game{}
	for _, gs := range by {
		if len(gs) < 2 {
			continue
		}
		for _, g := range gs {
			for _, o := range gs {
				if o != g {
					out[g.ID] = append(out[g.ID], o)
				}
			}
		}
	}
	return out
}
