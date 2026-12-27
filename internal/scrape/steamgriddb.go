package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"romance/internal/artwork"
	"romance/internal/config"
	"romance/internal/romname"
	"romance/internal/store"
)

// steamGridDB has covers and logos made by fans. It doesn't know consoles, so
// games found by name are only offered, never chosen.
type steamGridDB struct {
	key       atomic.Pointer[config.SteamGridDB]
	api       string
	imageHost string
	c, images *client
}

func newSteamGridDB(k config.SteamGridDB) *steamGridDB {
	s := &steamGridDB{api: "https://www.steamgriddb.com/api/v2/", imageHost: "steamgriddb.com",
		c: newClient(250 * time.Millisecond), images: newClient(100 * time.Millisecond)}
	s.key.Store(&k)
	return s
}

func (s *steamGridDB) ID() string   { return "steamgriddb" }
func (s *steamGridDB) Name() string { return "SteamGridDB" }
func (s *steamGridDB) Ready() string {
	if s.key.Load().APIKey == "" {
		return "Add the API key in Settings."
	}
	return ""
}

// call reports false if there is no such game.
func (s *steamGridDB) call(ctx context.Context, endpoint string, v any) (bool, error) {
	req, err := http.NewRequest("GET", s.api+endpoint, nil)
	if err != nil {
		return false, fmt.Errorf("bad address")
	}
	req.Header.Set("Authorization", "Bearer "+s.key.Load().APIKey)
	code, b, err := s.c.do(ctx, req, 8<<20)
	if err != nil {
		return false, err
	}
	switch code {
	case http.StatusOK:
		return true, decode(b, v, "SteamGridDB")
	case http.StatusNotFound:
		return false, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return false, stopf("SteamGridDB rejected the API key. Check it in Settings")
	case http.StatusTooManyRequests:
		return false, stopf("SteamGridDB is limiting requests. Try again later")
	}
	return false, fmt.Errorf("SteamGridDB answered with error %d", code)
}

type sgdbGame struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func (s *steamGridDB) Search(ctx context.Context, q Query) (Result, error) {
	var r Result
	var games []sgdbGame
	id := q.known(s.ID())
	if id != 0 {
		games = []sgdbGame{{id, q.Game.Identity.Name}}
	} else {
		name := strings.NewReplacer("/", " ", `\`, " ").Replace(romname.Clean(q.Name()))
		if strings.Trim(name, " .") == "" {
			return r, nil
		}
		var a struct {
			Data []sgdbGame `json:"data"`
		}
		if _, err := s.call(ctx, "search/autocomplete/"+url.PathEscape(name), &a); err != nil {
			return r, err
		}
		for _, g := range a.Data {
			if len(games) < 3 && (q.Text != "" || romname.Normalize(g.Name) == romname.Normalize(q.Name())) {
				games = append(games, g)
			}
		}
	}
	for _, g := range games {
		for _, k := range []struct{ kind, endpoint, filter string }{
			// Upright and square covers only: the wide ones are banners.
			{store.BoxArt, "grids", "&dimensions=600x900,342x482,660x930,512x512,1024x1024"},
			{store.Logo, "logos", ""},
		} {
			var a struct {
				Data []struct {
					ID    int    `json:"id"`
					Style string `json:"style"`
					URL   string `json:"url"`
				} `json:"data"`
			}
			if _, err := s.call(ctx, fmt.Sprintf("%s/game/%d?types=static&nsfw=false&humor=false&limit=20%s", k.endpoint, g.ID, k.filter), &a); err != nil {
				return r, err
			}
			for i, im := range a.Data {
				if i == 20 {
					break
				}
				if !s.ours(im.URL) {
					continue
				}
				title := g.Name
				if im.Style != "" {
					title += " (" + strings.ReplaceAll(im.Style, "_", " ") + ")"
				}
				r.Candidates = append(r.Candidates, store.Candidate{ID: store.HashID("steamgriddb", k.kind, fmt.Sprint(im.ID)), Kind: k.kind,
					Source: s.ID(), Title: title, URL: im.URL})
			}
		}
	}
	if id != 0 {
		r.Confident = []string{store.BoxArt, store.Logo}
	}
	return r, nil
}

func (s *steamGridDB) ours(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Hostname() == s.imageHost || u.Scheme == "https" && strings.HasSuffix(u.Hostname(), "."+s.imageHost))
}

// Image needs no key, so none is sent.
func (s *steamGridDB) Image(ctx context.Context, c store.Candidate) ([]byte, error) {
	if !s.ours(c.URL) {
		return nil, fmt.Errorf("unexpected image address")
	}
	code, b, err := s.images.get(ctx, c.URL, artwork.MaxBytes)
	if err == nil && code != http.StatusOK {
		err = fmt.Errorf("SteamGridDB answered with error %d", code)
	}
	return b, err
}
