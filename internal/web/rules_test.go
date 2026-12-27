package web

import (
	"net/url"
	"strings"
	"testing"

	"romance/internal/store"
)

func TestEditDetails(t *testing.T) {
	s, h := newServer(t)
	id := s.St.Games()[0].ID
	s.St.UpdateGame(id, func(g *store.Game) error {
		g.AddCandidate(store.Candidate{ID: "found", Kind: store.MetaKind, Source: "igdb", Title: "Found", Meta: &store.Meta{Title: "Found", Rating: .834}})
		g.Select(store.MetaKind, "found")
		return nil
	})
	save := func(v url.Values) string { return do(h, "POST", "/games/"+id+"/details", v).Header().Get("Location") }
	if b := do(h, "GET", "/games/"+id, nil).Body.String(); !strings.Contains(b, `name="title" value="Found"`) || !strings.Contains(b, `name="rating" value="83"`) {
		t.Error("the form should start with the details in use")
	}
	v := url.Values{"title": {"Mine <b>"}, "description": {"One\r\nTwo"}, "genre": {"Puzzle"}, "players": {"1 - 4"}, "released": {"1992-08"}, "rating": {"90%"}}
	if l := save(v); strings.Contains(l, "error=") {
		t.Fatal(l)
	}
	g, _ := s.St.Game(id)
	c := g.Pick(store.MetaKind)
	if want := (store.Meta{Title: "Mine <b>", Description: "One\nTwo", Genre: "Puzzle", Players: "1-4", Released: "1992-08", Rating: .9}); c.Source != "edit" || *c.Meta != want {
		t.Errorf("%+v", c.Meta)
	}
	if g.Candidate("found") == nil || len(g.History) != 2 {
		t.Error("the earlier choice must stay")
	}
	save(v)
	if g, _ = s.St.Game(id); len(g.Candidates) != 2 {
		t.Error("saving the same details twice should add nothing")
	}
	for field, bad := range map[string]string{"released": "1992-13", "players": "four", "rating": "101", "description": strings.Repeat("é", maxDescription+1)} {
		l := save(url.Values{"title": {"Typed"}, field: {bad}})
		if !strings.Contains(l, "field="+field) || !strings.HasSuffix(l, "#details") {
			t.Errorf("%s: %.200s", field, l)
			continue
		}
		b := do(h, "GET", strings.TrimSuffix(l, "#details"), nil).Body.String()
		if !strings.Contains(b, `value="Typed"`) || !strings.Contains(b, field+"-error") || !strings.Contains(b, bad) {
			t.Errorf("%s: the form should keep what was typed and say what is wrong", field)
		}
	}
	if l := save(url.Values{"title": {" "}}); !strings.Contains(l, "error=") {
		t.Error("empty details were saved")
	}
	if g, _ = s.St.Game(id); len(g.Candidates) != 2 {
		t.Error("a mistake must not change anything")
	}
	if l := do(h, "POST", "/games/nope/details", v).Header().Get("Location"); !strings.HasPrefix(l, "/?error=") {
		t.Error(l)
	}
}

func TestFilterAndSmartSet(t *testing.T) {
	s, h := newServer(t)
	id := s.St.Games()[0].ID
	do(h, "POST", "/games/"+id+"/details", url.Values{"title": {"Puzzler"}, "genre": {"Puzzle"}, "rating": {"85"}})
	b := do(h, "GET", "/?genre=Puzzle&rating=80", nil).Body.String()
	if !strings.Contains(b, "/games/"+id) || strings.Count(b, `class="card"`) != 1 {
		t.Error("the filter should leave one game")
	}
	if !strings.Contains(b, `type="hidden" name="genre" value="Puzzle"`) {
		t.Error("“all in this list” needs the filter")
	}
	if !strings.Contains(b, "/sets?genre=Puzzle&amp;new=1&amp;rating=80") {
		t.Error("no link to make a set")
	}
	do(h, "POST", "/bulk", url.Values{"genre": {"Puzzle"}, "name": {"Bulk"}, "do": {"add-all"}, "back": {"/"}})
	if c := s.setNamed("Bulk"); c == nil || len(c.Games) != 1 {
		t.Errorf("%+v", c)
	}
	b = do(h, "GET", "/sets?genre=Puzzle&new=1&rating=80&system=gb", nil).Body.String()
	if !strings.Contains(b, "<option selected>Puzzle") || !strings.Contains(b, `value="80" selected`) || !strings.Contains(b, `value="gb" checked`) {
		t.Error("the new set should start with the filter")
	}
	v := url.Values{"name": {"Puzzles"}, "system": {"gb"}, "genre": {"Puzzle"}, "rating": {"80"}, "version": {"us"}}
	l := do(h, "POST", "/sets", v).Header().Get("Location")
	page, _, _ := strings.Cut(l, "?")
	c := s.setNamed("Puzzles")
	if c == nil || c.Only != (store.Rule{Genre: "Puzzle", Rating: 80}) || c.Version != "us" || len(s.St.GamesIn([]string{c.ID})) != 1 {
		t.Fatalf("%+v", c)
	}
	if b := do(h, "GET", page, nil).Body.String(); !strings.Contains(b, "Game Boy, Puzzle, rated 80% or more, one version of each") {
		t.Error("the set should say what it takes")
	}
	// A mistake keeps the rule that was typed.
	v.Set("name", "Bulk")
	l = do(h, "POST", page, v).Header().Get("Location")
	if b := do(h, "GET", l, nil).Body.String(); !strings.Contains(b, "<option selected>Puzzle") || !strings.Contains(b, "name-error") {
		t.Error("the form lost the rule:", l)
	}
	for _, p := range []string{"/?show=versions", "/?players=x&rating=-5&region=zz", "/?genre=Gone"} {
		if w := do(h, "GET", p, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "</html>") {
			t.Error(p, w.Code)
		}
	}
}
