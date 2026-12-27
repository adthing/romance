package scrape

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"romance/internal/artwork"
	"romance/internal/romname"
	"romance/internal/store"
)

// libretro reads the libretro-thumbnails repositories. One file list per
// console is cached for a week, so a batch needs one request per console plus
// the images.
type libretro struct {
	cache    string
	api, raw string
	list     *client
	images   *client

	mu    sync.Mutex
	index map[string]*libretroIndex
}

const libretroMaxAge = 7 * 24 * time.Hour

type libretroIndex struct {
	At    time.Time           `json:"at"`
	Files map[string][]string `json:"files"` // folder -> names without extension

	byNorm map[string]map[string][]string
}

var libretroKinds = []struct{ folder, kind string }{
	{"Named_Boxarts", store.BoxArt}, {"Named_Snaps", store.Screenshot}, {"Named_Titles", store.TitleShot}, {"Named_Logos", store.Logo},
}

func newLibretro(dataDir string) *libretro {
	return &libretro{
		cache: filepath.Join(dataDir, "cache", "libretro"),
		api:   "https://api.github.com/repos/libretro-thumbnails/", raw: "https://raw.githubusercontent.com/libretro-thumbnails/",
		list: newClient(time.Second), images: newClient(100 * time.Millisecond), index: map[string]*libretroIndex{},
	}
}

func (l *libretro) ID() string    { return "libretro" }
func (l *libretro) Name() string  { return "libretro thumbnails" }
func (l *libretro) Ready() string { return "" }

func (l *libretro) load(ctx context.Context, playlist string) (*libretroIndex, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	idx := l.index[playlist]
	file := filepath.Join(l.cache, playlist+".json")
	if idx == nil {
		if b, err := os.ReadFile(file); err == nil {
			i := &libretroIndex{}
			if json.Unmarshal(b, i) == nil {
				idx = i
			}
		}
	}
	if idx == nil || time.Since(idx.At) > libretroMaxAge {
		fresh, err := l.fetch(ctx, playlist)
		if err != nil {
			if idx == nil || ctx.Err() != nil {
				return nil, err
			}
			// An old list is better than none.
		} else {
			idx = fresh
			if err := store.WriteJSON(file, idx); err != nil {
				return nil, err
			}
		}
	}
	if idx.byNorm == nil {
		idx.byNorm = map[string]map[string][]string{}
		for folder, names := range idx.Files {
			m := map[string][]string{}
			for _, n := range names {
				k := romname.Normalize(n)
				m[k] = append(m[k], n)
			}
			idx.byNorm[folder] = m
		}
	}
	l.index[playlist] = idx
	return idx, nil
}

type gitTree struct {
	Tree []struct {
		Path string `json:"path"`
		SHA  string `json:"sha"`
	} `json:"tree"`
	Truncated bool `json:"truncated"`
}

func (l *libretro) tree(ctx context.Context, playlist, ref string) (*gitTree, error) {
	code, b, err := l.list.get(ctx, l.api+url.PathEscape(repoName(playlist))+"/git/trees/"+ref, 64<<20)
	if err != nil {
		return nil, err
	}
	switch code {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, stopf("GitHub's hourly limit is used up. Try again in an hour")
	case http.StatusNotFound:
		return &gitTree{}, nil
	default:
		return nil, fmt.Errorf("GitHub answered with error %d", code)
	}
	t := &gitTree{}
	return t, decode(b, t, "GitHub")
}

func (l *libretro) fetch(ctx context.Context, playlist string) (*libretroIndex, error) {
	idx := &libretroIndex{At: time.Now().UTC(), Files: map[string][]string{}}
	t, err := l.tree(ctx, playlist, "master?recursive=1")
	if err != nil {
		return nil, err
	}
	add := func(folder, name string) {
		if n, ok := strings.CutSuffix(name, ".png"); ok {
			idx.Files[folder] = append(idx.Files[folder], n)
		}
	}
	if !t.Truncated {
		for _, e := range t.Tree {
			if folder, name, ok := strings.Cut(e.Path, "/"); ok {
				add(folder, name)
			}
		}
		return idx, nil
	}
	// Too big for one answer: list each folder on its own.
	if t, err = l.tree(ctx, playlist, "master"); err != nil {
		return nil, err
	}
	for _, e := range t.Tree {
		if !strings.HasPrefix(e.Path, "Named_") {
			continue
		}
		sub, err := l.tree(ctx, playlist, e.SHA)
		if err != nil {
			return nil, err
		}
		for _, f := range sub.Tree {
			add(e.Path, f.Path)
		}
	}
	return idx, nil
}

