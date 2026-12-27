package store

import (
	"maps"
	"path"
	"slices"
	"strings"
	"time"
)

// Kinds of candidate. Meta candidates carry text instead of an image, and
// manuals are PDFs.
const (
	BoxArt     = "boxart"
	Screenshot = "screenshot"
	TitleShot  = "title"
	Logo       = "logo"
	Manual     = "manual"
	MetaKind   = "meta"
)

// ArtKinds lists the image kinds in display order.
var ArtKinds = []string{BoxArt, Screenshot, TitleShot, Logo}

func KindName(k string) string {
	switch k {
	case BoxArt:
		return "Box art"
	case Screenshot:
		return "Screenshot"
	case TitleShot:
		return "Title screen"
	case Logo:
		return "Logo"
	case Manual:
		return "Manual"
	case MetaKind:
		return "Description"
	}
	return k
}

// File is one file of a game, relative to the ROM root.
type File struct {
	Path  string    `json:"path"`
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime"`
}

type Hashes struct {
	Key  string `json:"key"` // size and time of the file these belong to
	CRC  string `json:"crc"`
	MD5  string `json:"md5"`
	SHA1 string `json:"sha1"`
}

// Identity is what a ROM was recognised as by its content.
type Identity struct {
	Key  string         `json:"key"` // as in Hashes
	Name string         `json:"name"`
	IDs  map[string]int `json:"ids,omitempty"` // source ID -> the game's number there
}

type Meta struct {
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
	Developer   string  `json:"developer,omitempty"`
	Publisher   string  `json:"publisher,omitempty"`
	Genre       string  `json:"genre,omitempty"`
	Released    string  `json:"released,omitempty"` // YYYY-MM-DD, or a prefix of it
	Players     string  `json:"players,omitempty"`
	Rating      float64 `json:"rating,omitempty"` // 0 to 1
}

// Candidate is one result a user can pick. Candidates are never deleted.
type Candidate struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Source  string    `json:"source"`
	Title   string    `json:"title,omitempty"`
	Region  string    `json:"region,omitempty"`
	URL     string    `json:"url,omitempty"`  // without credentials
	File    string    `json:"file,omitempty"` // relative to the art folder, once downloaded
	Origin  string    `json:"origin,omitempty"`
	Meta    *Meta     `json:"meta,omitempty"`
	FoundAt time.Time `json:"found_at"`
}

type Selection struct {
	Kind      string    `json:"kind"`
	Candidate string    `json:"candidate"` // empty means "none"
	At        time.Time `json:"at"`
}

// Lookup remembers that a scraper was asked, including when it found nothing.
type Lookup struct {
	At      time.Time `json:"at"`
	Found   bool      `json:"found"`
	Manuals bool      `json:"manuals,omitempty"` // manuals were to be downloaded too
}

// Issue is something wrong with a game's files. Its kinds are listed in the
// library package.
type Issue struct {
	Kind  string `json:"kind"`
	File  string `json:"file"` // relative to the ROM root
	Text  string `json:"text"`
	Fix   string `json:"fix,omitempty"`   // what to do, if it is more than the kind says
	Other string `json:"other,omitempty"` // ID of the other game, if it is about two
}

// Key tells a game's issues apart, so that one can be ignored.
func (i Issue) Key() string {
	if i.Other != "" {
		return i.Kind + "|" + i.Other
	}
	return i.Kind + "|" + i.Text
}

// Game is one entry in the library: a file, or a folder holding a multi-disc game.
type Game struct {
	ID      string    `json:"id"`
	System  string    `json:"system"`
	Folder  string    `json:"folder"` // system folder name
	Path    string    `json:"path"`   // relative to the ROM root, always with slashes
	IsDir   bool      `json:"is_dir,omitempty"`
	Launch  string    `json:"launch"` // file the emulator opens, relative to the ROM root
	Files   []File    `json:"files"`
	Quick   string    `json:"quick"`
	Issues  []Issue   `json:"issues,omitempty"`  // found by the last scan
	Ignored []string  `json:"ignored,omitempty"` // keys of issues the user doesn't want to see
	Checked int       `json:"checked,omitempty"` // version of the checks last run on the files' content
	Missing bool      `json:"missing,omitempty"`
	Added   time.Time `json:"added"`

	Hashes     *Hashes           `json:"hashes,omitempty"`
	Identity   *Identity         `json:"identity,omitempty"`
	Candidates []Candidate       `json:"candidates,omitempty"`
	Selected   map[string]string `json:"selected,omitempty"`
	History    []Selection       `json:"history,omitempty"`
	Lookups    map[string]Lookup `json:"lookups,omitempty"`
	Review     bool              `json:"review,omitempty"`
	Seen       time.Time         `json:"seen,omitzero"` // when the user last dealt with new choices
}

