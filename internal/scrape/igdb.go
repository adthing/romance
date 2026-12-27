package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"romance/internal/artwork"
	"romance/internal/config"
	"romance/internal/romname"
	"romance/internal/store"
)

// igdb uses the IGDB API, which authenticates through Twitch.
type igdb struct {
	key                  atomic.Pointer[config.IGDB]
	auth, api, imageHost string
	c, images            *client

	mu      sync.Mutex
	token   string
	expires time.Time
}

func newIGDB(k config.IGDB) *igdb {
	i := &igdb{auth: "https://id.twitch.tv/oauth2/token", api: "https://api.igdb.com/v4/games",
		imageHost: "https://images.igdb.com/igdb/image/upload/",
		c:         newClient(260 * time.Millisecond), images: newClient(100 * time.Millisecond)}
	i.key.Store(&k)
	return i
}

// setKey switches to another key, which needs a new login.
func (i *igdb) setKey(k config.IGDB) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.key.Store(&k)
	i.token = ""
}

func (i *igdb) ID() string   { return "igdb" }
func (i *igdb) Name() string { return "IGDB" }
func (i *igdb) Ready() string {
	if k := i.key.Load(); k.ClientID == "" || k.ClientSecret == "" {
		return "Add the client ID and client secret in Settings."
	}
	return ""
}

func (i *igdb) login(ctx context.Context) (string, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.token != "" && time.Now().Before(i.expires) {
		return i.token, nil
	}
	k := i.key.Load()
	form := url.Values{"client_id": {k.ClientID}, "client_secret": {k.ClientSecret}, "grant_type": {"client_credentials"}}
	req, err := http.NewRequest("POST", i.auth, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	code, b, err := i.c.do(ctx, req, 1<<20)
	if err != nil {
		return "", err
	}
	if code >= 400 && code < 500 {
		return "", stopf("Twitch rejected the IGDB client ID or secret")
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("Twitch answered with error %d", code)
	}
	var t struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err := decode(b, &t, "Twitch"); err != nil {
		return "", err
	}
	i.token, i.expires = t.Token, time.Now().Add(time.Duration(t.Expires)*time.Second-time.Minute)
	return i.token, nil
}

type igdbImage struct {
	ID string `json:"image_id"`
}
type igdbName struct {
	Name string `json:"name"`
}
type igdbGame struct {
	ID          int         `json:"id"`
	Name        string      `json:"name"`
	Summary     string      `json:"summary"`
	Released    int64       `json:"first_release_date"`
	Rating      float64     `json:"rating"`
	Cover       *igdbImage  `json:"cover"`
	Screenshots []igdbImage `json:"screenshots"`
	Genres      []igdbName  `json:"genres"`
	AltNames    []igdbName  `json:"alternative_names"`
	Companies   []struct {
		Company   igdbName `json:"company"`
		Developer bool     `json:"developer"`
		Publisher bool     `json:"publisher"`
	} `json:"involved_companies"`
	Localized []struct {
		Name   string     `json:"name"`
		Cover  *igdbImage `json:"cover"`
		Region *igdbName  `json:"region"`
	} `json:"game_localizations"`
}

const igdbFields = "fields name,summary,first_release_date,rating,cover.image_id,screenshots.image_id,genres.name," +
	"alternative_names.name,involved_companies.company.name,involved_companies.developer,involved_companies.publisher," +
	"game_localizations.name,game_localizations.cover.image_id,game_localizations.region.name;"

// ask sends one query, logging in when needed.
func (i *igdb) ask(ctx context.Context, body string) ([]igdbGame, error) {
	var games []igdbGame
	for attempt := 0; ; attempt++ {
		token, err := i.login(ctx)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest("POST", i.api, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Client-ID", i.key.Load().ClientID)
		req.Header.Set("Authorization", "Bearer "+token)
		code, b, err := i.c.do(ctx, req, 8<<20)
		if err != nil {
			return nil, err
		}
		if code == http.StatusUnauthorized && attempt == 0 { // expired early
			i.mu.Lock()
			i.token = ""
			i.mu.Unlock()
			continue
		}
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			return nil, stopf("IGDB rejected the login")
		}
		if code == http.StatusTooManyRequests && attempt < 3 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt+1) * time.Second):
			}
			continue
		}
		if code != http.StatusOK {
			return nil, fmt.Errorf("IGDB answered with error %d", code)
		}
		if err := decode(b, &games, "IGDB"); err != nil {
			return nil, err
		}
		return games, nil
	}
}

