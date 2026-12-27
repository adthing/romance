package scrape

import (
	"archive/zip"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"romance/internal/artwork"
	"romance/internal/romname"
	"romance/internal/store"
	"romance/internal/systems"
	"romance/internal/version"
)

// launchBox reads the LaunchBox Games Database, which is published as one big
// file. It is downloaded once a month and split into a small file per console.
type launchBox struct {
	cache           string
	file, imageHost string
	http            *http.Client
	images          *client

	busy   chan struct{} // held while using the fields below
	info   launchBoxInfo
	failed time.Time // last failed download
	loaded map[string]*launchBoxIndex
}

const (
	launchBoxMaxAge  = 30 * 24 * time.Hour
	launchBoxVersion = 2 // raise when the saved files change, or a console is added
)

type launchBoxInfo struct {
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	ETag    string    `json:"etag"`
}

type launchBoxImage struct {
	File   string `json:"file"`
	Kind   string `json:"kind"`
	Region string `json:"region,omitempty"`
}

type launchBoxGame struct {
	ID     int              `json:"id"`
	Alt    []string         `json:"alt,omitempty"`
	Meta   store.Meta       `json:"meta"`
	Images []launchBoxImage `json:"images,omitempty"`
}

type launchBoxIndex struct {
	Games []*launchBoxGame  `json:"games"`
	ROMs  map[string]string `json:"roms,omitempty"` // arcade file name -> game name

	byID          map[int]*launchBoxGame
	byName, byAlt map[string][]*launchBoxGame
}

var launchBoxKinds = map[string]string{"Box - Front": store.BoxArt, "Box - Front - Reconstructed": store.BoxArt,
	"Screenshot - Gameplay": store.Screenshot, "Screenshot - Game Title": store.TitleShot, "Clear Logo": store.Logo}

func newLaunchBox(dataDir string) *launchBox {
	return &launchBox{
		cache: filepath.Join(dataDir, "cache", "launchbox"),
		file:  "https://gamesdb.launchbox-app.com/Metadata.zip", imageHost: "https://images.launchbox-app.com/",
		http: &http.Client{Timeout: 20 * time.Minute}, images: newClient(150 * time.Millisecond),
		busy: make(chan struct{}, 1), loaded: map[string]*launchBoxIndex{},
	}
}

func (l *launchBox) ID() string    { return "launchbox" }
func (l *launchBox) Name() string  { return "LaunchBox" }
func (l *launchBox) Ready() string { return "" }

// Preparing says what the next search will do first, if that takes long.
func (l *launchBox) Preparing() string {
	select {
	case l.busy <- struct{}{}:
		defer func() { <-l.busy }()
	default:
		return ""
	}
	l.readInfo()
	if l.current() {
		return ""
	}
	return "Downloading the LaunchBox list (about 110 MB)"
}

func (l *launchBox) readInfo() {
	if l.info.Version == 0 {
		if b, err := os.ReadFile(filepath.Join(l.cache, "info.json")); err == nil {
			json.Unmarshal(b, &l.info)
		}
	}
}

func (l *launchBox) usable() bool { return l.info.Version == launchBoxVersion }

func (l *launchBox) current() bool {
	return l.usable() && (time.Since(l.info.At) < launchBoxMaxAge || time.Since(l.failed) < time.Hour)
}

func (l *launchBox) load(ctx context.Context, platform string) (*launchBoxIndex, error) {
	select {
	case l.busy <- struct{}{}:
		defer func() { <-l.busy }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	l.readInfo()
	if !l.current() {
		if err := l.refresh(ctx); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !l.usable() {
				// Don't try such a big download again for every game.
				return nil, stopf("the LaunchBox list couldn't be loaded: %v", err)
			}
			l.failed = time.Now() // an old list is better than none
		}
	}
	if idx := l.loaded[platform]; idx != nil {
		return idx, nil
	}
	b, err := os.ReadFile(filepath.Join(l.cache, platform+".json"))
	idx := &launchBoxIndex{}
	if err == nil {
		err = json.Unmarshal(b, idx)
	}
	if err != nil {
		l.info = launchBoxInfo{}
		os.Remove(filepath.Join(l.cache, "info.json")) // download it again next time
		return nil, stopf("the saved LaunchBox list is damaged. Search again to download a new one")
	}
	idx.byID, idx.byName, idx.byAlt = map[int]*launchBoxGame{}, map[string][]*launchBoxGame{}, map[string][]*launchBoxGame{}
	for _, g := range idx.Games {
		idx.byID[g.ID] = g
		if n := romname.Normalize(g.Meta.Title); n != "" {
			idx.byName[n] = append(idx.byName[n], g)
		}
		for _, a := range g.Alt {
			if n := romname.Normalize(a); n != "" && !slices.Contains(idx.byAlt[n], g) {
				idx.byAlt[n] = append(idx.byAlt[n], g)
			}
		}
	}
	if len(l.loaded) >= 3 { // they are big, and batches go console by console
		clear(l.loaded)
	}
	l.loaded[platform] = idx
	return idx, nil
}

