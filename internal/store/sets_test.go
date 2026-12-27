package store

import (
	"slices"
	"strings"
	"testing"
)

// library makes games from "system/name" paths. The ID is the name. Its first two characters
// name a folder, so the second can't be a space: Windows drops it.
func library(t *testing.T, paths ...string) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		sys, n, _ := strings.Cut(p, "/")
		if err := s.PutGame(&Game{ID: n, System: sys, Path: p + ".rom"}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *Store) check(t *testing.T, what, set string, want ...string) {
	t.Helper()
	var got []string
	for _, g := range s.GamesIn([]string{set}) {
		got = append(got, g.ID)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func describe(t *testing.T, s *Store, id string, m Meta) {
	t.Helper()
	if _, err := s.UpdateGame(id, func(g *Game) error {
		g.AddCandidate(Candidate{ID: "m", Kind: MetaKind, Meta: &m})
		g.Select(MetaKind, "m")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestVersions(t *testing.T) {
	s := library(t, "snes/Kirby Super Star (U)", "snes/Kirby's Fun Pak (E)", "snes/Kirby's Fun Pak (E) [b1]", "gb/Kirby's Fun Pak (USA)",
		"psx/FF (USA) (Disc 1)", "psx/FF (USA) (Disc 2)", "arcade/sf2", "arcade/sf2 (World)", "snes/Gone (U)", "snes/Gone (E)")
	know := func(id string, igdb int) {
		s.UpdateGame(id, func(g *Game) error { g.Identity = &Identity{IDs: map[string]int{"igdb": igdb}}; return nil })
	}
	know("Kirby's Fun Pak (E)", 1)
	know("FF (USA) (Disc 1)", 7)
	know("FF (USA) (Disc 2)", 7)
	s.UpdateGame("Gone (E)", func(g *Game) error { g.Missing = true; return nil })
	v := s.Versions()
	for _, id := range []string{"FF (USA) (Disc 1)", "sf2", "Gone (U)", "Kirby Super Star (U)", "Kirby's Fun Pak (USA)"} {
		if v[id] != nil {
			t.Errorf("%s has no other version", id)
		}
	}
	if len(v["Kirby's Fun Pak (E)"]) != 2 {
		t.Error("dumps with the same name are versions")
	}
	// The same game under another name, found by its content.
	know("Kirby Super Star (U)", 1)
	if len(s.Versions()["Kirby Super Star (U)"]) != 3 {
		t.Error("recognised games should be grouped, and the groups refreshed after a change")
	}
}

func TestOneVersion(t *testing.T) {
	s := library(t, "snes/Ape (USA)", "snes/Ape (Europe)", "snes/Ape (Japan)", "snes/Bat (Japan)", "snes/C1")
	c, _ := s.UpdateSet("", func(c *Set) error { c.Name, c.Systems, c.Version = "S", []string{"snes"}, "us"; return nil })
	put := func(id string, in bool) {
		g, _ := s.Game(id)
		v := s.Versions()[id]
		s.UpdateSet(c.ID, func(c *Set) error { c.Put(g, in, v); return nil })
	}
	s.check(t, "one of each", c.ID, "Ape (USA)", "Bat (Japan)", "C1")
	put("Ape (Europe)", true)
	s.check(t, "the user's version", c.ID, "Ape (Europe)", "Bat (Japan)", "C1")
	put("Ape (Europe)", false)
	s.check(t, "taking a game out removes every version", c.ID, "Bat (Japan)", "C1")
	put("Ape (Japan)", true)
	s.check(t, "putting one back", c.ID, "Ape (Japan)", "Bat (Japan)", "C1")
	put("Ape (USA)", true)
	s.check(t, "two versions, both chosen", c.ID, "Ape (USA)", "Ape (Japan)", "Bat (Japan)", "C1")
	s.UpdateGame("Ape (USA)", func(g *Game) error { g.Missing = true; return nil })
	s.UpdateGame("Ape (Japan)", func(g *Game) error { g.Missing = true; return nil })
	s.UpdateSet(c.ID, func(c *Set) error { c.Excluded = nil; return nil })
	s.check(t, "a missing choice doesn't hide the version that is there", c.ID, "Ape (Europe)", "Bat (Japan)", "C1")

	// Someone who removed versions by hand keeps the one they left in.
	s.UpdateGame("Ape (USA)", func(g *Game) error { g.Missing = false; return nil })
	d, _ := s.UpdateSet("", func(c *Set) error {
		c.Name, c.Systems, c.Version, c.Excluded = "D", []string{"snes"}, "us", []string{"Ape (USA)"}
		return nil
	})
	s.check(t, "excluded by hand", d.ID, "Ape (Europe)", "Bat (Japan)", "C1")
}

func TestRules(t *testing.T) {
	s := library(t, "gba/Gold Quest (USA)", "gba/Kart (Europe)", "gb/Old Quest (Japan)", "gb/Unknown")
	describe(t, s, "Gold Quest (USA)", Meta{Genre: "Adventure, Role-playing (RPG)", Players: "1", Rating: .8})
	describe(t, s, "Kart (Europe)", Meta{Genre: "Racing", Players: "1-4", Rating: .7})
	describe(t, s, "Old Quest (Japan)", Meta{Genre: "Role-Playing", Players: "4+", Rating: .795})
	for _, x := range []struct {
		what    string
		systems []string
		r       Rule
		want    []string
	}{
		{"nothing chosen", nil, Rule{}, nil},
		{"genre, however it is written", nil, Rule{Genre: "Role-Playing"}, []string{"Gold Quest (USA)", "Old Quest (Japan)"}},
		{"system and genre", []string{"gba"}, Rule{Genre: "role-playing"}, []string{"Gold Quest (USA)"}},
		{"rating, rounded as shown", nil, Rule{Rating: 80}, []string{"Gold Quest (USA)", "Old Quest (Japan)"}},
		{"players", nil, Rule{Players: 4}, []string{"Kart (Europe)", "Old Quest (Japan)"}},
		{"region", nil, Rule{Region: "eu"}, []string{"Kart (Europe)"}},
		{"words", []string{"gb"}, Rule{Q: "QUEST old"}, []string{"Old Quest (Japan)"}},
		{"all of it", nil, Rule{Genre: "Racing", Players: 2, Rating: 70, Region: "eu", Q: "k"}, []string{"Kart (Europe)"}},
	} {
		c, _ := s.UpdateSet("", func(c *Set) error { c.Systems, c.Only = x.systems, x.r; return nil })
		s.check(t, x.what, c.ID, x.want...)
	}

	c, _ := s.UpdateSet("", func(c *Set) error { c.Only, c.Games = Rule{Genre: "Racing"}, []string{"Unknown"}; return nil })
	s.check(t, "added by hand", c.ID, "Kart (Europe)", "Unknown")
	g, _ := s.Game("Kart (Europe)")
	s.UpdateSet(c.ID, func(c *Set) error { c.Put(g, false, nil); return nil })
	s.check(t, "taken out of a rule", c.ID, "Unknown")

	// Everything survives a restart.
	re, err := Open(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	re.check(t, "after a restart", c.ID, "Unknown")
	if n, _ := re.Set(c.ID); n.Only.Genre != "Racing" {
		t.Error("the rule wasn't saved")
	}
}
