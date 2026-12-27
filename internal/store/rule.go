package store

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"romance/internal/romname"
)

// Rule describes games by their name and details. Empty fields match any game.
// A game whose detail isn't known doesn't match a rule about it.
type Rule struct {
	Q       string `json:"q,omitempty"`       // words in the name
	Genre   string `json:"genre,omitempty"`   // as Genres writes it
	Region  string `json:"region,omitempty"`  // a romname region code, from the ROM's name
	Players int    `json:"players,omitempty"` // at least this many can play
	Rating  int    `json:"rating,omitempty"`  // at least this, in percent
}

func (r Rule) Empty() bool { return r == Rule{} }

func (r Rule) Match(g *Game) bool {
	if r.Q != "" {
		text := strings.ToLower(g.Title() + " " + g.Base())
		for w := range strings.FieldsSeq(strings.ToLower(r.Q)) {
			if !strings.Contains(text, w) {
				return false
			}
		}
	}
	if r.Region != "" && !slices.Contains(romname.Regions(g.Base()), r.Region) {
		return false
	}
	if r.Genre == "" && r.Players == 0 && r.Rating == 0 {
		return true
	}
	c := g.Pick(MetaKind)
	if c == nil || c.Meta == nil {
		return false
	}
	m := c.Meta
	return (r.Genre == "" || slices.ContainsFunc(m.Genres(), func(x string) bool { return strings.EqualFold(x, r.Genre) })) &&
		(r.Players == 0 || m.MaxPlayers() >= r.Players) && (r.Rating == 0 || m.Percent() >= r.Rating)
}

// Sources name the same genre differently.
var genreNames = map[string]string{
	"role-playing (rpg)": "Role-Playing", "role playing game": "Role-Playing", "role playing games": "Role-Playing", "rpg": "Role-Playing",
	"sport": "Sports", "platformer": "Platform", "simulator": "Simulation", "shoot'em up": "Shooter", "shoot 'em up": "Shooter",
	"hack and slash/beat 'em up": "Beat 'em Up", "beat'em up": "Beat 'em Up",
	"real time strategy (rts)": "Real-Time Strategy", "turn-based strategy (tbs)": "Turn-Based Strategy",
}

// Genres splits the genre into single ones, with one name for each.
func (m *Meta) Genres() []string {
	var out []string
	for x := range strings.SplitSeq(m.Genre, ",") {
		x = strings.TrimSpace(x)
		if n, ok := genreNames[strings.ToLower(x)]; ok {
			x = n
		}
		if x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

var number = regexp.MustCompile(`\d+`)

// MaxPlayers is the most people who can play, or 0 if that isn't known. Players
// is written as "2", "1-4" or "4+".
func (m *Meta) MaxPlayers() (n int) {
	for _, x := range number.FindAllString(m.Players, -1) {
		i, _ := strconv.Atoi(x)
		n = max(n, i)
	}
	return
}

// Percent is the rating from 1 to 100, or 0 if there is none.
func (m *Meta) Percent() int { return min(int(math.Round(m.Rating*100)), 100) }