// refresh downloads the list if it has changed.
func (l *launchBox) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", l.file, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	if l.usable() && l.info.ETag != "" {
		req.Header.Set("If-None-Match", l.info.ETag)
	}
	resp, err := l.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("can't reach %s: %w", req.URL.Hostname(), err)
	}
	defer resp.Body.Close()
	info := launchBoxInfo{Version: launchBoxVersion, At: time.Now().UTC(), ETag: resp.Header.Get("ETag")}
	switch resp.StatusCode {
	case http.StatusOK:
		if err := os.MkdirAll(l.cache, 0o700); err != nil {
			return err
		}
		f, err := os.CreateTemp(l.cache, ".tmp-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		const limit = 1 << 30
		n, err := io.Copy(f, io.LimitReader(resp.Body, limit+1))
		if err != nil {
			return errors.New("the download was interrupted")
		}
		if n > limit {
			return errors.New("the file is too large")
		}
		indexes, err := readLaunchBox(ctx, f, n)
		if err != nil {
			return err
		}
		for platform, idx := range indexes {
			b, err := json.Marshal(idx)
			if err == nil {
				err = store.WriteFile(filepath.Join(l.cache, platform+".json"), b)
			}
			if err != nil {
				return err
			}
		}
		clear(l.loaded)
	case http.StatusNotModified:
		info.ETag = l.info.ETag
	default:
		return fmt.Errorf("LaunchBox answered with error %d", resp.StatusCode)
	}
	if err := store.WriteJSON(filepath.Join(l.cache, "info.json"), info); err != nil {
		return err
	}
	l.info = info
	return nil
}

const launchBoxArcade = "Arcade"

// readLaunchBox picks the games of known consoles out of the published file.
func readLaunchBox(ctx context.Context, f io.ReaderAt, size int64) (map[string]*launchBoxIndex, error) {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return nil, errors.New("the file isn't a valid zip")
	}
	out := map[string]*launchBoxIndex{}
	for _, s := range systems.All() {
		if s.LaunchBox != "" {
			out[s.LaunchBox] = &launchBoxIndex{ROMs: map[string]string{}}
		}
	}
	byID := map[int]*launchBoxGame{}
	images := 0
	// The file lists all games, then their other names, then their images.
	err = eachElement(ctx, z, "Metadata.xml", func(name string, decode func(any) error) error {
		switch name {
		case "Game":
			var x struct {
				Name, Overview, Developer, Publisher, Genres, Platform, ReleaseDate, ReleaseYear, MaxPlayers string
				DatabaseID                                                                                   int
				CommunityRating                                                                              float64
			}
			if err := decode(&x); err != nil {
				return err
			}
			idx := out[x.Platform]
			if idx == nil {
				return nil
			}
			g := &launchBoxGame{ID: x.DatabaseID, Meta: store.Meta{Title: x.Name, Description: strings.TrimSpace(x.Overview), Developer: x.Developer,
				Publisher: x.Publisher, Released: x.ReleaseYear, Players: x.MaxPlayers, Rating: x.CommunityRating / 5}}
			if len(x.ReleaseDate) >= 10 {
				g.Meta.Released = x.ReleaseDate[:10]
			}
			switch x.MaxPlayers {
			case "", "0":
				g.Meta.Players = ""
			case "1":
			default:
				g.Meta.Players = "1-" + x.MaxPlayers
			}
			var genres []string
			for s := range strings.SplitSeq(x.Genres, ";") {
				if s = strings.TrimSpace(s); s != "" {
					genres = append(genres, s)
				}
			}
			g.Meta.Genre = strings.Join(genres, ", ")
			idx.Games = append(idx.Games, g)
			byID[g.ID] = g
		case "GameAlternateName":
			var x struct {
				AlternateName string
				DatabaseID    int
			}
			if err := decode(&x); err != nil {
				return err
			}
			if g := byID[x.DatabaseID]; g != nil && x.AlternateName != "" {
				g.Alt = append(g.Alt, x.AlternateName)
			}
		case "GameImage":
			var x struct {
				FileName, Type, Region string
				DatabaseID             int
			}
			if err := decode(&x); err != nil {
				return err
			}
			g, kind := byID[x.DatabaseID], launchBoxKinds[x.Type]
			if g == nil || kind == "" || x.FileName == "" || strings.ContainsAny(x.FileName, `/\?#%`) {
				return nil
			}
			images++
			im := launchBoxImage{x.FileName, kind, x.Region}
			if codes := romname.RegionCodes(x.Region); len(codes) > 0 {
				im.Region = codes[0]
			}
			g.Images = append(g.Images, im)
		}
		return nil
	})
	if err == nil && images == 0 {
		err = errors.New("the file isn't laid out as expected")
	}
	if err != nil {
		return nil, err
	}
	err = eachElement(ctx, z, "Mame.xml", func(name string, decode func(any) error) error {
		var x struct{ FileName, Name string }
		if name != "MameFile" {
			return nil
		}
		if err := decode(&x); err != nil {
			return err
		}
		out[launchBoxArcade].ROMs[strings.ToLower(x.FileName)] = x.Name
		return nil
	})
	return out, err
}

