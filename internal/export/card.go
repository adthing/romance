package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"romance/internal/config"
	"romance/internal/store"
)

const (
	metaDir      = ".romance"
	cardFile     = metaDir + "/card.json"
	manifestFile = metaDir + "/manifest.json"
	tmpDir       = metaDir + "/tmp"
)

type cardInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// written records a file romance put on the card.
type written struct {
	Path  string    `json:"path"`
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime"`
	Src   string    `json:"src"` // identifies the source, to notice updates
}

type manifest struct {
	Files map[string]written `json:"files"` // by lowercase path
	Dirs  map[string]bool    `json:"dirs"`  // folders romance created
	// Gamelist remembers the values written, so edits made in ES-DE are kept.
	Gamelist map[string]map[string]string `json:"gamelist,omitempty"`
}

// card is an opened export target. FAT ignores letter case, so lookups do too,
// even when the target is an ordinary folder.
type card struct {
	root *os.Root                          // nil for a zip, which is planned like an empty card
	dirs map[string]map[string]fs.FileInfo // lowercase folder -> lowercase name
}

func key(p string) string { return strings.ToLower(p) }

func openCard(dir string) (*card, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s doesn't exist. Is the card inserted?", dir)
		}
		return nil, fmt.Errorf("can't open %s: %w", dir, unwrapPath(err))
	}
	return &card{root: r, dirs: map[string]map[string]fs.FileInfo{}}, nil
}

func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func (c *card) Close() {
	if c.root != nil {
		c.root.Close()
	}
}

// list reads a folder once. p must use the card's own spelling.
func (c *card) list(p string) map[string]fs.FileInfo {
	k := key(p)
	if l, ok := c.dirs[k]; ok {
		return l
	}
	l := map[string]fs.FileInfo{}
	if c.root == nil {
		return l
	}
	if f, err := c.root.Open(p); err == nil {
		if es, err := f.ReadDir(-1); err == nil {
			for _, e := range es {
				if fi, err := e.Info(); err == nil {
					l[key(e.Name())] = fi
				}
			}
		}
		f.Close()
	}
	c.dirs[k] = l
	return l
}

// resolve rewrites p with the spelling already used on the card. fi is nil if
// it doesn't exist.
func (c *card) resolve(p string) (string, fs.FileInfo) {
	cur := "."
	var fi fs.FileInfo
	parts := strings.Split(p, "/")
	for i, part := range parts {
		fi = c.list(cur)[key(part)]
		if fi == nil {
			return path.Join(append([]string{cur}, parts[i:]...)...), nil
		}
		cur = path.Join(cur, fi.Name())
		if i < len(parts)-1 && !fi.IsDir() {
			return p, fi // a file where a folder is needed
		}
	}
	return cur, fi
}

