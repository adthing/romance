package library

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"romance/internal/romname"
	"romance/internal/store"
	"romance/internal/systems"
)

// Level is how much an issue matters. Lower is worse.
type Level int

const (
	Broken Level = iota // the game won't work
	Maybe               // it depends on the emulator or device
	Look                // probably fine
)

// IssueKind describes a type of issue: what it means and how to fix it.
type IssueKind struct {
	ID    string
	Level Level
	Tag   string // a few words for a cover
	Title string
	About string
	Fix   string
}

// IssueKinds lists every type, worst first.
var IssueKinds = []IssueKind{
	{"missing", Broken, "Missing file", "Missing files", "A .cue or .m3u names a file that isn't there, so the game can't load all of its data.",
		"Put the missing file back, or open the .cue or .m3u in a text editor and correct the name."},
	{"damaged", Broken, "Damaged", "Damaged or empty files", "The file is empty, or its content isn't a game for this console.",
		"Replace it with a good copy."},
	{"packed", Broken, "Can't be read", "Files emulators can't read", "The disc image, or part of it, is in a format made for storage.",
		"Unpack .ecm files to .bin with an ECM tool. Turn .ape music back into the .bin or .wav its .cue names."},
	{"console", Broken, "Wrong console", "Games in the wrong console's folder", "The file is for another console, so the emulator for this folder won't open it.",
		"Move it to the right folder."},
	{"short", Maybe, "Cut short", "Files smaller than they should be", "The game says it is bigger than the file, so the end may be missing. It may start and then fail.",
		"Compare it with another copy, or replace it."},
	{"case", Maybe, "Letter case", "Names that differ in capitals", "A .cue or .m3u writes a file's name with other capitals. This fails on devices that care about letter case.",
		"Open the .cue or .m3u in a text editor and copy the file's exact name."},
	{"nocue", Maybe, "No .cue", "Disc images without a .cue", "The .cue tells the emulator what is on the disc. Without one the game may not start, or plays without music.",
		"Put the .cue for this disc beside the .bin. If there is an .m3u, list the .cue in it."},
	{"folder", Maybe, "Folder name", "Folders not named after their game", "NextUI and MinUI start a disc game straight from the list only if its folder has the same name as the .m3u or .cue inside. Otherwise they open the folder.",
		"Rename the folder, not the files inside: your saves are matched by the file's name."},
	{"name", Maybe, "Name", "Names a card can't store", "Memory cards don't allow some names, so these files are skipped when you export.",
		"Rename the file, and change its name in the .cue or .m3u if there is one."},
	{"bad", Look, "Bad dump", "Marked as bad copies", "The [b] in the name means it was copied badly. It may still play well.",
		"Look for a copy without [b], or one marked [!]. If it plays fine, ignore this."},
	{"same", Look, "Identical", "Identical files", "These games look the same. Both are exported if both are selected.",
		"Keep one, or ignore this if you want both."},
}

// Issue is something wrong with a game, ready to show.
type Issue struct {
	store.Issue
	Kind    IssueKind
	Game    *store.Game
	Ignored bool
}

// HowTo is the fix for this one, or for its type.
func (i Issue) HowTo() string {
	if i.Fix != "" {
		return i.Fix
	}
	return i.Kind.Fix
}

// Issues returns the issues of every present game, worst first, by game ID.
// folders says whether a folder must be named after its game, which depends on
// the frontend.
func Issues(games []*store.Game, folders bool) map[string][]Issue {
	dups := Duplicates(games)
	out := map[string][]Issue{}
	for _, g := range games {
		if g.Missing {
			continue
		}
		l := slices.Clone(g.Issues)
		if folders {
			l = append(l, folderIssue(g)...)
		}
		for _, o := range dups[g.ID] {
			l = append(l, store.Issue{Kind: "same", File: g.Path, Text: "Looks identical to " + o.Path + ".", Other: o.ID})
		}
		for _, k := range IssueKinds {
			for _, i := range l {
				if i.Kind == k.ID {
					out[g.ID] = append(out[g.ID], Issue{i, k, g, slices.Contains(g.Ignored, i.Key())})
				}
			}
		}
	}
	return out
}

// folderIssue checks that a disc game's folder is named like the file to open.
// Cards ignore letter case, so this does too.
func folderIssue(g *store.Game) []store.Issue {
	if !g.IsDir {
		return nil
	}
	folder, cues := path.Base(g.Path), 0
	for _, f := range g.Files {
		ext := strings.ToLower(path.Ext(f.Path))
		if path.Dir(f.Path) != g.Path || ext != ".cue" && ext != ".m3u" {
			continue
		}
		if strings.EqualFold(stem(f.Path), folder) {
			return nil
		}
		if ext == ".cue" {
			cues++
		}
	}
	name := path.Base(g.Launch)
	i := store.Issue{Kind: "folder", File: g.Path, Text: fmt.Sprintf("The folder is “%s” but the game inside is “%s”.", folder, name)}
	if cues > 1 && strings.EqualFold(path.Ext(name), ".cue") {
		i.Text = fmt.Sprintf("The folder has %d discs but no .m3u to list them.", cues)
		i.Fix = fmt.Sprintf("Make a text file called “%s.m3u” in the folder, with the name of each .cue on its own line.", folder)
	} else {
		i.Fix = fmt.Sprintf("Rename the folder to “%s”. Leave the files inside as they are, so your saves still match.", stem(name))
	}
	return []store.Issue{i}
}