// eachElement calls fn for every element directly below the root.
func eachElement(ctx context.Context, z *zip.Reader, file string, fn func(name string, decode func(any) error) error) error {
	f, err := z.Open(file)
	if err != nil {
		return fmt.Errorf("%s is missing from the file", file)
	}
	defer f.Close()
	d := xml.NewDecoder(io.LimitReader(f, 4<<30))
	depth := 0
	for n := 0; ; n++ {
		if n%1000 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		t, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s can't be read", file)
		}
		switch t := t.(type) {
		case xml.StartElement:
			if depth == 0 {
				depth++
				continue
			}
			used := false
			err := fn(t.Name.Local, func(v any) error { used = true; return d.DecodeElement(v, &t) })
			if err == nil && !used {
				err = d.Skip()
			}
			if err != nil {
				return fmt.Errorf("%s can't be read", file)
			}
		case xml.EndElement:
			depth--
		}
	}
}

func (l *launchBox) Search(ctx context.Context, q Query) (Result, error) {
	var r Result
	for _, sys := range q.Systems {
		if sys.LaunchBox == "" {
			continue
		}
		idx, err := l.load(ctx, sys.LaunchBox)
		if err != nil {
			return r, err
		}
		games := idx.find(q, l.ID())
		for _, g := range games {
			r.Candidates = append(r.Candidates, l.candidates(g, q.Game.Base())...)
		}
		if len(games) == 1 && q.Text == "" {
			r.Confident = l.certain(r.Candidates, q.Game.Base())
		}
		if len(games) > 0 {
			break
		}
	}
	return r, nil
}

func (idx *launchBoxIndex) find(q Query, source string) []*launchBoxGame {
	if g := idx.byID[q.known(source)]; g != nil {
		return []*launchBoxGame{g}
	}
	name := q.Name()
	if n := idx.ROMs[strings.ToLower(name)]; n != "" {
		name = n
	}
	want := romname.Normalize(name)
	games := idx.byName[want]
	if len(games) == 0 {
		games = idx.byAlt[want]
	}
	if q.Text == "" {
		return games[:min(len(games), 5)]
	}
	games = slices.Clone(games)
	words := strings.Fields(strings.ToLower(q.Text))
	for _, g := range idx.Games {
		if len(games) >= 10 {
			break
		}
		low := strings.ToLower(g.Meta.Title + "\n" + strings.Join(g.Alt, "\n"))
		if !slices.Contains(games, g) && len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(low, w) }) {
			games = append(games, g)
		}
	}
	return games
}

func (l *launchBox) candidates(g *launchBoxGame, rom string) []store.Candidate {
	meta := g.Meta
	out := []store.Candidate{{ID: store.HashID("launchbox", "meta", fmt.Sprint(g.ID)), Kind: store.MetaKind, Source: l.ID(), Title: meta.Title, Meta: &meta}}
	regions := append(romname.Regions(rom), "wor", "us", "eu", "jp")
	order := func(im launchBoxImage) int {
		if i := slices.Index(regions, im.Region); i >= 0 {
			return i
		}
		return len(regions)
	}
	images := slices.Clone(g.Images)
	slices.SortStableFunc(images, func(a, b launchBoxImage) int { return order(a) - order(b) })
	count := map[string]int{}
	for _, im := range images {
		if count[im.Kind]++; im.Kind != store.BoxArt && count[im.Kind] > 6 {
			continue
		}
		out = append(out, store.Candidate{ID: store.HashID("launchbox", im.File), Kind: im.Kind, Source: l.ID(), Title: meta.Title, Region: im.Region,
			URL: l.imageHost + im.File})
	}
	return out
}

// certain lists the kinds that can be used unasked. With several covers, only
// one from the ROM's own region is certain.
func (l *launchBox) certain(cs []store.Candidate, rom string) []string {
	var out []string
	regions := romname.Regions(rom)
	for _, k := range append([]string{store.MetaKind}, store.ArtKinds...) {
		var of []store.Candidate
		for _, c := range cs {
			if c.Kind == k {
				of = append(of, c)
			}
		}
		if len(of) > 0 && (k != store.BoxArt || len(of) == 1 || slices.Contains(regions, of[0].Region)) {
			out = append(out, k)
		}
	}
	return out
}

func (l *launchBox) Image(ctx context.Context, c store.Candidate) ([]byte, error) {
	if !strings.HasPrefix(c.URL, l.imageHost) {
		return nil, fmt.Errorf("unexpected image address")
	}
	code, b, err := l.images.get(ctx, c.URL, artwork.MaxBytes)
	if err == nil && code == http.StatusTooManyRequests {
		return nil, stopf("LaunchBox is limiting downloads. Try again later")
	}
	if err == nil && code != http.StatusOK {
		err = fmt.Errorf("LaunchBox answered with error %d", code)
	}
	return b, err
}
