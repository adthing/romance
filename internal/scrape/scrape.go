// Package scrape finds artwork and descriptions. Each source implements
// Scraper; everything found is kept so that the user can choose.
package scrape

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"romance/internal/artwork"
	"romance/internal/config"
	"romance/internal/store"
	"romance/internal/systems"
	"romance/internal/version"
)

// Query describes what to look for.
type Query struct {
	Game    *store.Game
	Systems []systems.System // in order of preference
	Text    string           // set for a manual search
	Hashes  func() (store.Hashes, error)
	File    string // full path of the launch file, to read only
	key     string // identifies the launch file's current content
}

// known returns the game's number at a source if the ROM was recognised, or 0.
func (q Query) known(source string) int {
	if i := q.Game.Identity; q.Text == "" && i != nil && i.Key == q.key {
		return i.IDs[source]
	}
	return 0
}

// Name is the text to search for.
func (q Query) Name() string {
	if q.Text != "" {
		return q.Text
	}
	return q.Game.Base()
}

// Result holds candidates, best first.
type Result struct {
	Candidates []store.Candidate
	// Confident lists the kinds whose first candidate can be used unasked.
	Confident []string
	Identity  *store.Identity // set if the ROM was recognised
}

// Scraper is one source. To add a source, implement this and register it in
// New.
type Scraper interface {
	ID() string
	Name() string
	// Ready returns an explanation if the source can't be used yet.
	Ready() string
	Search(context.Context, Query) (Result, error)
	// Image downloads a candidate's image.
	Image(context.Context, store.Candidate) ([]byte, error)
}

// manualSource is a source that also finds manuals.
type manualSource interface {
	// Manual downloads a candidate's PDF.
	Manual(context.Context, store.Candidate) ([]byte, error)
}

// Manuals returns the source that finds manuals.
func (m *Manager) Manuals() Scraper {
	for _, s := range m.scrapers {
		if _, ok := s.(manualSource); ok {
			return s
		}
	}
	return nil
}

// ErrStop marks an error that makes further requests pointless for now, such
// as a used-up quota or a rejected key.
var ErrStop = errors.New("source unavailable")

func stopf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrStop, fmt.Sprintf(format, a...))
}

type Manager struct {
	st       *store.Store
	abs      func(string) string
	scrapers []Scraper
	cfg      *config.Config
}

func New(cfg *config.Config, st *store.Store, abs func(string) string) *Manager {
	return &Manager{st: st, abs: abs, cfg: cfg, scrapers: []Scraper{
		// In the order they are asked: Hasheous helps the ones after it, and
		// SteamGridDB's fan art only fills what is left.
		newHasheous(), newLibretro(cfg.DataDir), newLaunchBox(cfg.DataDir), newIGDB(cfg.IGDB), newScreenScraper(cfg.ScreenScraper),
		newSteamGridDB(cfg.SteamGridDB),
	}}
}

// UseKeys switches to new keys straight away, including in running batches.
func (m *Manager) UseKeys(c *config.Config) {
	for _, s := range m.scrapers {
		switch s := s.(type) {
		case *igdb:
			s.setKey(c.IGDB)
		case *screenScraper:
			s.key.Store(&c.ScreenScraper)
		case *steamGridDB:
			s.key.Store(&c.SteamGridDB)
		}
	}
}

// ClearCache deletes the lists that sources downloaded, on disk and in memory.
func (m *Manager) ClearCache() error {
	busy := errors.New("a search is using these files. Try again when it finishes")
	for _, s := range m.scrapers {
		switch s := s.(type) {
		case *launchBox:
			select {
			case s.busy <- struct{}{}:
				defer func() { <-s.busy }()
			default:
				return busy
			}
			s.info, s.failed = launchBoxInfo{}, time.Time{}
			clear(s.loaded)
		case *libretro:
			if !s.mu.TryLock() {
				return busy
			}
			defer s.mu.Unlock()
			clear(s.index)
		}
	}
	root, err := os.OpenRoot(m.cfg.DataDir)
	if err != nil {
		return errors.New("can't open the data folder")
	}
	defer root.Close()
	return root.RemoveAll("cache")
}

func (m *Manager) Scrapers() []Scraper { return m.scrapers }

func (m *Manager) Scraper(id string) (Scraper, bool) {
	for _, s := range m.scrapers {
		if s.ID() == id {
			return s, true
		}
	}
	return nil, false
}

// SourceName is the readable name of where a candidate came from.
func (m *Manager) SourceName(id string) string {
	if s, ok := m.Scraper(id); ok {
		return s.Name()
	}
	switch id {
	case "library":
		return "Your library"
	case "upload":
		return "Uploaded"
	case "edit":
		return "Written by you"
	}
	return id
}