// IsNew reports whether c is one of the choices the user hasn't dealt with yet.
func (g *Game) IsNew(c Candidate) bool {
	return g.Review && c.FoundAt.After(g.Seen) && c.Source != "upload" && c.Source != "edit" && c.Source != "library" && g.Selected[c.Kind] != c.ID
}

// Reviewed marks every choice found so far as seen.
func (g *Game) Reviewed() { g.Review, g.Seen = false, time.Now().UTC() }

// Undecided reports whether a cover or details were found but never chosen.
// Choosing none is a choice too.
func (g *Game) Undecided() bool {
	return slices.ContainsFunc(g.Candidates, func(c Candidate) bool {
		_, chosen := g.Selected[c.Kind]
		return !chosen && (c.Kind == BoxArt || c.Kind == MetaKind)
	})
}

// Base is the ROM name frontends use for artwork: no extension for files, the
// folder name for multi-disc games.
func (g *Game) Base() string {
	b := path.Base(g.Path)
	if g.IsDir {
		return b
	}
	if strings.HasSuffix(strings.ToLower(b), ".p8.png") {
		return b[:len(b)-len(".p8.png")]
	}
	return strings.TrimSuffix(b, path.Ext(b))
}

// Title is the chosen title, or the ROM name.
func (g *Game) Title() string {
	if c := g.Pick(MetaKind); c != nil && c.Meta != nil && c.Meta.Title != "" {
		return c.Meta.Title
	}
	return g.Base()
}

func (g *Game) Size() (n int64) {
	for _, f := range g.Files {
		n += f.Size
	}
	return
}

// LaunchFile returns the file the emulator opens.
func (g *Game) LaunchFile() File {
	for _, f := range g.Files {
		if f.Path == g.Launch {
			return f
		}
	}
	return File{Path: g.Launch}
}

func (g *Game) Candidate(id string) *Candidate {
	if id == "" {
		return nil
	}
	for i := range g.Candidates {
		if g.Candidates[i].ID == id {
			return &g.Candidates[i]
		}
	}
	return nil
}

// Pick returns the selected candidate of a kind, or nil.
func (g *Game) Pick(kind string) *Candidate { return g.Candidate(g.Selected[kind]) }

// Select changes the choice for a kind and records it.
func (g *Game) Select(kind, candidate string) {
	if g.Selected[kind] == candidate {
		return
	}
	if g.Selected == nil {
		g.Selected = map[string]string{}
	}
	g.Selected[kind] = candidate
	g.History = append(g.History, Selection{kind, candidate, time.Now().UTC()})
}

// AddCandidate adds c unless it is already known, and reports whether it did.
func (g *Game) AddCandidate(c Candidate) bool {
	if g.Candidate(c.ID) != nil {
		return false
	}
	if c.FoundAt.IsZero() {
		c.FoundAt = time.Now().UTC()
	}
	g.Candidates = append(g.Candidates, c)
	return true
}

// Clone returns a copy that is safe to modify.
func (g *Game) Clone() *Game {
	n := *g
	n.Files = slices.Clone(g.Files)
	n.Issues, n.Ignored = slices.Clone(g.Issues), slices.Clone(g.Ignored)
	n.Candidates = slices.Clone(g.Candidates)
	n.History = slices.Clone(g.History)
	n.Selected = maps.Clone(g.Selected)
	n.Lookups = maps.Clone(g.Lookups)
	if g.Hashes != nil {
		h := *g.Hashes
		n.Hashes = &h
	}
	if g.Identity != nil {
		i := *g.Identity
		i.IDs = maps.Clone(i.IDs)
		n.Identity = &i
	}
	return &n
}

// Set is a reusable list of games and whole systems. Games in it by themselves
// can be narrowed by a rule and to one version of each. Games the user added are
// always kept.
type Set struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Systems  []string `json:"systems,omitempty"`
	Only     Rule     `json:"only,omitzero"`
	Version  string   `json:"version,omitempty"` // region to prefer when taking one version of each game, empty for all versions
	Games    []string `json:"games,omitempty"`
	Excluded []string `json:"excluded,omitempty"` // taken out of what the set has by itself
}

// Device is an export target.
type Device struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Zip     bool     `json:"zip,omitempty"` // download a zip instead of writing to Path
	Preset  string   `json:"preset"`
	ArtKind string   `json:"art_kind"`
	Manuals bool     `json:"manuals,omitempty"` // copy the chosen manuals too
	Sets    []string `json:"sets,omitempty"`
	CardID  string   `json:"card_id,omitempty"`
}

type Settings struct {
	Theme   string   `json:"theme,omitempty"`
	Ignored []string `json:"ignored,omitempty"` // notes about the library the user doesn't want to see
}
