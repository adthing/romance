// Package export copies chosen games and artwork to a device's card.
//
// Its main rule is that files romance didn't write are never changed or
// deleted, apart from adding missing details to ES-DE's gamelist.xml.
package export

import (
	"bytes"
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

	"romance/internal/config"
	"romance/internal/romname"
	"romance/internal/store"
	"romance/internal/systems"
)

type Action string

const (
	Add      Action = "add"
	Update   Action = "update"
	Remove   Action = "remove"
	Same     Action = "same"     // already exported
	Present  Action = "present"  // already on the card, not put there by romance
	Conflict Action = "conflict" // left alone, needs the user's attention
	Gone     Action = "gone"     // exported before, but no longer on the card
)

// Op is one step of a plan.
type Op struct {
	Action Action
	Dest   string
	Size   int64
	Reason string
	Game   string
	GameID string
	System string

	src      string // absolute path
	stamp    string // identifies the source
	art      bool
	width    int
	png      bool
	gamelist []byte
	existing string // spelling on the card
}

// Plan is everything an export will do.
type Plan struct {
	Ops      []Op
	Warnings []string
	Notes    []string // worth knowing, but nothing is wrong
	Free     int64
	Total    int64  // size of the card, -1 if unknown
	Token    string // changes whenever the plan does

	games    int
	leave    map[string]string // destinations to remember even if they are gone
	gamelist map[string]map[string]string
}

func (p *Plan) Of(a Action) []Op {
	var out []Op
	for _, o := range p.Ops {
		if o.Action == a {
			out = append(out, o)
		}
	}
	return out
}

func (p *Plan) Bytes() (n int64) {
	for _, o := range p.Ops {
		if o.Action == Add || o.Action == Update {
			n += o.Size
		}
	}
	return
}

// Freed is the space given back by removing files.
func (p *Plan) Freed() (n int64) {
	for _, o := range p.Ops {
		if o.Action == Remove {
			n += o.Size
		}
	}
	return
}

// Fits is false when there is certainly not enough space.
func (p *Plan) Fits() bool { return p.Free < 0 || p.Bytes() <= p.Free+p.Freed() }

// Over is how much too big the export is, or 0 if it fits.
func (p *Plan) Over() int64 {
	if p.Fits() {
		return 0
	}
	return p.Bytes() - p.Free - p.Freed()
}

func (p *Plan) Changes() int {
	return len(p.Of(Add)) + len(p.Of(Update)) + len(p.Of(Remove))
}

func (p *Plan) Games() int { return p.games }

type Exporter struct {
	Cfg *config.Config
	St  *store.Store
	Abs func(string) string // library path to real path
}

// Plan works out an export without changing anything.
func (e *Exporter) Plan(d *store.Device) (*Plan, error) {
	c, p, _, err := e.plan(d)
	if err != nil {
		return nil, err
	}
	c.Close()
	return p, nil
}

func (e *Exporter) plan(d *store.Device) (*card, *Plan, *manifest, error) {
	preset := GetPreset(e.St.FrontendsDir(), d.Preset)
	if preset.Problem != "" {
		return nil, nil, nil, errors.New(preset.Problem)
	}
	if s := Check(e.Cfg, d); !s.OK {
		if s.Setup {
			return nil, nil, nil, errors.New("set up this card first")
		}
		return nil, nil, nil, errors.New(s.Problem)
	}
	c, m, err := openTarget(d)
	if err != nil {
		return nil, nil, nil, err
	}
	games := e.St.GamesIn(d.Sets)
	pl := &planner{e: e, d: d, preset: preset, c: c, m: m, want: map[string]string{}, max: 1 << 62,
		p: &Plan{Free: -1, Total: -1, games: len(games), gamelist: map[string]map[string]string{}}}
	if !d.Zip {
		pl.max, pl.p.Free, pl.p.Total = maxFile(d.Path), freeSpace(d.Path), totalSpace(d.Path)
	}
	if err := pl.run(games); err != nil {
		c.Close()
		return nil, nil, nil, err
	}
	h := sha256.New()
	fmt.Fprintln(h, e.Cfg.LibraryDir())
	if d.Zip {
		pl.zipNotes()
		fmt.Fprintln(h, "zip")
	}
	if l := preset.layout; l != nil {
		fmt.Fprintf(h, "%+v\n", *l)
		if l.Gone == GoneLeave {
			pl.p.leave = pl.want
		}
	}
	for _, o := range pl.p.Ops {
		fmt.Fprintf(h, "%s|%s|%d|%s|%x\n", o.Action, o.Dest, o.Size, o.stamp, o.gamelist)
	}
	pl.p.Token = hex.EncodeToString(h.Sum(nil)[:12])
	return c, pl.p, m, nil
}