func (m *Manager) query(g *store.Game, text string) Query {
	f := g.LaunchFile()
	q := Query{Game: g, Text: text, File: m.abs(f.Path), key: fileKey(f)}
	if s, ok := systems.Get(g.System); ok {
		q.Systems = append(q.Systems, s)
	}
	// Game Boy ROMs are often kept in the Game Boy Color folder.
	if g.System == "gbc" {
		if s, _ := systems.Get("gb"); strings.HasSuffix(strings.ToLower(g.Launch), ".gb") {
			q.Systems = append([]systems.System{s}, q.Systems...)
		} else {
			q.Systems = append(q.Systems, s)
		}
	}
	// Neo Geo ROMs are often named as in arcade sets.
	if g.System == "neogeo" {
		if s, ok := systems.Get("arcade"); ok {
			q.Systems = append(q.Systems, s)
		}
	}
	q.Hashes = func() (store.Hashes, error) { return m.hashes(g) }
	return q
}

// Run asks one source about one game and stores what it finds. It reports
// whether anything new was found. Manuals are listed, but not downloaded.
func (m *Manager) Run(ctx context.Context, s Scraper, gameID, text string) (int, error) {
	return m.run(ctx, s, gameID, text, false)
}

// run is Run, and can also download and choose a manual if one is certain.
func (m *Manager) run(ctx context.Context, s Scraper, gameID, text string, manuals bool) (int, error) {
	g, ok := m.st.Game(gameID)
	if !ok {
		return 0, store.ErrNotFound
	}
	q := m.query(g, text)
	res, err := s.Search(ctx, q)
	if err != nil {
		return 0, err
	}
	// Only fill gaps automatically, never replace a choice.
	auto := map[string]string{}
	var failed error
	for _, kind := range res.Confident {
		if _, chosen := g.Selected[kind]; chosen || kind == store.Manual && !manuals {
			continue
		}
		i := slices.IndexFunc(res.Candidates, func(c store.Candidate) bool { return c.Kind == kind })
		if i < 0 {
			continue
		}
		c := &res.Candidates[i]
		if old := g.Candidate(c.ID); old != nil && m.onDisk(*old) {
			c.File = old.File
		} else if kind != store.MetaKind {
			if c.File, err = m.download(ctx, s, gameID, *c); err != nil {
				if ctx.Err() != nil {
					return 0, ctx.Err()
				}
				failed = fmt.Errorf("downloading %s: %w", store.KindName(kind), err)
				continue
			}
		}
		auto[kind] = c.ID
	}
	added := 0
	_, err = m.st.UpdateGame(gameID, func(g *store.Game) error {
		for _, c := range res.Candidates {
			if g.AddCandidate(c) {
				added++
				// Manuals nobody asked for are no reason to look at the game.
				if auto[c.Kind] != c.ID && (c.Kind != store.Manual || manuals) {
					g.Review = true
				}
			} else if c.File != "" {
				g.Candidate(c.ID).File = c.File
			}
		}
		for kind, id := range auto {
			if _, chosen := g.Selected[kind]; !chosen {
				g.Select(kind, id)
			}
		}
		if _, chosen := g.Selected[store.Manual]; manuals && !chosen && slices.ContainsFunc(res.Candidates, func(c store.Candidate) bool { return c.Kind == store.Manual }) {
			g.Review = true // perhaps listed before, when manuals weren't wanted
		}
		if i := res.Identity; i != nil {
			i.Key = q.key
			if !reflect.DeepEqual(g.Identity, i) {
				g.Identity = i
				added++
				// Sources that found nothing may do better now.
				maps.DeleteFunc(g.Lookups, func(_ string, l store.Lookup) bool { return !l.Found })
			}
		}
		if text == "" && failed == nil {
			if g.Lookups == nil {
				g.Lookups = map[string]store.Lookup{}
			}
			g.Lookups[s.ID()] = store.Lookup{At: time.Now().UTC(), Found: len(res.Candidates) > 0 || res.Identity != nil, Manuals: manuals}
		}
		return nil
	})
	return added, errors.Join(err, failed)
}

func (m *Manager) download(ctx context.Context, s Scraper, gameID string, c store.Candidate) (string, error) {
	get := s.Image
	if c.Kind == store.Manual {
		ms, ok := s.(manualSource)
		if !ok {
			return "", errors.New("this source has no manuals")
		}
		get = ms.Manual
	}
	b, err := get(ctx, c)
	if err != nil {
		return "", err
	}
	return artwork.Save(m.st.ArtDir(), gameID, c.Kind, c.ID, b)
}

func (m *Manager) onDisk(c store.Candidate) bool {
	if c.File == "" {
		return false
	}
	_, err := os.Stat(m.ArtPath(c))
	return err == nil
}