func (c *card) folders(p string) []string {
	var out []string
	p, fi := c.resolve(p)
	if fi == nil {
		return nil
	}
	for _, e := range c.list(p) {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func (c *card) readJSON(p string, v any) error {
	b, err := c.root.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// write replaces a file by way of a temporary one on the same card.
func (c *card) write(p string, b []byte) error {
	if err := c.root.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	tmp := tmpDir + "/" + store.NewID()
	f, err := c.root.Create(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = c.root.Rename(tmp, p)
	}
	if err != nil {
		c.root.Remove(tmp)
	}
	return err
}

func (c *card) writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return c.write(p, b)
}

func (c *card) manifest() (*manifest, error) {
	m := &manifest{}
	err := c.readJSON(manifestFile, m)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("the list of exported files on this card is damaged, so it isn't safe to continue. " +
			"Remove .romance/manifest.json from the card to start over; nothing already there will then be deleted")
	}
	if m.Files == nil {
		m.Files = map[string]written{}
	}
	if m.Dirs == nil {
		m.Dirs = map[string]bool{}
	}
	if m.Gamelist == nil {
		m.Gamelist = map[string]map[string]string{}
	}
	return m, nil
}

// CardState describes what is at a device's path.
type CardState struct {
	OK      bool   // the right card, ready to export
	Setup   bool   // nothing wrong, but it must be set up first
	Known   string // name of an ID already on the card
	Problem string
	Mounted bool // the path is a separate drive
	Free    int64
	Total   int64 // -1 if unknown
}

// Check looks at a device's path without changing anything.
func Check(cfg *config.Config, d *store.Device) CardState {
	var s CardState
	if d.Zip {
		return CardState{OK: true, Free: -1, Total: -1}
	}
	if err := checkPath(cfg, d.Path); err != nil {
		s.Problem = err.Error()
		return s
	}
	c, err := openCard(d.Path)
	if err != nil {
		s.Problem = err.Error()
		return s
	}
	defer c.Close()
	s.Mounted, s.Free, s.Total = isMount(d.Path), freeSpace(d.Path), totalSpace(d.Path)
	var info cardInfo
	err = c.readJSON(cardFile, &info)
	switch {
	case err != nil && !errors.Is(err, os.ErrNotExist):
		s.Problem = "the romance ID file on this card is damaged"
	case d.CardID == "" && info.ID == "":
		s.Setup = true
	case d.CardID == "":
		s.Setup, s.Known = true, info.Name
	case info.ID == "":
		s.Problem = "this isn't the card you set up, or the card isn't mounted"
	case info.ID != d.CardID:
		s.Problem = "this is a different card: “" + info.Name + "”"
	default:
		s.OK = true
	}
	return s
}

func checkPath(cfg *config.Config, p string) error {
	if !filepath.IsAbs(p) {
		return errors.New("the path must be a full path, such as " + config.ExampleCard())
	}
	if isSystemRoot(p) {
		return errors.New("the path can't be the root of your system")
	}
	if config.Overlaps(p, cfg.DataDir) {
		return errors.New("the path must be outside romance's data folder")
	}
	if lib := cfg.LibraryDir(); lib != "" && config.Overlaps(p, lib) {
		return errors.New("the path must be outside your ROM library")
	}
	return nil
}

// isSystemRoot reports whether p is / or, on Windows, the drive Windows is on.
// Other drives' roots are where cards appear.
func isSystemRoot(p string) bool {
	vol := filepath.VolumeName(p)
	return filepath.Clean(p) == vol+string(filepath.Separator) && (vol == "" || strings.EqualFold(vol, os.Getenv("SystemDrive")))
}

// Setup marks a card as belonging to a device.
func Setup(cfg *config.Config, st *store.Store, id string) error {
	d, ok := st.Device(id)
	if !ok {
		return store.ErrNotFound
	}
	if s := Check(cfg, d); !s.Setup {
		if s.OK {
			return nil
		}
		return errors.New(s.Problem)
	}
	c, err := openCard(d.Path)
	if err != nil {
		return err
	}
	defer c.Close()
	var info cardInfo
	if c.readJSON(cardFile, &info) == nil && info.ID != "" {
		for _, o := range st.Devices() {
			if o.CardID == info.ID && o.ID != d.ID {
				return fmt.Errorf("this card is already used by “%s”", o.Name)
			}
		}
	} else {
		info = cardInfo{ID: store.NewID(), Name: d.Name}
		if err := c.root.MkdirAll(metaDir, 0o755); err != nil {
			return fmt.Errorf("can't write to the card: %w", unwrapPath(err))
		}
		if err := c.writeJSON(cardFile, info); err != nil {
			return fmt.Errorf("can't write to the card: %w", unwrapPath(err))
		}
	}
	_, err = st.UpdateDevice(id, func(d *store.Device) error { d.CardID = info.ID; return nil })
	return err
}

// sameTime allows for FAT's two-second steps, and for its lack of time zones:
// another computer may show the same file shifted by whole quarter-hours.
func sameTime(a, b time.Time) bool {
	d := a.Sub(b).Abs()
	if d > 26*time.Hour {
		return false
	}
	r := d % (15 * time.Minute)
	return r <= 2*time.Second || r >= 15*time.Minute-2*time.Second
}

func (w written) untouched(fi fs.FileInfo) bool {
	return fi.Mode().IsRegular() && fi.Size() == w.Size && sameTime(fi.ModTime(), w.MTime)
}
