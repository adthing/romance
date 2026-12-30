package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"romance/internal/config"
	"romance/internal/export"
	"romance/internal/jobs"
	"romance/internal/library"
	"romance/internal/romname"
	"romance/internal/scrape"
	"romance/internal/store"
	"romance/internal/systems"
)

const pageSize = 60

type systemCount struct {
	ID, Name string
	Count    int
}

type filter struct {
	System, Show string
	store.Rule
}

func (f filter) Values() url.Values {
	v := url.Values{}
	for k, x := range map[string]string{"system": f.System, "show": f.Show} {
		if x != "" {
			v.Set(k, x)
		}
	}
	addRule(v, f.Rule)
	return v
}

// With returns the filter's address with one value changed, or removed if x is
// empty.
func (f filter) With(k, x string) string {
	v := f.Values()
	v.Del(k)
	if k != "" && x != "" {
		v.Set(k, x)
	}
	return "/?" + v.Encode()
}

// Clear is the address without the rule.
func (f filter) Clear() string {
	f.Rule = store.Rule{}
	return f.With("", "")
}

// NewSet is the address of the form for a set that follows this filter.
func (f filter) NewSet() string {
	f.Show = ""
	v := f.Values()
	v.Set("new", "1")
	return "/sets?" + v.Encode()
}

func readFilter(r *http.Request) filter {
	return filter{r.FormValue("system"), r.FormValue("show"), readRule(r)}
}

// views are the lists of games you can switch between.
var views = [][2]string{{"", "All games"}, {"review", "New choices"}, {"noart", "No box art"}, {"warnings", "With issues"},
	{"versions", "Several versions"}, {"missing", "Missing files"}}

// inView reports whether a view lists g. Missing games are only in their own.
func inView(view string, g *store.Game, found map[string][]library.Issue, versions map[string][]*store.Game) bool {
	if g.Missing != (view == "missing") {
		return false
	}
	switch view {
	case "noart":
		return g.Pick(store.BoxArt) == nil
	case "review":
		return g.Review
	case "warnings":
		return slices.ContainsFunc(found[g.ID], func(i library.Issue) bool { return !i.Ignored })
	case "versions":
		return versions[g.ID] != nil
	}
	return true
}

type viewCount struct {
	ID, Name string
	Count    int
}

// viewCounts counts what each view would list with this filter. It leaves out
// empty ones, except the first and the one in use.
func (s *Server) viewCounts(f filter, found map[string][]library.Issue) []viewCount {
	n := make([]int, len(views))
	versions := s.St.Versions()
	for _, g := range s.St.Games() {
		if f.System != "" && g.System != f.System || !f.Match(g) {
			continue
		}
		for i, v := range views {
			if inView(v[0], g, found, versions) {
				n[i]++
			}
		}
	}
	var out []viewCount
	for i, v := range views {
		if n[i] > 0 || i == 0 || v[0] == f.Show {
			out = append(out, viewCount{v[0], v[1], n[i]})
		}
	}
	return out
}

// match lists the games a filter shows. found is what is wrong with each.
func (s *Server) match(f filter, found map[string][]library.Issue) []*store.Game {
	var versions map[string][]*store.Game
	if f.Show == "versions" {
		versions = s.St.Versions()
	}
	var out []*store.Game
	for _, g := range s.St.Games() {
		if (f.System == "" || g.System == f.System) && inView(f.Show, g, found, versions) && f.Match(g) {
			out = append(out, g)
		}
	}
	if f.Show == "versions" { // keep versions together, wherever their names sort
		slices.SortStableFunc(out, func(a, b *store.Game) int {
			x, y := versions[a.ID][0], versions[b.ID][0]
			return strings.Compare(strings.ToLower(x.Title())+x.ID, strings.ToLower(y.Title())+y.ID)
		})
	}
	return out
}

func (s *Server) systemCounts() (out []systemCount, total int) {
	n := map[string]int{}
	for _, g := range s.St.Games() {
		if !g.Missing {
			n[g.System]++
			total++
		}
	}
	for _, sys := range systems.All() {
		if n[sys.ID] > 0 {
			out = append(out, systemCount{sys.ID, sys.Name, n[sys.ID]})
		}
	}
	return
}

func (s *Server) games(w http.ResponseWriter, r *http.Request) {
	f := readFilter(r)
	found := s.issues()
	gs := s.match(f, found)
	pages := max(1, (len(gs)+pageSize-1)/pageSize)
	n, _ := strconv.Atoi(r.FormValue("page"))
	n = min(max(n, 1), pages)
	counts, total := s.systemCounts()
	keep, undecided := 0, 0 // games whose new choices can be put aside, or not yet
	if f.Show == "review" {
		for _, g := range gs {
			if g.Undecided() {
				undecided++
			} else {
				keep++
			}
		}
	}
	s.render(w, r, "games", "Games", map[string]any{
		"Filter": f, "Parts": ruleParts(f.Rule), "Choices": s.choices(f.Rule), "Games": gs[(n-1)*pageSize : min(n*pageSize, len(gs))], "Matches": len(gs), "Total": total, "Keep": keep, "Undecided": undecided,
		"Systems": counts, "Page": n, "Pages": pages, "Prev": f.With("page", fmt.Sprint(n-1)), "Next": f.With("page", fmt.Sprint(n+1)),
		"Sets": s.St.Sets(), "Scrapers": s.Scrape.Scrapers(), "Issues": found, "IssueCount": s.issueList(found, false).Count, "Library": s.libraryForm(r, "/"),
		"Here": r.URL.RequestURI(), "Views": s.viewCounts(f, found),
	})
}