// openTarget opens a device's card. For a zip it is an empty one, because
// romance can't see where the zip will be extracted.
func openTarget(d *store.Device) (*card, *manifest, error) {
	if d.Zip {
		return &card{dirs: map[string]map[string]fs.FileInfo{}}, &manifest{}, nil
	}
	c, err := openCard(d.Path)
	if err != nil {
		return nil, nil, err
	}
	m, err := c.manifest()
	if err != nil {
		c.Close()
		return nil, nil, err
	}
	return c, m, nil
}

type planner struct {
	e      *Exporter
	d      *store.Device
	preset Preset
	c      *card
	m      *manifest
	p      *Plan
	want   map[string]string // lowercase destination -> game title
	max    int64
}

func (pl *planner) run(games []*store.Game) error {
	// If the library can't be read, every game would look deselected.
	if len(games) == 0 && len(pl.m.Files) > 0 && len(pl.d.Sets) > 0 {
		pl.p.Warnings = append(pl.p.Warnings, "No games are selected, so everything romance exported to this card will be removed.")
	}
	existing := pl.c.folders(pl.preset.romDir)
	bySystem := map[string][]*store.Game{}
	unsupported := map[string][]*store.Game{}
	for _, g := range games {
		folder := pl.preset.folder(g, existing)
		if folder == "" && pl.preset.layout != nil {
			unsupported[g.System] = append(unsupported[g.System], g)
			continue
		}
		gone := false
		for _, f := range g.Files {
			dest := pl.preset.dest(g, folder, f.Path)
			op := Op{Dest: dest, Size: f.Size, Game: g.Title(), GameID: g.ID, System: g.System, src: pl.e.Abs(f.Path), stamp: fmt.Sprintf("%s|%d|%d", f.Path, f.Size, f.MTime.Unix())}
			fi, err := os.Stat(op.src)
			switch {
			case err != nil:
				pl.keep(op, "the ROM can't be read right now")
				continue
			case fi.Size() != f.Size || !fi.ModTime().Equal(f.MTime):
				pl.keep(op, "the ROM changed since the last scan; scan the library again")
				continue
			}
			pl.add(op)
			gone = gone || pl.p.Ops[len(pl.p.Ops)-1].Action == Gone
		}
		if l := pl.preset.layout; l != nil {
			pl.addLayoutArt(g, l, folder, gone)
			pl.addManual(g, folder, gone)
			continue
		}
		if pl.preset.esde {
			bySystem[g.System] = append(bySystem[g.System], g)
			pl.addManual(g, folder, false)
			for _, k := range store.ArtKinds {
				if a := g.Pick(k); a != nil {
					pl.addArt(g, a, pl.preset.artDest(g, k, folder, path.Ext(a.File)))
				}
			}
			continue
		}
		a := g.Pick(pl.d.ArtKind)
		if a == nil && pl.d.ArtKind != store.BoxArt {
			a = g.Pick(store.BoxArt)
		}
		if a != nil {
			if dest := pl.preset.artDest(g, a.Kind, folder, ".png"); dest != "" {
				pl.addArt(g, a, dest)
			}
		}
	}
	if pl.preset.esde {
		for _, sys := range slices.Sorted(mapKeys(bySystem)) {
			if err := pl.addGamelist(sys, bySystem[sys]); err != nil {
				return err
			}
		}
	}
	pl.warnUnsupported(unsupported)
	pl.removals()
	return nil
}