// Ensure downloads a candidate's image or manual if it isn't on disk yet.
func (m *Manager) Ensure(ctx context.Context, gameID, candidateID string) (store.Candidate, error) {
	g, ok := m.st.Game(gameID)
	if !ok {
		return store.Candidate{}, store.ErrNotFound
	}
	c := g.Candidate(candidateID)
	if c == nil {
		return store.Candidate{}, store.ErrNotFound
	}
	if c.Kind == store.MetaKind {
		return *c, nil
	}
	if m.onDisk(*c) {
		return *c, nil
	}
	s, ok := m.Scraper(c.Source)
	if !ok || c.URL == "" {
		return *c, errors.New("the file is gone from the data folder")
	}
	file, err := m.download(ctx, s, gameID, *c)
	if err != nil {
		return *c, err
	}
	n, err := m.st.UpdateGame(gameID, func(g *store.Game) error {
		g.Candidate(candidateID).File = file
		return nil
	})
	if err != nil {
		return *c, err
	}
	return *n.Candidate(candidateID), nil
}

func (m *Manager) ArtPath(c store.Candidate) string { return m.st.ArtDir() + "/" + c.File }

// Upload adds the user's own image or manual and selects it.
func (m *Manager) Upload(gameID, kind, name string, b []byte) error {
	if kind != store.Manual && !slices.Contains(store.ArtKinds, kind) {
		return errors.New("unknown artwork type")
	}
	if _, ok := m.st.Game(gameID); !ok {
		return store.ErrNotFound
	}
	id := store.HashID("upload", kind, artwork.ContentID(b))
	file, err := artwork.Save(m.st.ArtDir(), gameID, kind, id, b)
	if err != nil {
		return err
	}
	_, err = m.st.UpdateGame(gameID, func(g *store.Game) error {
		g.AddCandidate(store.Candidate{ID: id, Kind: kind, Source: "upload", Title: name, File: file})
		g.Select(kind, id)
		return nil
	})
	return err
}

func fileKey(f store.File) string { return fmt.Sprintf("%s|%d|%d", f.Path, f.Size, f.MTime.Unix()) }

// hashes returns full hashes of the launch file, computing them once.
func (m *Manager) hashes(g *store.Game) (store.Hashes, error) {
	f := g.LaunchFile()
	key := fileKey(f)
	if g.Hashes != nil && g.Hashes.Key == key {
		return *g.Hashes, nil
	}
	r, err := os.Open(m.abs(f.Path))
	if err != nil {
		return store.Hashes{}, errors.New("can't read the ROM")
	}
	defer r.Close()
	c, md, sh := crc32.NewIEEE(), md5.New(), sha1.New()
	if _, err := io.Copy(io.MultiWriter(c, md, sh), r); err != nil {
		return store.Hashes{}, errors.New("can't read the ROM")
	}
	h := store.Hashes{Key: key, CRC: fmt.Sprintf("%08X", c.Sum32()), MD5: fmt.Sprintf("%x", md.Sum(nil)), SHA1: fmt.Sprintf("%x", sh.Sum(nil))}
	_, err = m.st.UpdateGame(g.ID, func(g *store.Game) error { g.Hashes = &h; return nil })
	return h, err
}

// client is a polite HTTP client: it spaces out requests and never puts a URL,
// which may hold a key, in an error.
type client struct {
	http *http.Client
	gap  time.Duration
	mu   sync.Mutex
	next time.Time
}

func newClient(gap time.Duration) *client {
	return &client{http: &http.Client{Timeout: 60 * time.Second}, gap: gap}
}

func (c *client) wait(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(c.gap)
	c.mu.Unlock()
	t := time.NewTimer(at.Sub(now))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *client) do(ctx context.Context, req *http.Request, limit int64) (int, []byte, error) {
	return c.doWith(ctx, c.http, req, limit)
}

// doWith uses another HTTP client, for its time limit, but keeps the spacing.
func (c *client) doWith(ctx context.Context, h *http.Client, req *http.Request, limit int64) (int, []byte, error) {
	if err := c.wait(ctx); err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	resp, err := h.Do(req.WithContext(ctx))
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, nil, fmt.Errorf("can't reach %s: %w", req.URL.Hostname(), err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return 0, nil, fmt.Errorf("reading from %s failed", req.URL.Hostname())
	}
	if int64(len(b)) > limit {
		return 0, nil, fmt.Errorf("the answer from %s is too large", req.URL.Hostname())
	}
	return resp.StatusCode, b, nil
}

func (c *client) get(ctx context.Context, u string, limit int64) (int, []byte, error) {
	return c.getWith(ctx, c.http, u, limit)
}

func (c *client) getWith(ctx context.Context, h *http.Client, u string, limit int64) (int, []byte, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return 0, nil, errors.New("bad address")
	}
	return c.doWith(ctx, h, req, limit)
}

func decode(b []byte, v any, who string) error {
	if json.Unmarshal(b, v) != nil {
		return fmt.Errorf("%s sent an answer romance doesn't understand", who)
	}
	return nil
}