// scanMessage sums up a scan, leaving out whatever didn't happen.
func scanMessage(rep library.Report) string {
	var l []string
	for _, x := range []struct {
		n    int
		what string
	}{{rep.Added, "new"}, {rep.Changed, "changed"}, {rep.Renamed, "renamed"}} {
		if x.n > 0 {
			l = append(l, fmt.Sprintf("%d %s", x.n, x.what))
		}
	}
	if len(l) == 0 {
		l = append(l, "no changes")
	}
	msg := plural(rep.Total, "game", "games") + ": " + strings.Join(l, ", ") + "."
	if rep.Missing > 0 { // includes games missing since earlier scans
		msg += " " + plural(rep.Missing, "game is", "games are") + " missing."
	}
	if rep.Art > 0 {
		msg += " Artwork imported for " + plural(rep.Art, "game", "games") + "."
	}
	return msg
}

// StartScan begins a library scan in the background.
func (s *Server) StartScan() error {
	_, err := s.Jobs.Start("scan", "Scan library", func(ctx context.Context, h jobs.Handle) error {
		rep, err := s.Lib.Scan(ctx, h.Progress)
		if err != nil {
			return err
		}
		for _, u := range rep.Unknown {
			h.Problem("%s", unknownFolder(u))
		}
		for _, p := range rep.Problems {
			h.Problem("%s", p)
		}
		h.Message(scanMessage(rep))
		return nil
	})
	return err
}

func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	back(w, r, "/activity", "", s.StartScan())
}

// bulk acts on the ticked games, or on everything the filter matches if the
// button ends in -all.
func (s *Server) bulk(w http.ResponseWriter, r *http.Request) {
	to := r.FormValue("back")
	ids := r.Form["game"]
	do, all := strings.CutSuffix(r.FormValue("do"), "-all")
	if all {
		ids = nil
		for _, g := range s.match(readFilter(r), s.issues()) {
			ids = append(ids, g.ID)
		}
	}
	if do == "keep" {
		msg, err := s.keepChoices(ids)
		back(w, r, to, msg, err)
		return
	}
	if len(ids) == 0 {
		back(w, r, to, "", errors.New("tick some games first"))
		return
	}
	if do == "scrape" {
		if err := s.Scrape.StartBatch(s.Jobs, r.Form["scraper"], ids, r.FormValue("refresh") != "", r.FormValue("manuals") != ""); err != nil {
			back(w, r, to, "", err)
			return
		}
		back(w, r, "/activity", "", nil)
		return
	}
	id, name := r.FormValue("set"), strings.TrimSpace(r.FormValue("name"))
	if id == "" && name == "" {
		back(w, r, to, "", errors.New("choose a set or name a new one"))
		return
	}
	if c := s.setNamed(name); id == "" && c != nil {
		id = c.ID // the "new" set exists already
	}
	// Look games up first: the store is locked while a set is updated.
	var picked []*store.Game
	for _, id := range ids {
		if g, ok := s.St.Game(id); ok {
			picked = append(picked, g)
		}
	}
	c, err := s.St.UpdateSet(id, func(c *store.Set) error {
		if id == "" {
			c.Name = name
		}
		for _, g := range picked {
			c.Put(g, true, nil)
		}
		return nil
	})
	if err != nil {
		back(w, r, to, "", err)
		return
	}
	back(w, r, to, plural(len(picked), "game is", "games are")+" in “"+c.Name+"”", nil)
}

// keepChoices marks the new choices of these games as seen, except where a cover
// or details still have to be chosen. No choice changes.
func (s *Server) keepChoices(ids []string) (string, error) {
	kept, undecided := 0, 0
	skip := errors.New("nothing to keep")
	for _, id := range ids {
		_, err := s.St.UpdateGame(id, func(g *store.Game) error {
			switch {
			case !g.Review:
				return skip
			case g.Undecided():
				undecided++
				return skip
			}
			g.Reviewed()
			return nil
		})
		if err == nil {
			kept++
		} else if err != skip && !errors.Is(err, store.ErrNotFound) {
			return "", err
		}
	}
	msg := "Kept your current choices for " + plural(kept, "game", "games") + "."
	if undecided > 0 {
		msg += " " + plural(undecided, "game still needs", "games still need") + " a cover or details chosen."
	}
	return msg, nil
}

type kindView struct {
	Kind       string
	Selected   *store.Candidate
	Candidates []store.Candidate
}

func (s *Server) game(w http.ResponseWriter, r *http.Request) {
	g, ok := s.St.Game(r.PathValue("id"))
	if !ok {
		s.notFound(w, r)
		return
	}
	var kinds []kindView
	var none []string // kinds with nothing to choose from
	for _, k := range append(slices.Clone(store.ArtKinds), store.MetaKind, store.Manual) {
		v := kindView{Kind: k, Selected: g.Pick(k)}
		for _, c := range g.Candidates {
			if c.Kind == k {
				v.Candidates = append(v.Candidates, c)
			}
		}
		if v.Candidates == nil && k != store.MetaKind { // you can always write details
			none = append(none, k)
			continue
		}
		slices.SortStableFunc(v.Candidates, func(a, b store.Candidate) int { // new ones first
			switch {
			case g.IsNew(a) == g.IsNew(b):
				return 0
			case g.IsNew(a):
				return -1
			}
			return 1
		})
		kinds = append(kinds, v)
	}
	fresh := 0
	for _, c := range g.Candidates {
		if g.IsNew(c) {
			fresh++
		}
	}
	hist := slices.Clone(g.History)
	slices.Reverse(hist)
	type member struct {
		*store.Set
		In bool
	}
	var cols []member
	for _, c := range s.St.Sets() {
		in := slices.ContainsFunc(s.St.GamesIn([]string{c.ID}), func(x *store.Game) bool { return x.ID == g.ID })
		cols = append(cols, member{c, in})
	}
	var versions []*store.Game
	for _, v := range s.St.Versions()[g.ID] {
		if v.ID != g.ID {
			versions = append(versions, v)
		}
	}
	var form details
	if c := g.Pick(store.MetaKind); c != nil {
		form = detailsOf(c.Meta)
	}
	if failed(r) {
		form = readDetails(r)
	}
	text := r.FormValue("text")
	if text == "" {
		text = romname.Clean(g.Base())
	}
	s.render(w, r, "game", g.Title(), map[string]any{
		"Game": g, "Kinds": kinds, "Fresh": fresh, "None": none, "History": hist, "Sets": cols, "Scrapers": s.Scrape.Scrapers(),
		"Issues": s.issues()[g.ID], "Versions": versions, "Details": form, "Failed": failed(r), "Wrong": wrong(r), "Genres": s.choices(store.Rule{}).Genres,
		"Text": text, "ArtKinds": store.ArtKinds,
	})
}

