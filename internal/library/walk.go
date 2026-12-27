package library

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"romance/internal/store"
)

// entry is a game found on disk, before it is matched with stored data.
type entry struct {
	path   string // relative to the ROM root
	isDir  bool
	launch string
	files  []store.File
	issues []store.Issue // with the names inside its .cue and .m3u files
}

var ignoredExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true, ".svg": true,
	".txt": true, ".xml": true, ".nfo": true, ".dat": true, ".pdf": true, ".md": true, ".html": true, ".url": true,
	".sav": true, ".srm": true, ".state": true, ".auto": true, ".rtc": true, ".bak": true, ".old": true,
	".mp4": true, ".mkv": true, ".avi": true, ".db": true, ".ini": true, ".cfg": true, ".opt": true,
	".ips": true, ".bps": true, ".ups": true, ".tmp": true, ".part": true, ".crdownload": true,
}

// Folders that hold frontend data rather than games.
var ignoredDirs = map[string]bool{"media": true, "images": true, "videos": true, "manuals": true, "downloaded_media": true}

// Mega Drive games can end in .md, which is Markdown anywhere else.
var (
	mdSystems = map[string]bool{"genesis": true, "sega32x": true, "segacd": true}
	mdText    = regexp.MustCompile(`^(readme|license|licence|changelog|changes|notes|credits|contributing)\b`)
)

// Games for these systems are often folders of loose files, which would each
// look like a game. Only these single files are used; the rest is reported.
var singleFiles = map[string][]string{
	"dos":     {".zip", ".7z", ".dosz", ".iso", ".img", ".chd", ".cue", ".bin", ".m3u"},
	"pc":      {".zip", ".7z", ".dosz", ".iso", ".img", ".chd", ".cue", ".bin", ".m3u"},
	"scummvm": {".zip", ".7z"},
	"wiiu":    {".wua", ".wud", ".wux", ".wuhb"},
	"ps3":     {".iso", ".pkg"},
	"psvita":  {".vpk", ".pkg", ".zip", ".psvita"},
}

// loose reports whether a file is part of a game made of loose files.
func (w *walker) loose(name string) bool {
	return singleFiles[w.system] != nil && !w.isROM(name) && !ignoredExt[strings.ToLower(path.Ext(name))]
}

