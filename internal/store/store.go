// Package store keeps romance's data as JSON files with an in-memory index.
//
// Values handed out are shared and must not be modified; use the Update
// functions, which work on a copy, save it, then swap it in. The function given
// to Update runs while the store is locked, so it must not call the store.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	dir string

	mu       sync.RWMutex
	games    map[string]*Game
	sorted   []*Game            // nil when stale
	versions map[string][]*Game // nil when stale
	sets     map[string]*Set
	devices  map[string]*Device
	settings Settings
}

func NewID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// HashID derives a stable ID from its parts.
func HashID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:8])
}

func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, games: map[string]*Game{}, sets: map[string]*Set{}, devices: map[string]*Device{}}
	for _, d := range []string{"games", "sets", "devices", "art", "themes", "frontends"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	if err := loadAll(filepath.Join(dir, "games"), func(g *Game) { s.games[g.ID] = g }); err != nil {
		return nil, err
	}
	if err := loadAll(filepath.Join(dir, "sets"), func(c *Set) { s.sets[c.ID] = c }); err != nil {
		return nil, err
	}
	if err := loadAll(filepath.Join(dir, "devices"), func(d *Device) { s.devices[d.ID] = d }); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
		if err := json.Unmarshal(b, &s.settings); err != nil {
			log.Printf("settings.json is damaged, using defaults: %v", err)
		}
	}
	return s, nil
}

func (s *Store) ArtDir() string    { return filepath.Join(s.dir, "art") }
func (s *Store) ThemesDir() string { return filepath.Join(s.dir, "themes") }

// FrontendsDir holds the export layouts users designed.
func (s *Store) FrontendsDir() string { return filepath.Join(s.dir, "frontends") }

// loadAll reads every JSON file under dir in parallel. A damaged file is
// reported and left in place rather than stopping romance.
func loadAll[T any](dir string, add func(*T)) error {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".json") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return err
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	ch := make(chan string)
	for range min(runtime.NumCPU(), 8) {
		wg.Go(func() {
			for p := range ch {
				v := new(T)
				b, err := os.ReadFile(p)
				if err == nil {
					err = json.Unmarshal(b, v)
				}
				if err != nil {
					log.Printf("skipping damaged file %s: %v", p, err)
					continue
				}
				mu.Lock()
				add(v)
				mu.Unlock()
			}
		})
	}
	for _, f := range files {
		ch <- f
	}
	close(ch)
	wg.Wait()
	return nil
}

// WriteJSON replaces a file atomically.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return WriteFile(path, b)
}

// WriteFile replaces a file atomically, creating its folder if needed.
func WriteFile(path string, b []byte) error { return writeFile(path, b, true) }

func writeFile(path string, b []byte, sync bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil && sync {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s *Store) gamePath(id string) string {
	return filepath.Join(s.dir, "games", id[:2], id+".json")
}

func (s *Store) Game(id string) (*Game, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g, ok := s.games[id]
	return g, ok
}

// Games returns every game sorted by title. Do not modify the slice.
func (s *Store) Games() []*Game {
	s.mu.RLock()
	out := s.sorted
	s.mu.RUnlock()
	if out != nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sortLocked()
}

func (s *Store) sortLocked() []*Game {
	if s.sorted == nil {
		type keyed struct {
			k string
			g *Game
		}
		ks := make([]keyed, 0, len(s.games))
		for _, g := range s.games {
			ks = append(ks, keyed{strings.ToLower(g.Title()) + "\x00" + g.Path, g})
		}
		slices.SortFunc(ks, func(a, b keyed) int { return strings.Compare(a.k, b.k) })
		s.sorted = make([]*Game, len(ks))
		for i, k := range ks {
			s.sorted[i] = k.g
		}
	}
	return s.sorted
}

// Versions maps the ID of each game that has several versions to all of them.
// Do not modify it.
func (s *Store) Versions() map[string][]*Game {
	s.mu.RLock()
	out := s.versions
	s.mu.RUnlock()
	if out != nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.versions == nil {
		s.versions = groupVersions(s.sortLocked())
	}
	return s.versions
}

// PutGame saves a new game, or replaces one.
func (s *Store) PutGame(g *Game) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.putLocked(g)
}

// PutGames saves many games without forcing each one to disk, which matters
// for the first scan of a large library. A scan can always be repeated.
func (s *Store) PutGames(gs []*Game) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sorted, s.versions = nil, nil
	for _, g := range gs {
		b, err := json.MarshalIndent(g, "", " ")
		if err == nil {
			err = writeFile(s.gamePath(g.ID), b, false)
		}
		if err != nil {
			return fmt.Errorf("saving game: %w", err)
		}
		s.games[g.ID] = g
	}
	return nil
}

func (s *Store) putLocked(g *Game) error {
	if err := WriteJSON(s.gamePath(g.ID), g); err != nil {
		return fmt.Errorf("saving game: %w", err)
	}
	s.games[g.ID] = g
	s.sorted, s.versions = nil, nil
	return nil
}

// UpdateGame applies fn to a copy of the game and saves it. If fn fails,
// nothing changes.
func (s *Store) UpdateGame(id string, fn func(*Game) error) (*Game, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.games[id]
	if !ok {
		return nil, ErrNotFound
	}
	n := g.Clone()
	if err := fn(n); err != nil {
		return nil, err
	}
	return n, s.putLocked(n)
}