type coverRow struct {
	Game   *store.Game
	Used   string // ID of the cover in use, if any
	Covers []store.Candidate
}

// allRegions compares every cover, including those with no known region.
const allRegions = "all"

// compareCovers lists a game's covers from a region, after the one they would
// replace. Once a cover from the region is in use, that is the last other one
// used, so rows keep their order and switching back is one click. It reports
// false if there is nothing to compare.
func compareCovers(g *store.Game, region string) (coverRow, bool) {
	row := coverRow{Game: g}
	inRegion := func(c *store.Candidate) bool {
		return region == allRegions || slices.Contains(romname.RegionCodes(c.Region), region)
	}
	var found []store.Candidate
	for i := range g.Candidates {
		if c := &g.Candidates[i]; c.Kind == store.BoxArt && inRegion(c) {
			found = append(found, *c)
		}
	}
	other := g.Pick(store.BoxArt)
	if len(found) == 0 || region == allRegions && len(found) == 1 && other != nil {
		return row, false
	}
	if other != nil {
		row.Used = other.ID
	}
	for i := len(g.History) - 1; i >= 0 && (other == nil || inRegion(other)); i-- {
		if h := g.History[i]; h.Kind == store.BoxArt {
			other = g.Candidate(h.Candidate)
		}
	}
	if other != nil && !inRegion(other) {
		row.Covers = append(row.Covers, *other)
	}
	row.Covers = append(row.Covers, found...)
	return row, true
}

// covers shows the covers in use next to the others, from every region unless
// one is chosen.
func (s *Server) covers(w http.ResponseWriter, r *http.Request) {
	system, region := r.FormValue("system"), r.FormValue("region")
	gs := s.match(filter{System: system}, nil)
	has := map[string]bool{}
	for _, g := range gs {
		for _, c := range g.Candidates {
			if c.Kind == store.BoxArt {
				for _, code := range romname.RegionCodes(c.Region) {
					has[code] = true
				}
			}
		}
	}
	if region != allRegions && !slices.ContainsFunc(romname.AllRegions, func(x romname.Region) bool { return x.Code == region }) {
		region = allRegions
	}
	// Keep the chosen region listed even when nothing was found for it.
	regions := []romname.Region{{Code: allRegions, Name: "All"}}
	name := ""
	for _, x := range romname.AllRegions {
		if x.Code == region {
			name = x.Name
		}
		if has[x.Code] || x.Code == region {
			regions = append(regions, x)
		}
	}
	var rows []coverRow
	for _, g := range gs {
		if row, ok := compareCovers(g, region); ok {
			rows = append(rows, row)
		}
	}
	pages := max(1, (len(rows)+pageSize-1)/pageSize)
	n, _ := strconv.Atoi(r.FormValue("page"))
	n = min(max(n, 1), pages)
	link := func(page int) string {
		return "/covers?" + url.Values{"system": {system}, "region": {region}, "page": {strconv.Itoa(page)}}.Encode()
	}
	counts, _ := s.systemCounts()
	s.render(w, r, "covers", "Compare covers", map[string]any{
		"System": system, "Region": region, "RegionName": name, "Regions": regions, "Systems": counts, "All": region == allRegions,
		"Rows": rows[(n-1)*pageSize : min(n*pageSize, len(rows))], "Matches": len(rows), "Without": len(gs) - len(rows),
		"Page": n, "Pages": pages, "Prev": link(n - 1), "Next": link(n + 1), "Here": link(n),
	})
}

func (s *Server) serveCandidate(w http.ResponseWriter, r *http.Request, id, cand string) {
	c, err := s.Scrape.Ensure(r.Context(), id, cand)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			http.Error(w, "The image couldn't be loaded: "+err.Error(), http.StatusBadGateway)
			return
		}
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, s.Scrape.ArtPath(c))
}

func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	g, ok := s.St.Game(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	if c := g.Candidate(r.PathValue("cand")); c == nil || !slices.Contains(store.ArtKinds, c.Kind) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	s.serveCandidate(w, r, g.ID, r.PathValue("cand"))
}

func (s *Server) selectedArt(w http.ResponseWriter, r *http.Request) {
	g, ok := s.St.Game(r.PathValue("id"))
	if ok {
		if c := g.Pick(r.PathValue("kind")); c != nil && slices.Contains(store.ArtKinds, c.Kind) {
			w.Header().Set("Cache-Control", "no-cache")
			s.serveCandidate(w, r, g.ID, c.ID)
			return
		}
	}
	http.NotFound(w, r)
}

