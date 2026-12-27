package web

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"romance/internal/romname"
	"romance/internal/store"
	"romance/internal/systems"
)

// ruleFields are the form fields readRule reads.
var ruleFields = []string{"q", "genre", "region", "players", "rating"}

func readRule(r *http.Request) store.Rule {
	number := func(k string, top int) int {
		n, _ := strconv.Atoi(r.FormValue(k))
		return min(max(n, 0), top)
	}
	return store.Rule{Q: strings.TrimSpace(r.FormValue("q")), Genre: strings.TrimSpace(r.FormValue("genre")),
		Region: knownRegion(r.FormValue("region")), Players: number("players", 99), Rating: number("rating", 100)}
}

func knownRegion(code string) string {
	if regionName(code) == "" {
		return ""
	}
	return code
}

func regionName(code string) string {
	for _, x := range romname.AllRegions {
		if x.Code == code {
			return x.Name
		}
	}
	return ""
}

func addRule(v url.Values, u store.Rule) {
	for k, x := range map[string]string{"q": u.Q, "genre": u.Genre, "region": u.Region} {
		if x != "" {
			v.Set(k, x)
		}
	}
	for k, n := range map[string]int{"players": u.Players, "rating": u.Rating} {
		if n > 0 {
			v.Set(k, strconv.Itoa(n))
		}
	}
}

// rulePart is one condition, in words.
type rulePart struct{ Field, Text string }

func ruleParts(u store.Rule) (out []rulePart) {
	if u.Q != "" {
		out = append(out, rulePart{"q", "“" + u.Q + "”"})
	}
	if u.Genre != "" {
		out = append(out, rulePart{"genre", u.Genre})
	}
	if u.Region != "" {
		out = append(out, rulePart{"region", regionName(u.Region)})
	}
	if u.Players > 0 {
		out = append(out, rulePart{"players", playersText(u.Players)})
	}
	if u.Rating > 0 {
		out = append(out, rulePart{"rating", ratingText(u.Rating)})
	}
	return
}

func playersText(n int) string { return strconv.Itoa(n) + " or more players" }
func ratingText(n int) string  { return "rated " + strconv.Itoa(n) + "% or more" }

// setSummary says what a set takes by itself, or returns "".
func setSummary(c *store.Set) string {
	if len(c.Systems) == 0 && c.Only.Empty() {
		return ""
	}
	var l []string
	for i, id := range c.Systems {
		if i == 3 && len(c.Systems) > 4 {
			l = append(l, plural(len(c.Systems)-3, "more system", "more systems"))
			break
		}
		l = append(l, systems.Name(id))
	}
	if l == nil {
		l = []string{"All systems"}
	}
	for _, p := range ruleParts(c.Only) {
		l = append(l, p.Text)
	}
	if c.Version != "" {
		l = append(l, "one version of each")
	}
	return strings.Join(l, ", ")
}

// choices are what the filter fields offer. What is in use is always listed,
// even if no game has it any more: otherwise saving a form would drop it.
type choices struct {
	Genres           []string
	Regions          []romname.Region
	Players, Ratings []int
}

func (s *Server) choices(u store.Rule) choices {
	genres, regions := map[string]bool{}, map[string]bool{u.Region: true}
	for _, g := range s.St.Games() {
		if g.Missing {
			continue
		}
		if c := g.Pick(store.MetaKind); c != nil && c.Meta != nil {
			for _, x := range c.Meta.Genres() {
				genres[x] = true
			}
		}
		for _, x := range romname.Regions(g.Base()) {
			regions[x] = true
		}
	}
	if u.Genre != "" {
		genres[u.Genre] = true
	}
	c := choices{Players: []int{2, 3, 4}, Ratings: []int{60, 70, 80, 90}}
	for x := range genres {
		c.Genres = append(c.Genres, x)
	}
	slices.SortFunc(c.Genres, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	for _, x := range romname.AllRegions {
		if regions[x.Code] {
			c.Regions = append(c.Regions, x)
		}
	}
	keep := func(l []int, n int) []int {
		if n > 0 && !slices.Contains(l, n) {
			l = append(l, n)
			slices.Sort(l)
		}
		return l
	}
	c.Players, c.Ratings = keep(c.Players, u.Players), keep(c.Ratings, u.Rating)
	return c
}

// details are the fields for a game's text, as typed.
type details struct{ Title, Description, Developer, Publisher, Genre, Released, Players, Rating string }

var detailFields = []string{"title", "description", "developer", "publisher", "genre", "released", "players", "rating"}

func detailsOf(m *store.Meta) details {
	if m == nil {
		return details{}
	}
	d := details{m.Title, m.Description, m.Developer, m.Publisher, m.Genre, m.Released, m.Players, ""}
	if n := m.Percent(); n > 0 {
		d.Rating = strconv.Itoa(n)
	}
	return d
}

func readDetails(r *http.Request) details {
	f := func(k string) string {
		return strings.TrimSpace(strings.ReplaceAll(r.FormValue(k), "\r\n", "\n"))
	}
	return details{f("title"), f("description"), f("developer"), f("publisher"), f("genre"), f("released"), f("players"), f("rating")}
}

var playersRe = regexp.MustCompile(`^[1-9]\d?(-[1-9]\d?|\+)?$`)

const maxDescription = 10000

// meta checks what was typed.
func (d details) meta() (*store.Meta, error) {
	if d == (details{}) {
		return nil, fieldError{"title", "fill in at least one detail"}
	}
	if utf8.RuneCountInString(d.Description) > maxDescription {
		return nil, fieldError{"description", "the description is too long. Use up to 10,000 characters"}
	}
	m := &store.Meta{Title: d.Title, Description: d.Description, Developer: d.Developer, Publisher: d.Publisher, Genre: d.Genre,
		Released: d.Released, Players: strings.ReplaceAll(d.Players, " ", "")}
	if d.Released != "" {
		_, err := time.Parse("2006-01-02"[:min(len(d.Released), 10)], d.Released)
		if n := len(d.Released); err != nil || n != 4 && n != 7 && n != 10 {
			return nil, fieldError{"released", "write the date as 1992, 1992-08 or 1992-08-27"}
		}
	}
	if m.Players != "" && !playersRe.MatchString(m.Players) {
		return nil, fieldError{"players", "write the players as 1, 1-4 or 4+"}
	}
	if d.Rating != "" {
		n, err := strconv.Atoi(strings.TrimSuffix(d.Rating, "%"))
		if err != nil || n < 1 || n > 100 {
			return nil, fieldError{"rating", "write the rating as a whole number from 1 to 100, or leave it empty"}
		}
		m.Rating = float64(n) / 100
	}
	return m, nil
}

// saveDetails keeps the user's own text as one more choice, and uses it.
func (s *Server) saveDetails(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d := readDetails(r)
	m, err := d.meta()
	if err == nil {
		c := store.Candidate{ID: store.HashID("edit", m.Title, m.Description, m.Developer, m.Publisher, m.Genre, m.Released, m.Players, strconv.Itoa(m.Percent())),
			Kind: store.MetaKind, Source: "edit", Title: m.Title, Meta: m}
		_, err = s.St.UpdateGame(id, func(g *store.Game) error {
			if c.Title == "" {
				c.Title = g.Base()
			}
			g.AddCandidate(c)
			g.Select(store.MetaKind, c.ID)
			return nil
		})
	}
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		back(w, r, again(gameURL(id, ""), r, err, detailFields...)+"#details", "", err)
		return
	}
	back(w, r, gameURL(id, ""), "Details saved", nil)
}
