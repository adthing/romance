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
	"unicode"

	"romance/internal/config"
	"romance/internal/store"
)

type Action string

const (
	Add      Action = "add"
	Update   Action = "update"
	Remove   Action = "remove"
	Same     Action = "same"     // already exported
	Present  Action = "present"  // already on the card, not put there by romance
	Conflict Action = "conflict" // left alone, needs the user's attention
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
	Free     int64
	Total    int64  // size of the card, -1 if unknown
	Token    string // changes whenever the plan does

	games    int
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
	preset, ok := GetPreset(d.Preset)
	if !ok {
		return nil, nil, nil, errors.New("choose a frontend for this device")
	}
	if s := Check(e.Cfg, d); !s.OK {
		if s.Setup {
			return nil, nil, nil, errors.New("set up this card first")
		}
		return nil, nil, nil, errors.New(s.Problem)
	}
	c, err := openCard(d.Path)
	if err != nil {
		return nil, nil, nil, err
	}
	m, err := c.manifest()
	if err != nil {
		c.Close()
		return nil, nil, nil, err
	}
	games := e.St.GamesIn(d.Sets)
	pl := &planner{e: e, d: d, preset: preset, c: c, m: m, want: map[string]string{}, max: maxFile(d.Path),
		p: &Plan{Free: freeSpace(d.Path), Total: totalSpace(d.Path), games: len(games), gamelist: map[string]map[string]string{}}}
	if err := pl.run(games); err != nil {
		c.Close()
		return nil, nil, nil, err
	}
	h := sha256.New()
	for _, o := range pl.p.Ops {
		fmt.Fprintf(h, "%s|%s|%d|%s|%x\n", o.Action, o.Dest, o.Size, o.stamp, o.gamelist)
	}
	pl.p.Token = hex.EncodeToString(h.Sum(nil)[:12])
	return c, pl.p, m, nil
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
	for _, g := range games {
		folder := pl.preset.folder(g, existing)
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
		}
		if pl.preset.esde {
			bySystem[g.System] = append(bySystem[g.System], g)
			for _, k := range store.ArtKinds {
				if a := g.Pick(k); a != nil {
					name := strings.TrimSuffix(path.Base(g.Launch), path.Ext(g.Launch))
					pl.addArt(g, a, path.Join("ES-DE", "downloaded_media", folder, esdeMedia[k], subfolder(g), name+path.Ext(a.File)))
				}
			}
			continue
		}
		a := g.Pick(pl.d.ArtKind)
		if a == nil && pl.d.ArtKind != store.BoxArt {
			a = g.Pick(store.BoxArt)
		}
		if a != nil && !strings.HasSuffix(strings.ToLower(g.Path), ".p8.png") { // these are their own picture
			pl.addArt(g, a, path.Join(pl.preset.romDir, pl.preset.art(g, folder, subfolder(g))))
		}
	}
	if pl.preset.esde {
		for _, sys := range slices.Sorted(mapKeys(bySystem)) {
			if err := pl.addGamelist(sys, bySystem[sys]); err != nil {
				return err
			}
		}
	}
	pl.removals()
	return nil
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
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return "the name isn't safe to use"
	}
	for part := range strings.SplitSeq(p, "/") {
		if strings.ContainsAny(part, `<>:"\|?*`) || strings.ContainsFunc(part, unicode.IsControl) {
			return "the name has a character FAT can't store"
		}
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "FAT can't store names ending in a dot or space"
		}
		if len(part) > 255 {
			return "the name is too long"
		}
	}
	return ""
}