// manual shows a PDF in the browser, downloading it first if needed.
func (s *Server) manual(w http.ResponseWriter, r *http.Request) {
	g, ok := s.St.Game(r.PathValue("id"))
	if !ok {
		s.notFound(w, r)
		return
	}
	if c := g.Candidate(r.PathValue("cand")); c == nil || c.Kind != store.Manual {
		s.notFound(w, r)
		return
	}
	c, err := s.Scrape.Ensure(r.Context(), g.ID, r.PathValue("cand"))
	if err != nil {
		back(w, r, gameURL(g.ID, ""), "", fmt.Errorf("the manual couldn't be opened: %w", err))
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": g.Base() + ".pdf"}))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, s.Scrape.ArtPath(c))
}

func gameURL(id, frag string) string { return "/games/" + url.PathEscape(id) + frag }

func (s *Server) selectCandidate(w http.ResponseWriter, r *http.Request) {
	id, kind, cand := r.PathValue("id"), r.FormValue("kind"), r.FormValue("candidate")
	err := func() error {
		if kind != store.MetaKind && kind != store.Manual && !slices.Contains(store.ArtKinds, kind) {
			return errors.New("unknown artwork type")
		}
		if cand != "" {
			c, err := s.Scrape.Ensure(r.Context(), id, cand)
			if err != nil {
				return err
			}
			if c.Kind != kind {
				return errors.New("that belongs to another artwork type")
			}
		}
		_, err := s.St.UpdateGame(id, func(g *store.Game) error {
			g.Select(kind, cand)
			g.Reviewed()
			return nil
		})
		return err
	}()
	to := gameURL(id, "#"+kind)
	if b := r.FormValue("back"); b != "" {
		to = b
		if err != nil {
			to, _, _ = strings.Cut(b, "#") // errors are shown at the top
		}
	}
	back(w, r, to, "", err)
}

func (s *Server) reviewed(w http.ResponseWriter, r *http.Request) {
	_, err := s.St.UpdateGame(r.PathValue("id"), func(g *store.Game) error { g.Reviewed(); return nil })
	back(w, r, gameURL(r.PathValue("id"), ""), "Kept your current choices", err)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	id, text := r.PathValue("id"), strings.TrimSpace(r.FormValue("text"))
	g, ok := s.St.Game(id)
	if !ok {
		s.notFound(w, r)
		return
	}
	q := text
	if text == romname.Clean(g.Base()) {
		q = "" // unchanged: let sources use the ROM itself, which is more precise
	}
	n, asked := 0, 0
	var errs []error
	for _, sid := range r.Form["scraper"] {
		sc, ok := s.Scrape.Scraper(sid)
		if !ok || sc.Ready() != "" {
			continue
		}
		asked++
		m, err := s.Scrape.Run(r.Context(), sc, id, q)
		n += m
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", sc.Name(), err))
		}
	}
	if asked == 0 {
		errs = append(errs, errors.New("choose at least one source that is set up"))
	}
	msg := "No new results"
	if n > 0 {
		msg = plural(n, "new result", "new results")
	}
	back(w, r, gameURL(id, "?text="+url.QueryEscape(text)), msg, errors.Join(errs...))
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	id, kind := r.PathValue("id"), r.FormValue("kind")
	f, h, err := r.FormFile("image")
	if err == nil {
		defer f.Close()
		var b []byte
		if b, err = io.ReadAll(f); err == nil {
			err = s.Scrape.Upload(id, kind, h.Filename, b)
		}
	} else {
		err = errors.New("choose an image of up to 25 MB, or a PDF of up to 100 MB")
	}
	back(w, r, gameURL(id, "#"+kind), store.KindName(kind)+" added", err)
}

func (s *Server) sets(w http.ResponseWriter, r *http.Request) {
	type row struct {
		*store.Set
		Count   int
		Size    int64
		Covers  []*store.Game // a few games that have one
		Devices []string
	}
	var rows []row
	for _, c := range s.St.Sets() {
		gs := s.St.GamesIn([]string{c.ID})
		x := row{Set: c, Count: len(gs)}
		for _, g := range gs {
			x.Size += g.Size()
			if len(x.Covers) < 6 && g.Pick(store.BoxArt) != nil {
				x.Covers = append(x.Covers, g)
			}
		}
		for _, d := range s.St.Devices() {
			if slices.Contains(d.Sets, c.ID) {
				x.Devices = append(x.Devices, d.Name)
			}
		}
		rows = append(rows, x)
	}
	counts, _ := s.systemCounts()
	c := &store.Set{}
	open := failed(r) || r.FormValue("new") != "" // new: from the filter on the Games page
	if open {
		c = typedSet(r)
	}
	s.render(w, r, "sets", "Sets", map[string]any{"Rows": rows, "Systems": counts, "Form": c, "Open": open, "Choices": s.choices(c.Only), "AllRegions": romname.AllRegions, "Wrong": wrong(r)})
}

// typedSet reads the set form.
func typedSet(r *http.Request) *store.Set {
	r.ParseForm()
	return &store.Set{Name: strings.TrimSpace(r.FormValue("name")), Systems: r.Form["system"], Only: readRule(r), Version: knownRegion(r.FormValue("version"))}
}

var setFields = append([]string{"name", "system", "version"}, ruleFields...)

func fillSet(r *http.Request) func(*store.Set) error {
	return func(c *store.Set) error {
		f := typedSet(r)
		c.Name, c.Only, c.Version = f.Name, f.Only, f.Version
		if c.Name == "" {
			return fieldError{"name", "give the set a name"}
		}
		c.Systems = nil
		for _, id := range f.Systems {
			if _, ok := systems.Get(id); ok {
				c.Systems = append(c.Systems, id)
			}
		}
		return nil
	}
}

// setNamed finds a set by name, ignoring case, or returns nil.
func (s *Server) setNamed(name string) *store.Set {
	for _, c := range s.St.Sets() {
		if strings.EqualFold(c.Name, strings.TrimSpace(name)) {
			return c
		}
	}
	return nil
}

// saveSet creates or changes a set from its form. Names must differ, because
// sets are chosen by name.
func (s *Server) saveSet(r *http.Request, id string) (*store.Set, error) {
	old, _ := s.St.Set(id)
	name := r.FormValue("name")
	renamed := old == nil || !strings.EqualFold(old.Name, strings.TrimSpace(name))
	if c := s.setNamed(name); c != nil && renamed {
		return nil, fieldError{"name", "you already have a set called “" + c.Name + "”. Choose another name"}
	}
	return s.St.UpdateSet(id, fillSet(r))
}