// addLayoutArt adds the picture for a user's own frontend. If the ROM was moved
// on the card, the picture may have moved with it, so it is left alone too.
func (pl *planner) addLayoutArt(g *store.Game, l *Layout, folder string, gone bool) {
	a := g.Pick(pl.d.ArtKind)
	if a == nil && pl.d.ArtKind != store.BoxArt {
		a = g.Pick(store.BoxArt)
	}
	if a == nil || l.Art == "" {
		return
	}
	dest := pl.preset.artDest(g, a.Kind, folder, pl.preset.artExt(a))
	if gone {
		pl.leave(g, dest)
		return
	}
	pl.addArt(g, a, dest)
}

// leave keeps whatever is at dest, without exporting it.
func (pl *planner) leave(g *store.Game, dest string) {
	if _, taken := pl.want[key(dest)]; !taken {
		pl.want[key(dest)] = g.Title()
	}
}

// addManual adds the chosen manual, if the device wants them and its frontend
// can show them. gone is as for addLayoutArt.
func (pl *planner) addManual(g *store.Game, folder string, gone bool) {
	a, dest := g.Pick(store.Manual), pl.preset.manualDest(g, folder)
	if !pl.d.Manuals || a == nil || dest == "" {
		return
	}
	if gone {
		pl.leave(g, dest)
		return
	}
	src := filepath.Join(pl.e.St.ArtDir(), filepath.FromSlash(a.File))
	op := Op{Dest: dest, Game: g.Title(), GameID: g.ID, System: g.System, src: src, stamp: "manual|" + a.ID}
	fi, err := os.Stat(src)
	if a.File == "" || err != nil {
		pl.keep(op, "the chosen manual isn't downloaded")
		return
	}
	op.Size = fi.Size()
	pl.add(op)
}