func stem(p string) string {
	b := path.Base(p)
	return strings.TrimSuffix(b, path.Ext(b))
}

// Consoles whose .bin files are disc images that need a .cue.
var cueSystems = map[string]bool{"psx": true, "segacd": true, "saturn": true, "pcfx": true}

// Consoles that can play files with these extensions. It includes consoles
// whose emulators also play an older one's games. Extensions that several
// unrelated consoles use, such as .bin, are left out.
var extSystems = map[string][]string{
	".nes": {"nes", "fds"}, ".fds": {"fds", "nes"},
	".sfc": {"snes", "sgb"}, ".smc": {"snes", "sgb"},
	".gb": {"gb", "gbc", "sgb", "gba", "snes"}, ".gbc": {"gbc", "gb", "sgb", "gba"}, ".gba": {"gba"},
	".n64": {"n64"}, ".z64": {"n64"}, ".v64": {"n64"}, ".nds": {"nds", "n3ds"}, ".3ds": {"n3ds"}, ".vb": {"virtualboy"}, ".min": {"pokemini"},
	".sms": {"mastersystem", "gamegear", "sg-1000", "genesis"}, ".gg": {"gamegear", "mastersystem", "genesis"}, ".sg": {"sg-1000", "mastersystem", "genesis"},
	".32x": {"sega32x", "genesis"}, ".gen": {"genesis", "sega32x"},
	".pce": {"pcengine", "supergrafx"}, ".sgx": {"supergrafx", "pcengine"},
	".ngp": {"ngp", "ngpc"}, ".ngc": {"ngpc", "ngp"}, ".ws": {"wonderswan", "wonderswancolor"}, ".wsc": {"wonderswancolor", "wonderswan"},
	".lnx": {"atarilynx"}, ".a26": {"atari2600", "atari7800"}, ".a52": {"atari5200"}, ".a78": {"atari7800"},
}

// nameIssues finds what can be told from a game's file names and sizes.
func nameIssues(system string, e entry) []store.Issue {
	var out []store.Issue
	add := func(kind, file, text, fix string) {
		out = append(out, store.Issue{Kind: kind, File: file, Text: text, Fix: fix})
	}
	listed := map[string]bool{} // folders with a .cue
	for _, f := range e.files {
		if strings.EqualFold(path.Ext(f.Path), ".cue") {
			listed[path.Dir(f.Path)] = true
		}
	}
	noCue := false
	for _, f := range e.files {
		name, ext := path.Base(f.Path), strings.ToLower(path.Ext(f.Path))
		if home := extSystems[ext]; system != "" && home != nil && !slices.Contains(home, system) {
			to := systems.Name(home[0])
			add("console", f.Path, fmt.Sprintf("“%s” is a %s game, but it is in the %s folder.", name, to, systems.Name(system)), "Move it to the "+to+" folder.")
		}
		switch ext {
		case ".ecm":
			add("packed", f.Path, "“"+name+"” is compressed.", "Unpack it with an ECM tool, which gives “"+strings.TrimSuffix(name, path.Ext(name))+"”.")
		case ".ape":
			add("packed", f.Path, "“"+name+"” holds music that emulators can't play.", "Turn it back into the .bin or .wav that the disc's .cue names. If there is no .cue, look for another copy.")
		case ".bin":
			if cueSystems[system] && !listed[path.Dir(f.Path)] && !noCue {
				noCue = true // one is enough for a disc of many tracks
				add("nocue", f.Path, "“"+name+"” has no .cue.", "")
			}
		}
	}
	// The game's own name first, then the files inside its folder.
	names := []string{e.path}
	if e.isDir {
		for _, f := range e.files {
			names = append(names, f.Path)
		}
	}
	for _, p := range names {
		if why := romname.CardProblem(path.Base(p)); why != "" {
			add("name", p, "“"+path.Base(p)+"”: "+why+".", "")
		}
	}
	base := path.Base(e.path)
	if !e.isDir {
		base = stem(base)
	}
	if romname.BadDump(base) {
		add("bad", e.path, "The name is marked [b].", "")
	}
	return out
}

// checkVersion goes up when contentIssues changes, so that games are read again.
const checkVersion = 1