func (s *Server) createSet(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	c, err := s.saveSet(r, "")
	if err != nil {
		back(w, r, again("/sets", r, err, setFields...), "", err)
		return
	}
	back(w, r, "/sets/"+c.ID, "Set created", nil)
}

func (s *Server) set(w http.ResponseWriter, r *http.Request) {
	c, ok := s.St.Set(r.PathValue("id"))
	if !ok {
		s.notFound(w, r)
		return
	}
	gs := s.St.GamesIn([]string{c.ID})
	var total int64
	for _, g := range gs {
		total += g.Size()
	}
	var excluded []*store.Game
	for _, id := range c.Excluded {
		if g, ok := s.St.Game(id); ok && !g.Missing {
			excluded = append(excluded, g)
		}
	}
	pages := max(1, (len(gs)+pageSize-1)/pageSize)
	n, _ := strconv.Atoi(r.FormValue("page"))
	n = min(max(n, 1), pages)
	counts, _ := s.systemCounts()
	form := c
	if failed(r) {
		form = typedSet(r)
	}
	s.render(w, r, "set", c.Name, map[string]any{"C": c, "Form": form, "Choices": s.choices(form.Only), "AllRegions": romname.AllRegions, "Summary": setSummary(c), "Versions": s.St.Versions(), "Failed": failed(r), "Wrong": wrong(r), "Games": gs[(n-1)*pageSize : min(n*pageSize, len(gs))], "Count": len(gs), "Size": total,
		"Excluded": excluded, "Systems": counts, "Page": n, "Pages": pages, "Prev": fmt.Sprintf("?page=%d", n-1), "Next": fmt.Sprintf("?page=%d", n+1)})
}

func (s *Server) updateSet(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	to := "/sets/" + r.PathValue("id")
	_, err := s.saveSet(r, r.PathValue("id"))
	if err != nil {
		to = again(to, r, err, setFields...)
	}
	back(w, r, to, "Saved", err)
}

func (s *Server) changeSetGame(w http.ResponseWriter, r *http.Request) {
	g, ok := s.St.Game(r.FormValue("game"))
	if !ok {
		s.notFound(w, r)
		return
	}
	versions := s.St.Versions()[g.ID]
	_, err := s.St.UpdateSet(r.PathValue("id"), func(c *store.Set) error {
		c.Put(g, r.FormValue("in") != "", versions)
		return nil
	})
	back(w, r, r.FormValue("back"), "", err)
}

func (s *Server) deleteSet(w http.ResponseWriter, r *http.Request) {
	back(w, r, "/sets", "Set deleted. Your games are untouched.", s.St.DeleteSet(r.PathValue("id")))
}

// deviceState returns a device's frontend and whether its card is ready. A
// frontend with a problem stops exports as much as a missing card does.
func (s *Server) deviceState(d *store.Device) (export.Preset, export.CardState) {
	p, st := export.GetPreset(s.St.FrontendsDir(), d.Preset), export.Check(s.Cfg, d)
	if st.OK && p.Problem != "" {
		st.OK, st.Problem = false, p.Problem
	}
	return p, st
}

// presets lists the frontends to choose from. The current one stays in the list
// even if its file is gone: otherwise the browser would pick another, and
// saving the device would quietly switch to it.
func (s *Server) presets(current string) []export.Preset {
	ps := export.Presets(s.St.FrontendsDir())
	if !slices.ContainsFunc(ps, func(p export.Preset) bool { return p.ID == current }) {
		ps = append(ps, export.GetPreset(s.St.FrontendsDir(), current))
	}
	return ps
}

// toExport sends old addresses to the Export page.
func toExport(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/export", http.StatusFound)
}

func (s *Server) exportPage(w http.ResponseWriter, r *http.Request) {
	type row struct {
		*store.Device
		Preset export.Preset
		State  export.CardState
		Count  int
	}
	var rows []row
	for _, d := range s.St.Devices() {
		p, st := s.deviceState(d)
		rows = append(rows, row{d, p, st, len(s.St.GamesIn(d.Sets))})
	}
	// The page has three forms. Only the one that failed shows the error.
	form := &store.Device{ArtKind: store.BoxArt, Preset: "nextui"}
	var deviceWrong, frontendWrong map[string]string
	deviceFailed, frontendFailed := false, false
	if r.FormValue("form") == "frontend" {
		frontendFailed, frontendWrong = failed(r), wrong(r)
	} else {
		form, deviceFailed, deviceWrong = typed(r, form), failed(r), wrong(r)
	}
	s.render(w, r, "export", "Export", map[string]any{"Rows": rows, "Failed": deviceFailed,
		"Device":    map[string]any{"Form": form, "Wrong": deviceWrong, "Presets": s.presets(form.Preset), "Sets": s.St.Sets(), "ArtKinds": store.ArtKinds, "Drives": export.Drives(s.Cfg)},
		"Frontends": s.frontendRows(),
		"New":       map[string]any{"Failed": frontendFailed, "Wrong": frontendWrong, "Name": r.FormValue("name"), "Start": r.FormValue("start")}})
}

// again returns to a form after an error, with what was typed in its address.
func again(to string, r *http.Request, err error, fields ...string) string {
	v := url.Values{}
	if e := (fieldError{}); errors.As(err, &e) {
		v.Set("field", e.field)
	}
	for _, f := range fields {
		if x := r.PostForm[f]; x != nil {
			v[f] = x
		}
	}
	return to + "?" + v.Encode()
}

// fieldError is a problem with one field of a form, shown beside it.
type fieldError struct{ field, msg string }

func (e fieldError) Error() string { return e.msg }

// wrong returns what is wrong with each field, for templates.
func wrong(r *http.Request) map[string]string {
	if !failed(r) || r.FormValue("field") == "" {
		return nil
	}
	return map[string]string{r.FormValue("field"): sentence(r.FormValue("error"))}
}