// warnUnsupported names the systems this frontend has no folder for, and says
// if that removes games from the card.
func (pl *planner) warnUnsupported(bySystem map[string][]*store.Game) {
	exported := map[string]bool{} // library paths
	for _, w := range pl.m.Files {
		src := w.Src
		for range 2 { // cut the size and time
			src = src[:max(strings.LastIndexByte(src, '|'), 0)]
		}
		exported[src] = true
	}
	for _, sys := range slices.Sorted(mapKeys(bySystem)) {
		n := 0
		for _, g := range bySystem[sys] {
			if slices.ContainsFunc(g.Files, func(f store.File) bool { return exported[f.Path] }) {
				n++
			}
		}
		msg := fmt.Sprintf("%s has no folder for %s, so its games are skipped (%d selected).", pl.preset.Name, systems.Name(sys), len(bySystem[sys]))
		if n > 0 {
			msg += fmt.Sprintf(" Those exported earlier will be removed from the card (%d).", n)
		}
		pl.p.Warnings = append(pl.p.Warnings, msg)
	}
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// keep reports a file that can't be exported, and protects any copy of it
// already on the card from removal.
func (pl *planner) keep(op Op, reason string) {
	op.Action, op.Reason = Conflict, reason
	pl.want[key(op.Dest)] = op.Game
	pl.p.Ops = append(pl.p.Ops, op)
}

func (pl *planner) addArt(g *store.Game, a *store.Candidate, dest string) {
	src := filepath.Join(pl.e.St.ArtDir(), filepath.FromSlash(a.File))
	op := Op{Dest: dest, Game: g.Title(), GameID: g.ID, System: g.System, src: src, stamp: fmt.Sprintf("art|%s|%d", a.ID, pl.preset.artWidth), art: true, width: pl.preset.artWidth, png: pl.preset.png}
	fi, err := os.Stat(src)
	if a.File == "" || err != nil {
		pl.keep(op, "the chosen image isn't downloaded")
		return
	}
	op.Size = fi.Size()
	pl.add(op)
}

// add decides what to do for one file.
func (pl *planner) add(op Op) {
	if reserved(op.Dest) {
		pl.keep(op, "romance keeps its own files in this folder")
		return
	}
	if why := badName(op.Dest); why != "" {
		pl.keep(op, why)
		return
	}
	if op.Size > pl.max {
		pl.keep(op, "larger than 4 GB, which FAT32 can't store")
		return
	}
	if other, taken := pl.want[key(op.Dest)]; taken {
		op.Action, op.Reason = Conflict, "“"+other+"” already uses this name"
		pl.p.Ops = append(pl.p.Ops, op)
		return
	}
	pl.want[key(op.Dest)] = op.Game
	name, fi := pl.c.resolve(op.Dest)
	op.existing = name
	w, ours := pl.m.Files[key(op.Dest)]
	switch {
	case fi == nil && ours && pl.preset.layout != nil && pl.preset.layout.Gone == GoneLeave:
		op.Action = Gone
	case fi == nil:
		op.Action = Add
	case !fi.Mode().IsRegular():
		op.Action, op.Reason = Conflict, "something else is in the way"
	case ours && w.untouched(fi):
		op.Action = Update
		if w.Src == op.stamp {
			op.Action = Same
		}
	case ours:
		op.Action, op.Reason = Conflict, "changed on the card since the last export"
	case pl.identical(op, name, fi):
		op.Action = Present
	default:
		op.Action, op.Reason = Conflict, "a different file is already there"
	}
	pl.p.Ops = append(pl.p.Ops, op)
}

// identical compares a file romance didn't write with the one it would.
func (pl *planner) identical(op Op, name string, fi fs.FileInfo) bool {
	if op.art && op.width > 0 {
		return false
	}
	if fi.Size() != op.Size {
		return false
	}
	a, err := os.Open(op.src)
	if err != nil {
		return false
	}
	defer a.Close()
	b, err := pl.c.root.Open(name)
	if err != nil {
		return false
	}
	defer b.Close()
	// Compare samples of big files; reading whole discs would take minutes.
	const chunk, parts = 256 << 10, 9
	if op.Size <= chunk*parts {
		return sameBytes(a, b)
	}
	for i := range int64(parts) {
		off := (op.Size - chunk) * i / (parts - 1)
		if !sameBytes(io.NewSectionReader(a, off, chunk), io.NewSectionReader(b, off, chunk)) {
			return false
		}
	}
	return true
}

func sameBytes(a, b io.Reader) bool {
	x, err1 := io.ReadAll(a)
	y, err2 := io.ReadAll(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

func (pl *planner) removals() {
	for _, k := range slices.Sorted(mapKeys(pl.m.Files)) {
		if _, wanted := pl.want[k]; wanted {
			continue
		}
		w := pl.m.Files[k]
		name, fi := pl.c.resolve(w.Path)
		if fi == nil {
			continue
		}
		op := Op{Action: Remove, Dest: w.Path, Size: w.Size, existing: name}
		if !w.untouched(fi) {
			op.Action, op.Reason = Conflict, "no longer selected, but changed on the card, so it is kept"
		}
		pl.p.Ops = append(pl.p.Ops, op)
	}
}

// badName explains why FAT can't store a path.
func badName(p string) string {
	// This comes first because it says what is wrong: Windows also calls a name
	// with a : unsafe.
	for part := range strings.SplitSeq(p, "/") {
		if why := romname.CardProblem(part); why != "" {
			return why
		}
	}
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return "the name isn't safe to use"
	}
	return ""
}
