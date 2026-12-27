package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"romance/internal/artwork"
	"romance/internal/config"
	"romance/internal/romname"
	"romance/internal/store"
)

// screenScraper uses screenscraper.fr, which can recognise ROMs by content.
type screenScraper struct {
	key atomic.Pointer[config.ScreenScraper]
	api string
	c   *client

	files *http.Client // manuals are too big for the usual time limit
}

// Files up to this size are identified by hash, bigger ones by name and size.
const hashLimit = 64 << 20

func newScreenScraper(k config.ScreenScraper) *screenScraper {
	s := &screenScraper{api: "https://api.screenscraper.fr/api2/", c: newClient(1200 * time.Millisecond), files: &http.Client{Timeout: 10 * time.Minute}}
	s.key.Store(&k)
	return s
}

func (s *screenScraper) ID() string   { return "screenscraper" }
func (s *screenScraper) Name() string { return "ScreenScraper" }
func (s *screenScraper) Ready() string {
	if k := s.key.Load(); k.DevID == "" || k.DevPassword == "" {
		return "Add the developer ID and developer password in Settings."
	}
	return ""
}

func (s *screenScraper) sign(v url.Values) {
	k := s.key.Load()
	v.Set("devid", k.DevID)
	v.Set("devpassword", k.DevPassword)
	v.Set("softname", "romance")
	if k.User != "" {
		v.Set("ssid", k.User)
		v.Set("sspassword", k.Password)
	}
}

// text accepts strings, numbers and {"text": ...} objects, which the API mixes.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch v := v.(type) {
	case string:
		*t = text(v)
	case float64:
		*t = text(strconv.FormatFloat(v, 'f', -1, 64))
	case map[string]any:
		if s, ok := v["text"].(string); ok {
			*t = text(s)
		}
	}
	return nil
}

type ssText struct {
	Region text `json:"region"`
	Lang   text `json:"langue"`
	Text   text `json:"text"`
}

type ssGame struct {
	ID        text     `json:"id"`
	Names     []ssText `json:"noms"`
	Synopsis  []ssText `json:"synopsis"`
	Dates     []ssText `json:"dates"`
	Developer text     `json:"developpeur"`
	Publisher text     `json:"editeur"`
	Players   text     `json:"joueurs"`
	Rating    text     `json:"note"` // out of 20
	Genres    []struct {
		Names []ssText `json:"noms"`
	} `json:"genres"`
	Medias []struct {
		Type   text `json:"type"`
		URL    text `json:"url"`
		Region text `json:"region"`
	} `json:"medias"`
	ROM struct {
		MD5 text `json:"rommd5"`
		CRC text `json:"romcrc"`
	} `json:"rom"`
}

func (s *screenScraper) call(ctx context.Context, endpoint string, v url.Values) ([]byte, error) {
	s.sign(v)
	v.Set("output", "json")
	for attempt := 0; ; attempt++ {
		code, b, err := s.c.get(ctx, s.api+endpoint+"?"+v.Encode(), 32<<20)
		if err != nil {
			return nil, err
		}
		switch code {
		case http.StatusOK:
			return b, nil
		case http.StatusNotFound:
			return nil, nil
		case 401, 423:
			return nil, stopf("ScreenScraper is closed or overloaded right now")
		case 403:
			return nil, rejected(b)
		case 426:
			return nil, stopf("ScreenScraper has blocked this version of romance")
		case 430, 431:
			return nil, stopf("today's ScreenScraper quota is used up")
		case 429:
			if attempt < 3 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(time.Duration(attempt+1) * 5 * time.Second):
				}
				continue
			}
			return nil, stopf("ScreenScraper is limiting requests. Try again later")
		default:
			return nil, fmt.Errorf("ScreenScraper answered with error %d", code)
		}
	}
}

// rejected explains a 403. ScreenScraper uses it for both logins, and only its
// message says which one is wrong. The message itself is never shown.
func rejected(body []byte) error {
	switch msg := strings.ToLower(string(body)); {
	case strings.Contains(msg, "utilisateur"):
		return stopf("ScreenScraper rejected your account. Check your username and password in Settings")
	case strings.Contains(msg, "veloppeur"): // leaves out the é, whatever its encoding
		return stopf("ScreenScraper rejected the developer credentials. Check the developer ID and developer password in Settings")
	}
	return stopf("ScreenScraper refused access. Check the developer credentials and your account in Settings")
}