func (i *igdb) Search(ctx context.Context, q Query) (Result, error) {
	var r Result
	var platforms []string
	for _, s := range q.Systems {
		if s.IGDB != 0 {
			platforms = append(platforms, fmt.Sprint(s.IGDB))
		}
	}
	text := strings.Map(func(c rune) rune {
		if c == '"' || c == '\\' || c < ' ' {
			return ' '
		}
		return c
	}, romname.Clean(q.Name()))
	if len(platforms) == 0 || strings.TrimSpace(text) == "" {
		return r, nil
	}
	var games []igdbGame
	var err error
	id := q.known(i.ID())
	if id != 0 {
		games, err = i.ask(ctx, fmt.Sprintf("%s where id = %d;", igdbFields, id))
	}
	if len(games) == 0 && err == nil {
		id = 0
		games, err = i.ask(ctx, fmt.Sprintf("search %q; %s where platforms = (%s); limit 10;", text, igdbFields, strings.Join(platforms, ",")))
	}
	if err != nil {
		return r, err
	}

	want := romname.Normalize(q.Name())
	same := func(g igdbGame) bool {
		if id != 0 || romname.Normalize(g.Name) == want {
			return true
		}
		return slices.ContainsFunc(g.AltNames, func(n igdbName) bool { return romname.Normalize(n.Name) == want })
	}
	matches := 0
	for _, g := range games {
		if same(g) {
			matches++
		}
	}
	slices.SortStableFunc(games, func(a, b igdbGame) int { return btoi(same(b)) - btoi(same(a)) })
	if q.Text == "" && len(games) > 5 {
		games = games[:5]
	}
	for _, g := range games {
		r.Candidates = append(r.Candidates, i.candidates(g)...)
	}
	if matches == 1 && q.Text == "" {
		first := i.candidates(games[0])
		for _, k := range []string{store.MetaKind, store.BoxArt, store.Screenshot} {
			if slices.ContainsFunc(first, func(c store.Candidate) bool { return c.Kind == k }) {
				r.Confident = append(r.Confident, k)
			}
		}
	}
	return r, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (i *igdb) candidates(g igdbGame) []store.Candidate {
	var out []store.Candidate
	img := func(kind string, im *igdbImage, size, title, region string) {
		if im == nil || im.ID == "" || strings.ContainsAny(im.ID, "/.?#") {
			return
		}
		out = append(out, store.Candidate{ID: store.HashID("igdb", kind, im.ID), Kind: kind, Source: "igdb", Title: title, Region: region,
			URL: i.imageHost + size + "/" + im.ID + ".jpg"})
	}
	m := &store.Meta{Title: g.Name, Description: g.Summary, Rating: g.Rating / 100}
	if g.Released != 0 {
		m.Released = time.Unix(g.Released, 0).UTC().Format("2006-01-02")
	}
	var genres []string
	for _, x := range g.Genres {
		genres = append(genres, x.Name)
	}
	m.Genre = strings.Join(genres, ", ")
	for _, c := range g.Companies {
		if c.Developer && m.Developer == "" {
			m.Developer = c.Company.Name
		}
		if c.Publisher && m.Publisher == "" {
			m.Publisher = c.Company.Name
		}
	}
	out = append(out, store.Candidate{ID: store.HashID("igdb", "meta", fmt.Sprint(g.ID)), Kind: store.MetaKind, Source: "igdb", Title: g.Name, Meta: m})
	img(store.BoxArt, g.Cover, "t_720p", g.Name, "")
	for _, l := range g.Localized {
		region, title := "", l.Name
		if l.Region != nil {
			region = l.Region.Name
		}
		if title == "" {
			title = g.Name
		}
		img(store.BoxArt, l.Cover, "t_720p", title, region)
	}
	for n := range g.Screenshots {
		if n == 6 {
			break
		}
		img(store.Screenshot, &g.Screenshots[n], "t_720p", g.Name, "")
	}
	return out
}

func (i *igdb) Image(ctx context.Context, c store.Candidate) ([]byte, error) {
	if !strings.HasPrefix(c.URL, i.imageHost) {
		return nil, fmt.Errorf("unexpected image address")
	}
	code, b, err := i.images.get(ctx, c.URL, artwork.MaxBytes)
	if err == nil && code != http.StatusOK {
		err = fmt.Errorf("IGDB answered with error %d", code)
	}
	return b, err
}
