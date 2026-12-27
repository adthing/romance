package web

import (
	"errors"
	"net/http"
	"net/url"
	"slices"

	"romance/internal/library"
	"romance/internal/store"
)

// issues finds what is wrong with the library's games. Folder names only
// matter to some frontends, so they are left out if no device uses one.
func (s *Server) issues() map[string][]library.Issue {
	ds := s.St.Devices()
	folders := len(ds) == 0 || slices.ContainsFunc(ds, func(d *store.Device) bool { return opensFolders(d.Preset) })
	return library.Issues(s.St.Games(), folders)
}

// opensFolders reports whether a frontend starts a disc game from its folder
// only if both have the same name. ES-DE does too, but its exports rename the
// folder.
func opensFolders(preset string) bool { return preset == "nextui" || preset == "minui" }

// worst is a game's most serious issue that is worth a tag in a list, or nil.
func worst(l []library.Issue) *library.Issue {
	for _, i := range l { // worst first
		if !i.Ignored && i.Kind.Level < library.Look {
			return &i
		}
	}
	return nil
}

type issueGroup struct {
	library.IssueKind
	Issues []library.Issue
	Total  int
}

// note is a file or folder the last scan couldn't use.
type note struct {
	Text    string
	Ignored bool
}

type issueList struct {
	Groups  []issueGroup
	Notes   []note
	Count   int // not ignored
	Ignored int
}

// issueList sorts issues into types. It holds the ignored ones or the others,
// and counts both.
func (s *Server) issueList(found map[string][]library.Issue, ignored bool) issueList {
	var out issueList
	add := func(ig bool) bool {
		if ig {
			out.Ignored++
		} else {
			out.Count++
		}
		return ig == ignored
	}
	by := map[string][]library.Issue{}
	for _, g := range s.St.Games() {
		for _, i := range found[g.ID] {
			if i.Other != "" && i.Other < g.ID {
				continue // the other game lists it
			}
			if add(i.Ignored) {
				by[i.Kind.ID] = append(by[i.Kind.ID], i)
			}
		}
	}
	for _, k := range library.IssueKinds {
		if l := by[k.ID]; l != nil {
			out.Groups = append(out.Groups, issueGroup{k, l, len(l)})
		}
	}
	rep, skip := s.Lib.Report(), s.St.Settings().Ignored
	texts := make([]string, 0, len(rep.Unknown)+len(rep.Problems))
	for _, u := range rep.Unknown {
		texts = append(texts, unknownFolder(u))
	}
	for _, t := range append(texts, rep.Problems...) {
		if n := (note{t, slices.Contains(skip, t)}); add(n.Ignored) {
			out.Notes = append(out.Notes, n)
		}
	}
	return out
}

func unknownFolder(name string) string {
	return "Folder not recognised: " + name + ". Add it under [folders] in config.toml."
}

// issuesShown is how many issues of one type are listed at first.
const issuesShown = 50

func (s *Server) issuesPage(w http.ResponseWriter, r *http.Request) {
	ignored, kind := r.FormValue("ignored") != "", r.FormValue("kind")
	l := s.issueList(s.issues(), ignored)
	if kind != "" {
		l.Groups = slices.DeleteFunc(l.Groups, func(g issueGroup) bool { return g.ID != kind })
		l.Notes = nil
	} else {
		for i, g := range l.Groups {
			l.Groups[i].Issues = g.Issues[:min(len(g.Issues), issuesShown)]
		}
	}
	s.render(w, r, "issues", "Issues", map[string]any{"L": l, "Ignored": ignored, "Kind": kind, "Here": r.URL.RequestURI(), "Scanned": !s.Lib.Report().At.IsZero()})
}

// ignoreIssue hides an issue of a game, or shows it again.
func (s *Server) ignoreIssue(w http.ResponseWriter, r *http.Request) {
	id, key := r.PathValue("id"), r.FormValue("key")
	l := s.issues()[id]
	i := slices.IndexFunc(l, func(i library.Issue) bool { return i.Key() == key })
	if i < 0 {
		back(w, r, r.FormValue("back"), "", errors.New("that issue is gone"))
		return
	}
	set := func(id, key string) error {
		_, err := s.St.UpdateGame(id, func(g *store.Game) error {
			g.Ignored = toggle(g.Ignored, key, r.FormValue("ignore") != "")
			return nil
		})
		return err
	}
	err := set(id, key)
	if o := l[i].Other; err == nil && o != "" { // it is about both games
		err = set(o, store.Issue{Kind: "same", Other: id}.Key())
	}
	back(w, r, r.FormValue("back"), ignoredText(r), err)
}

// ignoreNote does the same for something the scan couldn't use.
func (s *Server) ignoreNote(w http.ResponseWriter, r *http.Request) {
	v := s.St.Settings()
	v.Ignored = toggle(v.Ignored, r.FormValue("key"), r.FormValue("ignore") != "")
	back(w, r, r.FormValue("back"), ignoredText(r), s.St.SaveSettings(v))
}

func ignoredText(r *http.Request) string {
	if r.FormValue("ignore") != "" {
		return "Ignored"
	}
	return "Shown again"
}

// toggle returns a copy of l with x in it or not.
func toggle(l []string, x string, in bool) []string {
	l = slices.DeleteFunc(slices.Clone(l), func(y string) bool { return x == y })
	if in {
		l = append(l, x)
	}
	return l
}

// exportIssues lists the selected games that may not work on a device.
func (s *Server) exportIssues(d *store.Device) (out []library.Issue) {
	found := library.Issues(s.St.Games(), opensFolders(d.Preset))
	for _, g := range s.St.GamesIn(d.Sets) {
		if i := worst(found[g.ID]); i != nil {
			out = append(out, *i)
		}
	}
	return out
}

// issuesURL is the address of the Issues page showing one type.
func issuesURL(kind string, ignored bool) string {
	v := url.Values{"kind": {kind}}
	if ignored {
		v.Set("ignored", "1")
	}
	return "/issues?" + v.Encode()
}