// failed reports whether this page follows a form that couldn't be saved.
func failed(r *http.Request) bool {
	return r.FormValue("error") != "" && (r.Form.Has("name") || r.Form.Has("title") || r.Form.Has("library"))
}

var deviceFields = []string{"name", "zip", "path", "preset", "art_kind", "manuals", "set"}

// typed returns the device to show in the form: d, unless saving just failed.
func typed(r *http.Request, d *store.Device) *store.Device {
	if !failed(r) {
		return d
	}
	return &store.Device{Name: r.FormValue("name"), Zip: r.FormValue("zip") != "", Path: r.FormValue("path"), Preset: r.FormValue("preset"),
		ArtKind: r.FormValue("art_kind"), Manuals: r.FormValue("manuals") != "", Sets: r.Form["set"]}
}

func (s *Server) fillDevice(r *http.Request) func(*store.Device) error {
	return func(d *store.Device) error {
		d.Name = strings.TrimSpace(r.FormValue("name"))
		if d.Name == "" {
			return fieldError{"name", "give the device a name"}
		}
		p := strings.TrimSpace(r.FormValue("path"))
		d.Zip = r.FormValue("zip") != ""
		switch {
		case p == "" && !d.Zip:
			return fieldError{"path", "enter the folder where the card is mounted"}
		case p != "" && filepath.IsAbs(p):
			d.Path = filepath.Clean(p)
		case !d.Zip: // a zip doesn't use the path, and keeps the last good one
			return fieldError{"path", "enter a full path, such as " + config.ExampleCard()}
		}
		id := r.FormValue("preset")
		if p := export.GetPreset(s.St.FrontendsDir(), id); id == "" || p.Problem != "" && id != d.Preset {
			return fieldError{"preset", "this frontend can't be used. Choose another one"}
		}
		d.Preset = id
		if k := r.FormValue("art_kind"); slices.Contains(store.ArtKinds, k) {
			d.ArtKind = k
		}
		d.Manuals = r.FormValue("manuals") != ""
		d.Sets = slices.Clone(r.Form["set"])
		return nil
	}
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	d, err := s.St.UpdateDevice("", s.fillDevice(r))
	if err != nil {
		back(w, r, again("/export", r, err, deviceFields...), "", err)
		return
	}
	back(w, r, "/devices/"+d.ID, "Device added", nil)
}

func (s *Server) device(w http.ResponseWriter, r *http.Request) {
	d, ok := s.St.Device(r.PathValue("id"))
	if !ok {
		s.notFound(w, r)
		return
	}
	p, st := s.deviceState(d)
	form := typed(r, d)
	s.render(w, r, "device", d.Name, map[string]any{"D": d, "Form": form, "Wrong": wrong(r), "Preset": p, "State": st, "Presets": s.presets(form.Preset),
		"Sets": s.St.Sets(), "Count": len(s.St.GamesIn(d.Sets)), "ArtKinds": store.ArtKinds, "Drives": export.Drives(s.Cfg)})
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	to := "/devices/" + r.PathValue("id")
	_, err := s.St.UpdateDevice(r.PathValue("id"), s.fillDevice(r))
	if err != nil {
		to = again(to, r, err, deviceFields...)
	}
	back(w, r, to, "Saved", err)
}

func (s *Server) setupDevice(w http.ResponseWriter, r *http.Request) {
	back(w, r, "/devices/"+r.PathValue("id"), "This card is ready", export.Setup(s.Cfg, s.St, r.PathValue("id")))
}

// jobAmount says how far a job is, in its own unit.
func jobAmount(j jobs.Status) string {
	switch {
	case j.Total == 0:
		return ""
	case strings.HasPrefix(j.Key, "export:"): // counted in MB
		return size(int64(j.Done)<<20) + " of " + size(int64(j.Total)<<20)
	}
	return fmt.Sprintf("%d of %s", j.Done, plural(j.Total, "game", "games"))
}

// How sources word a refused login; see the stopf calls in internal/scrape.
var aboutKeys = regexp.MustCompile(`\brejected\b|\bin Settings\b`)

// needsKeys reports whether a job had a problem that Settings can fix.
func needsKeys(j jobs.Status) bool {
	return strings.HasPrefix(j.Key, "batch:") && (aboutKeys.MatchString(j.Message) || slices.ContainsFunc(j.Problems, aboutKeys.MatchString))
}

type exportGame struct {
	Title string // empty for files that belong to the whole system
	Bytes int64
	Ops   []export.Op
}

type exportSystem struct {
	Name  string
	Bytes int64
	Count int
	Games []*exportGame
}

// bySystem groups files by system and game. It keeps the first limit games and
// says how many it left out; counts and sizes include them.
func bySystem(ops []export.Op, limit int) (out []*exportSystem, hidden int) {
	bySys, byGame, shown := map[string]*exportSystem{}, map[string]*exportGame{}, 0
	for _, o := range ops {
		sys := bySys[o.System]
		if sys == nil {
			sys = &exportSystem{Name: systems.Name(o.System)}
			bySys[o.System] = sys
			out = append(out, sys)
		}
		sys.Bytes += o.Size
		k := o.System + "/" + o.GameID
		g := byGame[k]
		if g == nil {
			g = &exportGame{Title: o.Game}
			byGame[k] = g
			if o.GameID != "" {
				sys.Count++
			}
			if shown < limit {
				shown++
				sys.Games = append(sys.Games, g)
			} else {
				hidden++
			}
		}
		g.Bytes += o.Size
		g.Ops = append(g.Ops, o)
	}
	slices.SortFunc(out, func(a, b *exportSystem) int { return strings.Compare(a.Name, b.Name) })
	return
}

const cardBlocks = 48

