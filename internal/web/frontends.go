package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"romance/internal/export"
	"romance/internal/store"
	"romance/internal/systems"
)

var frontendFields = []string{"name", "roms", "art", "art_format", "art_width", "gone", "sum"}

// asField turns a problem with one setting into one shown at its field.
func asField(err error) error {
	if e := (*export.LayoutError)(nil); errors.As(err, &e) {
		return fieldError{e.Field, e.Msg}
	}
	return err
}

// usedBy lists the devices that use a frontend.
func (s *Server) usedBy(file string) (out []*store.Device) {
	for _, d := range s.St.Devices() {
		if d.Preset == "custom:"+file {
			out = append(out, d)
		}
	}
	return
}

func (s *Server) frontends(w http.ResponseWriter, r *http.Request) {
	type row struct {
		export.Preset
		Devices int
	}
	var rows []row
	for _, p := range export.Presets(s.St.FrontendsDir()) {
		if p.File() != "" {
			rows = append(rows, row{p, len(s.usedBy(p.File()))})
		}
	}
	s.render(w, r, "frontends", "Frontends", map[string]any{"Rows": rows, "Failed": failed(r), "Wrong": wrong(r),
		"Name": r.FormValue("name"), "Start": r.FormValue("start"), "Dir": s.St.FrontendsDir()})
}

func (s *Server) createFrontend(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	f, err := export.SaveLayout(s.St.FrontendsDir(), "", "", export.StartLayout(r.FormValue("name"), r.FormValue("start") == "esde"))
	if err != nil {
		err = asField(err)
		back(w, r, again("/frontends", r, err, "name", "start"), "", err)
		return
	}
	back(w, r, "/frontends/"+f, "Frontend created. Now set its folders", nil)
}

type folderField struct {
	ID, Name, Folder string
}

type example struct{ Title, ROM, Art string }

// examples shows where some games would go, preferring ones that differ: in a
// subfolder, with several files, or for another console.
func examples(p export.Preset, games []*store.Game) (out []example) {
	seen := map[string]bool{}
	for _, g := range games {
		kind := g.System
		switch {
		case g.IsDir:
			kind = "folder"
		case strings.Count(g.Path, "/") > 1:
			kind = "subfolder"
		}
		if g.Missing || seen[kind] {
			continue
		}
		if rom, art := p.Example(g); rom != "" {
			seen[kind] = true
			out = append(out, example{g.Title(), rom, art})
		}
		if len(out) == 4 {
			break
		}
	}
	return out
}

func (s *Server) frontend(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	l, sum, err := export.ReadLayout(s.St.FrontendsDir(), file)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	p := export.GetPreset(s.St.FrontendsDir(), "custom:"+file)
	width := ""
	if l.ArtWidth != 0 {
		width = strconv.Itoa(l.ArtWidth)
	}
	bad := wrong(r)
	var le *export.LayoutError
	if errors.As(err, &le) && bad == nil {
		bad = map[string]string{le.Field: sentence(le.Msg)}
	}
	if failed(r) {
		l = export.Layout{Name: r.FormValue("name"), ROMs: r.FormValue("roms"), Art: r.FormValue("art"), ArtFormat: r.FormValue("art_format"),
			Gone: r.FormValue("gone"), Systems: map[string]string{}}
		for _, sys := range systems.All() {
			l.Systems[sys.ID] = r.FormValue("systems." + sys.ID)
		}
		width, sum = r.FormValue("art_width"), r.FormValue("sum")
	}
	counts, _ := s.systemCounts()
	var here, others []folderField
	open := false // whether the folded consoles hold a problem
	for _, sys := range systems.All() {
		f := folderField{sys.ID, sys.Name, l.Systems[sys.ID]}
		if slices.ContainsFunc(counts, func(c systemCount) bool { return c.ID == sys.ID }) {
			here = append(here, f)
		} else {
			others = append(others, f)
			open = open || bad["systems."+sys.ID] != ""
		}
	}
	data := map[string]any{"P": p, "File": file, "L": l, "Width": width, "Sum": sum, "Wrong": bad, "Here": here, "Others": others, "OpenOthers": open || len(here) == 0,
		"UsedBy": s.usedBy(file), "Dir": s.St.FrontendsDir(), "Unreadable": err != nil && le == nil}
	if err == nil {
		data["Examples"] = examples(p, s.St.Games())
	}
	s.render(w, r, "frontend", p.Name, data)
}

func (s *Server) updateFrontend(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	file := r.PathValue("file")
	l := export.Layout{Name: r.FormValue("name"), ROMs: r.FormValue("roms"), Art: r.FormValue("art"), ArtFormat: r.FormValue("art_format"),
		Gone: r.FormValue("gone"), Systems: map[string]string{}}
	fields := slices.Clone(frontendFields)
	for _, sys := range systems.All() {
		l.Systems[sys.ID] = r.FormValue("systems." + sys.ID)
		fields = append(fields, "systems."+sys.ID)
	}
	var err error
	if v := strings.TrimSpace(r.FormValue("art_width")); v != "" {
		if l.ArtWidth, err = strconv.Atoi(v); err != nil {
			err = fieldError{"art_width", "enter a whole number of pixels, or leave it empty"}
		}
	}
	if err == nil {
		_, err = export.SaveLayout(s.St.FrontendsDir(), file, r.FormValue("sum"), l)
	}
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	to := "/frontends/" + file
	if err != nil {
		err = asField(err)
		to = again(to, r, err, fields...)
	}
	back(w, r, to, "Saved. The next export uses these settings", err)
}

func (s *Server) deleteFrontend(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if ds := s.usedBy(file); len(ds) > 0 {
		back(w, r, "/frontends/"+file, "", errors.New("“"+ds[0].Name+"” uses this frontend. Choose another one for it first"))
		return
	}
	err := export.DeleteLayout(s.St.FrontendsDir(), file)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	back(w, r, "/frontends", "Frontend deleted", err)
}
