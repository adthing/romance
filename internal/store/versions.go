package store

import (
	"fmt"
	"slices"

	"romance/internal/romname"
)

// Arcade games need the files of the version they are based on, so one can't
// stand in for another.
var noVersions = map[string]bool{"arcade": true, "neogeo": true}

// groupVersions finds games that are versions of each other: the same name apart
// from its tags, or recognised as the same game by their content, which also
// finds names that differ by region. Games with no other version are left out.
func groupVersions(games []*Game) map[string][]*Game {
	parent := make([]int, len(games))
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	first := map[string]int{}
	for i, g := range games {
		parent[i] = i
		key := romname.Key(g.Base())
		if g.Missing || noVersions[g.System] || key == "" {
			continue
		}
		links := []string{"name|" + key}
		if g.Identity != nil {
			for _, src := range []string{"igdb", "launchbox"} {
				if id := g.Identity.IDs[src]; id != 0 {
					links = append(links, fmt.Sprintf("%s|%d|%s", src, id, romname.Disc(g.Base())))
				}
			}
		}
		for _, l := range links {
			l = g.System + "|" + l
			if j, ok := first[l]; ok {
				parent[root(i)] = root(j)
			} else {
				first[l] = i
			}
		}
	}
	by := map[int][]*Game{}
	for i, g := range games {
		by[root(i)] = append(by[root(i)], g)
	}
	out := map[string][]*Game{}
	for _, gs := range by {
		if len(gs) > 1 {
			for _, g := range gs {
				out[g.ID] = gs
			}
		}
	}
	return out
}

// Auto reports whether a set takes a game by itself, before choosing between
// versions: from its whole systems, its rule, or both. A rule without systems
// covers all of them.
func (c *Set) Auto(g *Game) bool {
	if len(c.Systems) == 0 && c.Only.Empty() {
		return false
	}
	return (len(c.Systems) == 0 || slices.Contains(c.Systems, g.System)) && c.Only.Match(g)
}

// Put adds a game to the set, or takes it out. versions are the game's versions.
func (c *Set) Put(g *Game, in bool, versions []*Game) {
	drop := func(l []string) []string { return slices.DeleteFunc(l, func(x string) bool { return x == g.ID }) }
	c.Excluded = drop(c.Excluded)
	if in {
		// With one version of each, this is also how to choose which one.
		if (c.Version != "" || !c.Auto(g)) && !slices.Contains(c.Games, g.ID) {
			c.Games = append(c.Games, g.ID)
		}
		return
	}
	c.Games = drop(c.Games)
	out := []*Game{g}
	if c.Version != "" && len(versions) > 0 {
		out = versions // or another version would take its place
	}
	for _, v := range out {
		if c.Auto(v) && !slices.Contains(c.Games, v.ID) && !slices.Contains(c.Excluded, v.ID) {
			c.Excluded = append(c.Excluded, v.ID)
		}
	}
}

// games returns the IDs of the present games in the set.
func (c *Set) games(all []*Game, versions map[string][]*Game) map[string]bool {
	picked, excluded, in := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, id := range c.Games {
		picked[id] = true
	}
	for _, id := range c.Excluded {
		excluded[id] = true
	}
	best := map[string]*Game{} // by the first version's ID
	for _, g := range all {
		if g.Missing {
			continue
		}
		if picked[g.ID] {
			in[g.ID] = true
			continue
		}
		if excluded[g.ID] || !c.Auto(g) {
			continue
		}
		vs := versions[g.ID]
		if c.Version == "" || vs == nil {
			in[g.ID] = true
			continue
		}
		if slices.ContainsFunc(vs, func(v *Game) bool { return picked[v.ID] }) {
			continue // the user chose the version
		}
		if b := best[vs[0].ID]; b == nil || romname.Compare(g.Base(), b.Base(), c.Version) < 0 {
			best[vs[0].ID] = g
		}
	}
	for _, g := range best {
		in[g.ID] = true
	}
	return in
}