// blocks draws a card as squares: "used", "new" or "" for free. What doesn't
// fit follows as "over", up to half a card more. It returns nil if the size of
// the card isn't known.
func blocks(total, free, adding, freed int64) []string {
	if total <= 0 || free < 0 {
		return nil
	}
	count := func(n int64) int {
		if n <= 0 {
			return 0
		}
		return max(1, int(float64(n)/float64(total)*cardBlocks+.5)) // show even a small file
	}
	free += freed
	used, added, over := min(count(total-free), cardBlocks), count(adding), 0
	if adding > free {
		added, over = cardBlocks-used, min(count(adding-free), cardBlocks/2)
	} else {
		added = min(added, cardBlocks)
		used = min(used, cardBlocks-added)
	}
	out := slices.Repeat([]string{"used"}, used)
	out = append(out, slices.Repeat([]string{"new"}, added)...)
	out = append(out, make([]string, cardBlocks-used-added)...)
	return append(out, slices.Repeat([]string{"over"}, over)...)
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	d, ok := s.St.Device(r.PathValue("id"))
	if !ok {
		s.notFound(w, r)
		return
	}
	p, err := s.Export.Plan(d)
	if err != nil {
		back(w, r, "/devices/"+d.ID, "", err)
		return
	}
	type section struct {
		Title, Help string
		Action      export.Action
		Ops         []export.Op
		Systems     []*exportSystem // the same files by game; nil lists them plainly
		Hidden      int             // games left out of Systems
	}
	var secs []section
	for _, x := range []section{
		{"Skipped", "romance didn't write these files or can't export them, so it leaves them as they are. To export one, fix what it says beside it.", export.Conflict, nil, nil, 0},
		{"Gone from the card", "romance copied these before, but they have been renamed, moved or deleted on the card. They won't be copied again. You can change that in the frontend's settings.", export.Gone, nil, nil, 0},
		{"Remove", "romance exported these earlier and they are no longer selected.", export.Remove, nil, nil, 0},
		{"Add", "", export.Add, nil, nil, 0}, {"Update", "", export.Update, nil, nil, 0},
		{"Already on the card", "Identical files that romance didn't put there. It will never delete them.", export.Present, nil, nil, 0},
	} {
		if x.Ops = p.Of(x.Action); len(x.Ops) > 0 {
			if d.Zip && x.Action == export.Add {
				x.Title = "In the zip"
			}
			if d.Zip && x.Action == export.Conflict {
				x.Title, x.Help = "Left out", "romance can't put these in the zip. To include one, fix what it says beside it."
			}
			if x.Action != export.Conflict && x.Action != export.Remove {
				x.Systems, x.Hidden = bySystem(x.Ops, 500)
			}
			secs = append(secs, x)
		}
	}
	s.render(w, r, "preview", "Preview: "+d.Name, map[string]any{"D": d, "P": p, "Sections": secs, "Same": len(p.Of(export.Same)), "Issues": s.exportIssues(d)})
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	d, ok := s.St.Device(r.PathValue("id"))
	if !ok {
		s.notFound(w, r)
		return
	}
	token := r.FormValue("token")
	// Keyed by path, so two devices can't write to one card at once.
	_, err := s.Jobs.Start("export:"+d.Path, "Export to "+d.Name, func(ctx context.Context, h jobs.Handle) error {
		return s.Export.Apply(ctx, d, token, h)
	})
	back(w, r, "/activity", "", err)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	ok := "Device removed. Its card is untouched."
	if d, found := s.St.Device(r.PathValue("id")); found && d.Zip {
		ok = "Device removed"
	}
	back(w, r, "/export", ok, s.St.DeleteDevice(r.PathValue("id")))
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "activity", "Activity", s.activityData())
}

func (s *Server) activityData() map[string]any {
	l := s.Jobs.List()
	return map[string]any{"Jobs": l, "Active": slices.ContainsFunc(l, func(j jobs.Status) bool { return j.Active() })}
}

func (s *Server) activityList(w http.ResponseWriter, r *http.Request) {
	s.partial(w, "activity", "jobs", s.activityData())
}

func (s *Server) stopJob(w http.ResponseWriter, r *http.Request) {
	s.Jobs.Cancel(r.PathValue("id"))
	back(w, r, "/activity", "", nil)
}

var themeName = regexp.MustCompile(`^[A-Za-z0-9 _-]+\.css$`)

// themeChoice is one style in the Settings list: File is what is saved.
type themeChoice struct{ File, Label string }

// builtinThemes ship inside the program (themes/ in this package). A file with
// the same name in the data folder's themes folder replaces one of them.
var builtinThemes = []themeChoice{{"ps1.css", "PS1"}, {"ps2.css", "PS2"}, {"xbox.css", "Xbox"}, {"wii.css", "Wii"}}

func (s *Server) themes() []themeChoice {
	var user []themeChoice
	have := map[string]bool{}
	es, _ := os.ReadDir(s.St.ThemesDir())
	for _, e := range es {
		if !e.IsDir() && themeName.MatchString(e.Name()) {
			have[e.Name()] = true
			user = append(user, themeChoice{e.Name(), strings.TrimSuffix(e.Name(), ".css")})
		}
	}
	var out []themeChoice
	for _, b := range builtinThemes {
		if !have[b.File] {
			out = append(out, b)
		}
	}
	return append(out, user...)
}

type keyField struct {
	Name, Label string
	Secret      bool
	Saved       bool // the value itself is never sent to the browser
}

type keyForm struct {
	ID, Name, Help, Link string
	Fields               []keyField
}

func (f keyForm) Any() bool {
	return slices.ContainsFunc(f.Fields, func(k keyField) bool { return k.Saved })
}