func (s *screenScraper) Search(ctx context.Context, q Query) (Result, error) {
	var r Result
	for _, sys := range q.Systems {
		if sys.ScreenScraper == 0 {
			continue
		}
		v := url.Values{"systemeid": {fmt.Sprint(sys.ScreenScraper)}}
		var games []ssGame
		var md5 string
		if q.Text != "" {
			v.Set("recherche", q.Text)
			b, err := s.call(ctx, "jeuRecherche.php", v)
			if err != nil {
				return r, err
			}
			var a struct {
				Response struct {
					Games []ssGame `json:"jeux"`
				} `json:"response"`
			}
			if b != nil {
				if err := decode(b, &a, "ScreenScraper"); err != nil {
					return r, err
				}
			}
			games = a.Response.Games
		} else {
			f := q.Game.LaunchFile()
			v.Set("romtype", "rom")
			v.Set("romnom", path.Base(f.Path))
			v.Set("romtaille", fmt.Sprint(f.Size))
			ext := strings.ToLower(path.Ext(f.Path))
			if f.Size <= hashLimit && ext != ".cue" && ext != ".m3u" {
				h, err := q.Hashes()
				if err != nil {
					return r, err
				}
				md5 = h.MD5
				v.Set("crc", h.CRC)
				v.Set("md5", h.MD5)
				v.Set("sha1", h.SHA1)
			}
			b, err := s.call(ctx, "jeuInfos.php", v)
			if err != nil {
				return r, err
			}
			var a struct {
				Response struct {
					Game ssGame `json:"jeu"`
				} `json:"response"`
			}
			if b != nil {
				if err := decode(b, &a, "ScreenScraper"); err != nil {
					return r, err
				}
				games = []ssGame{a.Response.Game}
			}
		}
		for _, g := range games {
			if g.ID == "" || g.ID == "0" { // an empty search returns a blank game
				continue
			}
			byHash := md5 != "" && strings.EqualFold(string(g.ROM.MD5), md5)
			cs := s.candidates(g, q.Game.Base())
			if q.Text == "" && len(cs) > 0 {
				sure := byHash || romname.Normalize(cs[0].Title) == romname.Normalize(q.Game.Base())
				regions := romname.Regions(q.Game.Base())
				for _, k := range append([]string{store.MetaKind, store.Manual}, store.ArtKinds...) {
					i := slices.IndexFunc(cs, func(c store.Candidate) bool { return c.Kind == k })
					if i < 0 || !sure {
						continue
					}
					n := 0
					for _, c := range cs {
						n += btoi(c.Kind == k)
					}
					// With several versions, only the ROM's own region is certain.
					if n == 1 || slices.Contains(regions, cs[i].Region) {
						r.Confident = append(r.Confident, k)
					}
				}
			}
			r.Candidates = append(r.Candidates, cs...)
		}
		if len(r.Candidates) > 0 {
			break
		}
	}
	return r, nil
}

func pick(ts []ssText, want ...string) string {
	for _, w := range want {
		for _, t := range ts {
			if string(t.Region) == w || string(t.Lang) == w {
				return string(t.Text)
			}
		}
	}
	if len(ts) > 0 {
		return string(ts[0].Text)
	}
	return ""
}

var ssKinds = map[string]string{"box-2D": store.BoxArt, "ss": store.Screenshot, "sstitle": store.TitleShot, "wheel": store.Logo, "wheel-hd": store.Logo, "manuel": store.Manual}

func (s *screenScraper) candidates(g ssGame, rom string) []store.Candidate {
	regions := append(romname.Regions(rom), "wor", "us", "eu", "ss", "jp")
	title := pick(g.Names, regions...)
	m := &store.Meta{Title: title, Description: pick(g.Synopsis, "en"), Developer: string(g.Developer), Publisher: string(g.Publisher),
		Players: string(g.Players), Released: pick(g.Dates, regions...)}
	if n, err := strconv.ParseFloat(string(g.Rating), 64); err == nil {
		m.Rating = n / 20
	}
	var genres []string
	for _, x := range g.Genres {
		if n := pick(x.Names, "en"); n != "" {
			genres = append(genres, n)
		}
	}
	m.Genre = strings.Join(genres, ", ")
	out := []store.Candidate{{ID: store.HashID("screenscraper", "meta", string(g.ID)), Kind: store.MetaKind, Source: s.ID(), Title: title, Meta: m}}
	for _, md := range g.Medias {
		kind, ok := ssKinds[string(md.Type)]
		if !ok {
			continue
		}
		clean := stripKeys(string(md.URL))
		if clean == "" {
			continue
		}
		out = append(out, store.Candidate{ID: store.HashID("screenscraper", string(g.ID), string(md.Type), string(md.Region)), Kind: kind, Source: s.ID(),
			Title: title, Region: string(md.Region), URL: clean})
	}
	order := func(c store.Candidate) int {
		if c.Kind == store.MetaKind {
			return -1
		}
		if i := slices.Index(regions, c.Region); i >= 0 {
			return i
		}
		return len(regions)
	}
	slices.SortStableFunc(out, func(a, b store.Candidate) int { return order(a) - order(b) })
	return out
}

// stripKeys removes the credentials ScreenScraper puts in its links, so
// that they are never saved.
func stripKeys(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	v := u.Query()
	for _, k := range []string{"devid", "devpassword", "softname", "ssid", "sspassword"} {
		v.Del(k)
	}
	u.RawQuery, u.User = v.Encode(), nil
	return u.String()
}

func (s *screenScraper) Image(ctx context.Context, c store.Candidate) ([]byte, error) {
	return s.media(ctx, s.c.http, c, artwork.MaxBytes)
}

func (s *screenScraper) Manual(ctx context.Context, c store.Candidate) ([]byte, error) {
	b, err := s.media(ctx, s.files, c, artwork.MaxManual)
	// A missing manual or a used-up quota can look like a success.
	if err == nil && artwork.CheckPDF(b) != nil {
		err = errors.New("ScreenScraper didn't send a PDF. The manual may be gone, or your quota used up")
	}
	return b, err
}

func (s *screenScraper) media(ctx context.Context, h *http.Client, c store.Candidate, limit int64) ([]byte, error) {
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, fmt.Errorf("bad address")
	}
	home, _ := url.Parse(s.api)
	// Only send the credentials to ScreenScraper itself, and encrypted.
	if h := u.Hostname(); h != home.Hostname() && h != "screenscraper.fr" && !strings.HasSuffix(h, ".screenscraper.fr") {
		return nil, fmt.Errorf("unexpected address")
	}
	u.Scheme = home.Scheme
	v := u.Query()
	s.sign(v)
	u.RawQuery = v.Encode()
	code, b, err := s.c.getWith(ctx, h, u.String(), limit)
	if err != nil {
		return nil, err
	}
	switch code {
	case http.StatusOK:
		return b, nil
	case 403:
		return nil, rejected(b)
	case 429, 430, 431:
		return nil, stopf("ScreenScraper's limit is reached. Try again later")
	}
	return nil, fmt.Errorf("ScreenScraper answered with error %d", code)
}