// looseGame reports whether a folder holds such a game, at any depth.
func (w *walker) looseGame(rel string) bool {
	found := false
	filepath.WalkDir(filepath.Join(w.root, filepath.FromSlash(rel)), func(_ string, d fs.DirEntry, err error) error {
		switch {
		case err != nil: // walk reports it
			return nil
		case strings.HasPrefix(d.Name(), ".") || d.IsDir() && ignoredDirs[strings.ToLower(d.Name())]:
			if d.IsDir() {
				return fs.SkipDir
			}
		case !d.IsDir() && w.loose(d.Name()):
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func (w *walker) isROM(name string) bool {
	l := strings.ToLower(name)
	if exts := singleFiles[w.system]; exts != nil {
		return slices.Contains(exts, path.Ext(l))
	}
	if path.Ext(l) == ".md" {
		return mdSystems[w.system] && !mdText.MatchString(l)
	}
	return strings.HasSuffix(l, ".p8.png") || !ignoredExt[path.Ext(l)]
}

var (
	cueFile = regexp.MustCompile(`(?im)^\s*FILE\s+(?:"([^"\r\n]+)"|(\S+))`)
	discTag = regexp.MustCompile(`(?i)\s*[\(\[]\s*(disc|disk|cd|side)\s*[0-9a-d]+(\s*of\s*\d+)?\s*[\)\]]`)
	tags    = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
)

// references lists the files named in a .cue or .m3u.
func references(abs string) []string {
	b, err := os.ReadFile(abs)
	if err != nil || len(b) > 1<<20 {
		return nil
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	var out []string
	if strings.EqualFold(filepath.Ext(abs), ".cue") {
		for _, m := range cueFile.FindAllStringSubmatch(text, -1) {
			out = append(out, m[1]+m[2])
		}
		return out
	}
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(l); l != "" && l[0] != '#' {
			out = append(out, strings.ReplaceAll(l, `\`, "/"))
		}
	}
	return out
}

// listing is one directory: its visible files by name, and its folders.
type listing struct {
	files map[string]store.File
	names []string
	dirs  []string
}

func (w *walker) list(rel string) (listing, error) {
	l := listing{files: map[string]store.File{}}
	des, err := os.ReadDir(filepath.Join(w.root, filepath.FromSlash(rel)))
	if err != nil {
		return l, err
	}
	for _, d := range des {
		if strings.HasPrefix(d.Name(), ".") {
			continue
		}
		// Follow symlinked files, but not symlinked folders, which could loop.
		fi, err := os.Stat(filepath.Join(w.root, filepath.FromSlash(rel), d.Name()))
		if err != nil {
			w.problem(path.Join(rel, d.Name()) + ": " + reason(err))
			continue
		}
		switch {
		case fi.Mode().IsRegular():
			l.files[d.Name()] = store.File{Path: path.Join(rel, d.Name()), Size: fi.Size(), MTime: fi.ModTime().UTC()}
			l.names = append(l.names, d.Name())
		case d.IsDir() && !ignoredDirs[strings.ToLower(d.Name())]:
			l.dirs = append(l.dirs, d.Name())
		}
	}
	return l, nil
}

type walker struct {
	root     string
	system   string // ID of the system whose folder is being read
	problems []string
	failed   []string // folders that could not be read
}

func (w *walker) problem(s string) { w.problems = append(w.problems, s) }

func byExt(names []string, ext string) []string {
	var out []string
	for _, n := range names {
		if strings.EqualFold(path.Ext(n), ext) {
			out = append(out, n)
		}
	}
	return out
}

// mainFile picks the file to launch if this folder is a single game.
func mainFile(l listing) string {
	if m := byExt(l.names, ".m3u"); len(m) == 1 {
		return m[0]
	} else if len(m) > 1 {
		return ""
	}
	cues := byExt(l.names, ".cue")
	if len(cues) == 0 {
		return ""
	}
	// Several discs of one game share a name once the disc number and tags go.
	base := func(n string) string {
		n = strings.TrimSuffix(n, path.Ext(n))
		return strings.ToLower(tags.ReplaceAllString(discTag.ReplaceAllString(n, ""), ""))
	}
	for _, c := range cues[1:] {
		if base(c) != base(cues[0]) {
			return ""
		}
	}
	return cues[0]
}

// walk finds the games in a folder. top is false below the system folder.
func (w *walker) walk(rel string, top bool) ([]entry, error) {
	l, err := w.list(rel)
	if err != nil {
		return nil, err
	}
	if !top {
		if m := mainFile(l); m != "" {
			return []entry{w.discFolder(rel, m, l)}, nil
		}
	}
	var out []entry
	used := map[string]bool{}
	// Playlists first, so that discs they mention are not listed separately.
	for _, ext := range []string{".m3u", ".cue"} {
		for _, n := range byExt(l.names, ext) {
			if used[n] {
				continue
			}
			e := entry{path: path.Join(rel, n), launch: path.Join(rel, n)}
			w.collect(&e, rel, n, l, used)
			out = append(out, e)
		}
	}
	for _, n := range l.names {
		if !used[n] && w.isROM(n) {
			p := path.Join(rel, n)
			out = append(out, entry{path: p, launch: p, files: []store.File{l.files[n]}})
		} else if top && !used[n] && w.loose(n) {
			w.problem(path.Join(rel, n) + ": skipped, because this system needs each game in a single file, such as " + singleFiles[w.system][0])
		}
	}
	for _, d := range l.dirs {
		if top && singleFiles[w.system] != nil && w.looseGame(path.Join(rel, d)) {
			w.problem(path.Join(rel, d) + ": skipped, because it holds loose game files. This system needs each game in a single file, such as " + singleFiles[w.system][0])
			continue
		}
		sub, err := w.walk(path.Join(rel, d), false)
		if err != nil {
			w.problem(path.Join(rel, d) + ": " + reason(err))
			w.failed = append(w.failed, path.Join(rel, d))
			continue
		}
		out = append(out, sub...)
	}
	return out, nil
}

// collect adds a loose .cue or .m3u and everything it refers to.
func (w *walker) collect(e *entry, rel, name string, l listing, used map[string]bool) {
	if used[name] {
		return
	}
	used[name] = true
	e.files = append(e.files, l.files[name])
	refs := references(filepath.Join(w.root, filepath.FromSlash(rel), name))
	e.issues = append(e.issues, w.checkRefs(rel, name, refs, l, false)...)
	for _, ref := range refs {
		actual, _ := find(ref, l)
		if actual == "" {
			continue
		}
		if ext := strings.ToLower(path.Ext(actual)); ext == ".cue" || ext == ".m3u" {
			w.collect(e, rel, actual, l, used)
		} else if !used[actual] {
			used[actual] = true
			e.files = append(e.files, l.files[actual])
		}
	}
}

// find resolves a reference to a file in a folder, whose name may differ in
// letter case.
func find(ref string, l listing) (actual string, exact bool) {
	if _, ok := l.files[ref]; ok {
		return ref, true
	}
	for _, n := range l.names {
		if strings.EqualFold(n, ref) {
			return n, false
		}
	}
	return "", false
}

// checkRefs reports what is wrong with the names inside a .cue or .m3u. Each
// type is reported once, however many files it affects. whole says the folder
// is a single game.
func (w *walker) checkRefs(rel, name string, refs []string, l listing, whole bool) []store.Issue {
	var missing, outside, differ []string
	actual := ""
	for _, ref := range refs {
		if !filepath.IsLocal(filepath.FromSlash(ref)) {
			outside = append(outside, ref)
			continue
		}
		if strings.Contains(ref, "/") {
			if _, err := os.Stat(filepath.Join(w.root, filepath.FromSlash(rel), filepath.FromSlash(ref))); err == nil {
				continue
			}
		}
		switch n, exact := find(ref, l); {
		case n == "":
			missing = append(missing, ref)
		case !exact:
			if differ == nil {
				actual = n
			}
			differ = append(differ, ref)
		}
	}
	more := func(l []string) string {
		if len(l) > 1 {
			return fmt.Sprintf(" The same goes for %d more.", len(l)-1)
		}
		return ""
	}
	p := path.Join(rel, name)
	var out []store.Issue
	if len(missing) > 0 {
		i := store.Issue{Kind: "missing", File: p, Text: fmt.Sprintf("“%s” names “%s”, which isn't there.%s", name, missing[0], more(missing))}
		if n := w.spare(rel, name, missing[0], l, whole); n != "" && len(missing) == 1 {
			i.Fix = fmt.Sprintf("Open “%s” in a text editor and change the name to “%s”, if that is this disc.", name, n)
		}
		out = append(out, i)
	}
	if len(outside) > 0 {
		out = append(out, store.Issue{Kind: "missing", File: p, Text: fmt.Sprintf("“%s” names a file outside its folder: “%s”.%s", name, outside[0], more(outside)),
			Fix: "Put the file in the same folder and use only its name."})
	}
	if len(differ) > 0 {
		out = append(out, store.Issue{Kind: "case", File: p, Text: fmt.Sprintf("“%s” says “%s” but the file is “%s”.%s", name, differ[0], actual, more(differ))})
	}
	return out
}

// spare finds the file that a wrong name probably means: the only one of its
// type that no .cue or .m3u in the folder uses. Among other games, it must also
// be named like the .cue.
func (w *walker) spare(rel, name, ref string, l listing, whole bool) string {
	used := map[string]bool{name: true}
	for _, n := range slices.Concat(byExt(l.names, ".cue"), byExt(l.names, ".m3u")) {
		for _, r := range references(filepath.Join(w.root, filepath.FromSlash(rel), n)) {
			if a, _ := find(r, l); a != "" {
				used[a] = true
			}
		}
	}
	found := ""
	for _, n := range byExt(l.names, path.Ext(ref)) {
		if used[n] || !whole && !strings.EqualFold(stem(n), stem(name)) {
			continue
		}
		if found != "" {
			return "" // don't guess
		}
		found = n
	}
	return found
}

// discFolder builds one game from a whole folder, including subfolders.
func (w *walker) discFolder(rel, main string, l listing) entry {
	e := entry{path: rel, isDir: true, launch: path.Join(rel, main)}
	for _, n := range l.names {
		if ext := strings.ToLower(path.Ext(n)); w.isROM(n) {
			e.files = append(e.files, l.files[n])
			if ext == ".cue" || ext == ".m3u" {
				refs := references(filepath.Join(w.root, filepath.FromSlash(rel), n))
				e.issues = append(e.issues, w.checkRefs(rel, n, refs, l, true)...)
			}
		}
	}
	for _, d := range l.dirs {
		w.addTree(&e, path.Join(rel, d))
	}
	slices.SortFunc(e.files, func(a, b store.File) int { return strings.Compare(a.Path, b.Path) })
	return e
}

func (w *walker) addTree(e *entry, rel string) {
	l, err := w.list(rel)
	if err != nil {
		w.problem(rel + ": " + reason(err))
		return
	}
	for _, n := range l.names {
		if w.isROM(n) {
			e.files = append(e.files, l.files[n])
		}
	}
	for _, d := range l.dirs {
		w.addTree(e, path.Join(rel, d))
	}
}