func repoName(playlist string) string { return strings.ReplaceAll(playlist, " ", "_") }

var libretroChars = strings.NewReplacer("&", "_", "*", "_", "/", "_", ":", "_", "`", "_", "<", "_", ">", "_", "?", "_", `\`, "_", "|", "_", `"`, "_")

func (l *libretro) Search(ctx context.Context, q Query) (Result, error) {
	var r Result
	for _, sys := range q.Systems {
		if sys.Libretro == "" {
			continue
		}
		idx, err := l.load(ctx, sys.Libretro)
		if err != nil {
			return r, err
		}
		for _, k := range libretroKinds {
			names, sure := l.match(idx, k.folder, q)
			if sure && !slices.Contains(r.Confident, k.kind) && !slices.ContainsFunc(r.Candidates, func(c store.Candidate) bool { return c.Kind == k.kind }) {
				r.Confident = append(r.Confident, k.kind)
			}
			for _, n := range names {
				r.Candidates = append(r.Candidates, store.Candidate{
					ID: store.HashID("libretro", sys.Libretro, k.folder, n), Kind: k.kind, Source: l.ID(), Title: n,
					Region: strings.Join(romname.Regions(n), ", "),
					URL:    l.raw + url.PathEscape(repoName(sys.Libretro)) + "/master/" + k.folder + "/" + url.PathEscape(n+".png"),
				})
			}
		}
		if len(r.Candidates) > 0 {
			break
		}
	}
	return r, nil
}

func (l *libretro) match(idx *libretroIndex, folder string, q Query) (names []string, sure bool) {
	if q.Text != "" {
		words := strings.Fields(strings.ToLower(q.Text))
		for _, n := range idx.Files[folder] {
			low := strings.ToLower(n)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(low, w) }) {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			names = slices.Clone(idx.byNorm[folder][romname.Normalize(q.Text)])
		}
	} else {
		exact := libretroChars.Replace(q.Game.Base())
		names = slices.Clone(idx.byNorm[folder][romname.Normalize(q.Game.Base())])
		sure = len(names) == 1 && !romname.Unusual(names[0])
		if i := slices.Index(names, exact); i >= 0 {
			names[0], names[i] = names[i], names[0]
			slices.SortStableFunc(names[1:], func(a, b string) int { return rank(exact, a) - rank(exact, b) })
			return names, true
		}
	}
	slices.SortStableFunc(names, func(a, b string) int { return rank(q.Game.Base(), a) - rank(q.Game.Base(), b) })
	if len(names) > 60 {
		names = names[:60]
	}
	return names, sure
}

func (l *libretro) Image(ctx context.Context, c store.Candidate) ([]byte, error) {
	if !strings.HasPrefix(c.URL, l.raw) {
		return nil, fmt.Errorf("unexpected image address")
	}
	u := c.URL
	for range 3 {
		code, b, err := l.images.get(ctx, u, artwork.MaxBytes)
		if err != nil {
			return nil, err
		}
		if code == http.StatusTooManyRequests {
			return nil, stopf("GitHub is limiting downloads. Try again later")
		}
		if code != http.StatusOK {
			return nil, fmt.Errorf("GitHub answered with error %d", code)
		}
		// Shared artwork is stored as a link: a small file naming another one.
		target := strings.TrimSpace(string(b[:min(len(b), 500)]))
		if len(b) < 500 && strings.HasSuffix(target, ".png") && path.Base(target) == target {
			u = u[:strings.LastIndex(u, "/")+1] + url.PathEscape(target)
			continue
		}
		return b, nil
	}
	return nil, fmt.Errorf("too many links between images")
}