// readsContent reports whether an issue comes from contentIssues.
func readsContent(i store.Issue) bool { return i.Kind == "damaged" || i.Kind == "short" }

// contentIssues reads the start of each file, where many consoles' games
// describe themselves. It is slow on network drives, so results are kept until
// the file changes.
func contentIssues(root, system string, files []store.File) ([]store.Issue, error) {
	var out []store.Issue
	for _, f := range files {
		name := path.Base(f.Path)
		if f.Size == 0 {
			out = append(out, store.Issue{Kind: "damaged", File: f.Path, Text: "“" + name + "” is empty."})
			continue
		}
		check := headerCheck(system, strings.ToLower(path.Ext(name)))
		if check == nil {
			continue
		}
		b, err := head(filepath.Join(root, filepath.FromSlash(f.Path)))
		if err != nil {
			return nil, err
		}
		ok, want := check(b, f.Size)
		switch {
		case !ok:
			text := "“" + name + "” isn't a game for this console."
			if t := bytes.ToLower(bytes.TrimSpace(b)); bytes.HasPrefix(t, []byte("<!doctype")) || bytes.HasPrefix(t, []byte("<html")) {
				text = "“" + name + "” is a web page, not a game. The download probably failed."
			}
			out = append(out, store.Issue{Kind: "damaged", File: f.Path, Text: text})
		case want > f.Size:
			out = append(out, store.Issue{Kind: "short", File: f.Path, Text: fmt.Sprintf("“%s” is %s, but the game says it is %s.", name, fileSize(f.Size), fileSize(want))})
		}
	}
	return out, nil
}

func fileSize(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	if n%1024 == 0 || n >= 100<<10 {
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

func head(abs string) ([]byte, error) {
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, 1024)
	n, err := io.ReadFull(f, b)
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		err = nil
	}
	return b[:n], err
}

// headerCheck returns a test for a file's first bytes: whether it is a game for
// its console, and the size it claims, or 0. Unlicensed games and homebrew bend
// the rules, so a file only fails if nothing about it looks right.
func headerCheck(system, ext string) func(b []byte, size int64) (ok bool, want int64) {
	switch {
	case ext == ".nes":
		return checkNES
	case ext == ".gb" || ext == ".gbc":
		return checkGB
	case ext == ".gba":
		return checkGBA
	case system == "genesis" && (ext == ".bin" || ext == ".gen" || ext == ".md"):
		return checkGenesis
	}
	return nil
}

func checkNES(b []byte, size int64) (bool, int64) {
	if bytes.HasPrefix(b, []byte("UNIF")) || bytes.HasPrefix(b, []byte("FDS\x1a")) {
		return true, 0
	}
	if len(b) < 16 || !bytes.HasPrefix(b, []byte("NES\x1a")) {
		return false, 0
	}
	prg, chr := int64(b[4]), int64(b[5])
	if b[7]&0x0c == 0x08 { // NES 2.0 has larger sizes
		if b[9]&0x0f == 0x0f || b[9]&0xf0 == 0xf0 {
			return true, 0 // written another way, and very rare
		}
		prg |= int64(b[9]&0x0f) << 8
		chr |= int64(b[9]&0xf0) << 4
	}
	want := 16 + prg<<14 + chr<<13
	if b[6]&4 != 0 {
		want += 512
	}
	return true, want
}

var nintendoLogo = []byte{0xce, 0xed, 0x66, 0x66, 0xcc, 0x0d, 0x00, 0x0b}

func checkGB(b []byte, size int64) (bool, int64) {
	if len(b) < 0x150 {
		return false, 0
	}
	sum := byte(0)
	for _, c := range b[0x134:0x14d] {
		sum -= c + 1
	}
	valid := sum == b[0x14d]
	if !valid && !bytes.Equal(b[0x104:0x10c], nintendoLogo) {
		return false, 0
	}
	if valid && b[0x148] <= 8 {
		return true, 32 << 10 << b[0x148]
	}
	return true, 0
}

func checkGBA(b []byte, size int64) (bool, int64) {
	if len(b) < 0xc0 {
		return false, 0
	}
	sum := byte(0)
	for _, c := range b[0xa0:0xbd] {
		sum -= c
	}
	return b[0xb2] == 0x96 || sum-0x19 == b[0xbd], 0
}

func checkGenesis(b []byte, size int64) (bool, int64) {
	if len(b) < 0x200 {
		return false, 0
	}
	if bytes.Contains(b[0x100:0x120], []byte("SEGA")) || b[8] == 0xaa && b[9] == 0xbb { // the second is a copier's header
		return true, 0
	}
	// Some games don't say SEGA, but all start at an even address in the file.
	start := int64(b[4])<<24 | int64(b[5])<<16 | int64(b[6])<<8 | int64(b[7])
	return start >= 8 && start < size && start%2 == 0, 0
}