func (s *Server) keyForms() ([]keyForm, error) {
	c, err := config.Load(s.Cfg.DataDir, "")
	if err != nil {
		return nil, err
	}
	i, ss, sg := c.IGDB, c.ScreenScraper, c.SteamGridDB
	return []keyForm{
		{"igdb", "IGDB", "Create an application in the Twitch developer console to get these.", "https://dev.twitch.tv/console", []keyField{
			{"client_id", "Client ID", false, i.ClientID != ""}, {"client_secret", "Client secret", true, i.ClientSecret != ""}}},
		{"screenscraper", "ScreenScraper", "The developer pair is required. Your own account is optional and may raise your daily limit.", "https://www.screenscraper.fr", []keyField{
			{"dev_id", "Developer ID", false, ss.DevID != ""}, {"dev_password", "Developer password", true, ss.DevPassword != ""},
			{"user", "Your username", false, ss.User != ""}, {"password", "Your password", true, ss.Password != ""}}},
		{"steamgriddb", "SteamGridDB", "Sign in with Steam, then create an API key in your preferences.", "https://www.steamgriddb.com/profile/preferences/api", []keyField{
			{"api_key", "API key", true, sg.APIKey != ""}}},
	}, nil
}

// source is a row on the settings page. Keys is nil if it takes none.
type source struct {
	scrape.Scraper
	Keys *keyForm
}

func (s *Server) saveKeys(w http.ResponseWriter, r *http.Request) {
	forms, err := s.keyForms()
	if err != nil {
		back(w, r, "/settings", "", err)
		return
	}
	i := slices.IndexFunc(forms, func(f keyForm) bool { return f.ID == r.PathValue("source") })
	if i < 0 {
		s.notFound(w, r)
		return
	}
	retry := "/settings?source=" + forms[i].ID // keeps the form open after an error
	remove := r.PostFormValue("do") == "remove"
	values := map[string]string{}
	for _, f := range forms[i].Fields {
		v := r.PostFormValue(f.Name)
		if f.Name != "password" { // may really start or end with a space
			v = strings.TrimSpace(v)
		}
		if remove {
			values[f.Name] = ""
		} else if v != "" {
			values[f.Name] = v
		}
	}
	if len(values) == 0 {
		back(w, r, retry, "", errors.New("nothing to save: every field was empty"))
		return
	}
	c, err := config.SaveKeys(s.Cfg.File, forms[i].ID, values)
	if err != nil {
		back(w, r, retry, "", err)
		return
	}
	s.Scrape.UseKeys(c)
	msg := forms[i].Name + " keys saved"
	if remove {
		msg = forms[i].Name + " keys removed"
	}
	back(w, r, "/settings", msg, nil)
}

// libraryForm is what the form for the ROM folder shows. back is its page.
func (s *Server) libraryForm(r *http.Request, back string) map[string]any {
	r.ParseForm()
	dir := s.Cfg.LibraryDir()
	form := map[string]any{"Dir": dir, "Typed": dir, "Flag": s.Cfg.LibraryFlag, "Back": back, "Open": r.Form.Has("library"), "Wrong": wrong(r), "Pick": s.canPick(r)}
	if r.Form.Has("library") {
		form["Typed"] = r.FormValue("library")
	}
	return form
}

// saveLibrary changes the ROM folder and scans it. What romance knows about games
// in the old one is kept.
func (s *Server) saveLibrary(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	dir, err := s.Cfg.CheckLibrary(r.PostFormValue("library"))
	if err != nil {
		err = fieldError{"library", err.Error()}
	} else {
		err = s.Jobs.Exclusive(func() error { return s.Cfg.SetLibrary(dir) })
	}
	if err != nil {
		back(w, r, again(libraryPage(r), r, err, "library"), "", err)
		return
	}
	back(w, r, "/activity", "ROM folder saved", s.StartScan())
}

// local reports whether only this computer can connect.
func (s *Server) local() bool {
	h, _, _ := net.SplitHostPort(s.Cfg.Listen)
	ip := net.ParseIP(h)
	return h == "localhost" || ip != nil && ip.IsLoopback()
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	forms, err := s.keyForms()
	problem := ""
	if err != nil {
		problem = err.Error()
	}
	var sources []source
	for _, sc := range s.Scrape.Scrapers() {
		row := source{Scraper: sc}
		if i := slices.IndexFunc(forms, func(f keyForm) bool { return f.ID == sc.ID() }); i >= 0 {
			row.Keys = &forms[i]
		}
		sources = append(sources, row)
	}
	missing := 0
	for _, g := range s.St.Games() {
		if g.Missing {
			missing++
		}
	}
	s.render(w, r, "settings", "Settings", map[string]any{"Missing": missing, "Sources": sources, "Open": r.URL.Query().Get("source"), "KeysProblem": problem, "Local": s.local(), "Library": s.libraryForm(r, "/settings"), "CanOpen": s.canOpen(r), "Cfg": s.Cfg, "Themes": s.themes(),
		"Theme": s.St.Settings().Theme, "ThemesDir": s.St.ThemesDir(), "Report": s.Lib.Report()})
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	t := r.FormValue("theme")
	if t != "" && !slices.ContainsFunc(s.themes(), func(c themeChoice) bool { return c.File == t }) {
		back(w, r, "/settings", "", errors.New("that theme file is gone"))
		return
	}
	v := s.St.Settings()
	v.Theme = t
	back(w, r, "/settings", "Saved", s.St.SaveSettings(v))
}

func (s *Server) theme(w http.ResponseWriter, r *http.Request) {
	t := s.St.Settings().Theme
	if !themeName.MatchString(t) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	own := filepath.Join(s.St.ThemesDir(), t)
	if fi, err := os.Stat(own); err == nil && !fi.IsDir() {
		http.ServeFile(w, r, own)
		return
	}
	if slices.ContainsFunc(builtinThemes, func(c themeChoice) bool { return c.File == t }) {
		http.ServeFileFS(w, r, assets, "themes/"+t)
		return
	}
	http.NotFound(w, r)
}