// ArtPath is the folder holding a game's images, inside the data folder.
func ArtPath(id string) (string, error) {
	if len(id) < 3 || strings.ContainsAny(id, `/\.:`) { // a file edited by hand
		return "", fmt.Errorf("a saved game has a damaged ID: %q", id)
	}
	return "art/" + id[:2] + "/" + id, nil
}

// DeleteMissing forgets missing games: their images, choices, history and
// places in sets. Games that aren't missing are left alone. This is only for
// when the user asks for it, after seeing the list.
func (s *Store) DeleteMissing(ids []string) (int, error) {
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	drop := map[string]bool{}
	for _, id := range ids {
		if g := s.games[id]; g != nil && g.Missing {
			drop[id] = true
		}
	}
	// A game's own file goes last, so that a failure can be tried again.
	gone := func(id string) bool { return drop[id] }
	for id, c := range s.sets {
		if !slices.ContainsFunc(c.Games, gone) && !slices.ContainsFunc(c.Excluded, gone) {
			continue
		}
		n := *c
		n.Games = slices.DeleteFunc(slices.Clone(c.Games), gone)
		n.Excluded = slices.DeleteFunc(slices.Clone(c.Excluded), gone)
		if err := WriteJSON(filepath.Join(s.dir, "sets", id+".json"), n); err != nil {
			return 0, fmt.Errorf("saving set %s: %w", c.Name, err)
		}
		s.sets[id] = &n
	}
	done := 0
	for id := range drop {
		art, err := ArtPath(id)
		if err == nil {
			err = root.RemoveAll(art)
		}
		if err == nil {
			err = root.Remove("games/" + id[:2] + "/" + id + ".json")
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return done, fmt.Errorf("deleting %s: %w", s.games[id].Title(), err)
		}
		// These fail while other games use the folders.
		root.Remove("art/" + id[:2])
		root.Remove("games/" + id[:2])
		delete(s.games, id)
		s.sorted, s.versions = nil, nil
		done++
	}
	return done, nil
}

func (s *Store) Sets() []*Set {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sortedValues(s.sets, func(c *Set) string { return c.Name + c.ID })
}

func (s *Store) Devices() []*Device {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sortedValues(s.devices, func(d *Device) string { return d.Name + d.ID })
}

func sortedValues[T any](m map[string]*T, key func(*T) string) []*T {
	out := make([]*T, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b *T) int { return strings.Compare(strings.ToLower(key(a)), strings.ToLower(key(b))) })
	return out
}

func (s *Store) Set(id string) (*Set, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.sets[id]
	return c, ok
}

func (s *Store) Device(id string) (*Device, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.devices[id]
	return d, ok
}

// UpdateSet edits a set, or creates one when id is empty.
func (s *Store) UpdateSet(id string, fn func(*Set) error) (*Set, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := Set{ID: NewID()}
	if id != "" {
		c, ok := s.sets[id]
		if !ok {
			return nil, ErrNotFound
		}
		n = *c
		n.Systems, n.Games, n.Excluded = slices.Clone(c.Systems), slices.Clone(c.Games), slices.Clone(c.Excluded)
	}
	if err := fn(&n); err != nil {
		return nil, err
	}
	if err := WriteJSON(filepath.Join(s.dir, "sets", n.ID+".json"), n); err != nil {
		return nil, err
	}
	s.sets[n.ID] = &n
	return &n, nil
}

// DeleteSet also removes it from devices.
func (s *Store) DeleteSet(id string) error {
	for _, d := range s.Devices() {
		if slices.Contains(d.Sets, id) {
			_, err := s.UpdateDevice(d.ID, func(d *Device) error {
				d.Sets = slices.DeleteFunc(d.Sets, func(c string) bool { return c == id })
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sets[id]; !ok {
		return ErrNotFound
	}
	if err := os.Remove(filepath.Join(s.dir, "sets", id+".json")); err != nil {
		return err
	}
	delete(s.sets, id)
	return nil
}

// UpdateDevice edits a device, or creates one when id is empty.
func (s *Store) UpdateDevice(id string, fn func(*Device) error) (*Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := Device{ID: NewID(), ArtKind: BoxArt}
	if id != "" {
		d, ok := s.devices[id]
		if !ok {
			return nil, ErrNotFound
		}
		n = *d
		n.Sets = slices.Clone(d.Sets)
	}
	if err := fn(&n); err != nil {
		return nil, err
	}
	if err := WriteJSON(filepath.Join(s.dir, "devices", n.ID+".json"), n); err != nil {
		return nil, err
	}
	s.devices[n.ID] = &n
	return &n, nil
}

func (s *Store) DeleteDevice(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.devices[id]; !ok {
		return ErrNotFound
	}
	if err := os.Remove(filepath.Join(s.dir, "devices", id+".json")); err != nil {
		return err
	}
	delete(s.devices, id)
	return nil
}

func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

func (s *Store) SaveSettings(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := WriteJSON(filepath.Join(s.dir, "settings.json"), v); err != nil {
		return err
	}
	s.settings = v
	return nil
}

// GamesIn returns the present games included by any of the sets.
func (s *Store) GamesIn(sets []string) []*Game {
	all, versions := s.Games(), s.Versions()
	in := map[string]bool{}
	for _, id := range sets {
		if c, ok := s.Set(id); ok {
			maps.Copy(in, c.games(all, versions))
		}
	}
	var out []*Game
	for _, g := range all {
		if in[g.ID] {
			out = append(out, g)
		}
	}
	return out
}
