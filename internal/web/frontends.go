package web

import (
	"errors"
	"io"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"romance/internal/export"
	"romance/internal/store"
	"romance/internal/systems"
)

var frontendFields = []string{"name", "roms", "art", "art_format", "art_width", "manual", "gone", "sum"}

// asField turns a problem with one setting into one shown at its field.
func asField(err error) error {
	if e := (*export.LayoutError)(nil); errors.As(err, &e) {
		return fieldError{e.Field, e.Msg}
	}
	return err
}

// frontendURL is the page about a frontend, or "" if there is none.
func frontendURL(p export.Preset) string {
	switch {
	case p.File() != "":
		return "/frontends/" + p.File()
	case p.Problem == "":
		return "/frontends/built-in/" + p.ID
	}
	return ""
}

// usedBy lists the devices that use a frontend.
func (s *Server) usedBy(preset string) (out []*store.Device) {
	for _, d := range s.St.Devices() {
		if d.Preset == preset {
			out = append(out, d)
		}
	}
	return
}

type frontendRow struct {
	export.Preset
	Devices []*store.Device
}

func (s *Server) frontendRows() (out []frontendRow) {
	for _, p := range export.Presets(s.St.FrontendsDir()) {
		out = append(out, frontendRow{p, s.usedBy(p.ID)})
	}
	return
}

func (s *Server) createFrontend(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	f, err := export.SaveLayout(s.St.FrontendsDir(), "", "", export.StartLayout(r.FormValue("name"), r.FormValue("start") == "esde"))
	if err != nil {
		err = asField(err)
		back(w, r, again("/export", r, err, "form", "name", "start"), "", err)
		return
	}
	back(w, r, "/frontends/"+f, "Frontend created. Now set its folders", nil)
}

// importFrontend adds a frontend from a file someone shared.
func (s *Server) importFrontend(w http.ResponseWriter, r *http.Request) {
	file, err := "", error(fieldError{"file", "choose a .toml file of up to 1 MB"})
	if f, h, ferr := r.FormFile("file"); ferr == nil {
		defer f.Close()
		const most = 1 << 20
		if b, rerr := io.ReadAll(io.LimitReader(f, most+1)); rerr == nil && len(b) <= most && strings.EqualFold(path.Ext(h.Filename), ".toml") {
			if file, err = export.ImportLayout(s.St.FrontendsDir(), h.Filename, b); err != nil {
				err = fieldError{"file", err.Error()}
			}
		}
	}
	if err != nil {
		// A browser doesn't keep a chosen file, so there is nothing typed to restore.
		back(w, r, "/export?form=frontend&field=file&name=", "", err)
		return
	}
	back(w, r, "/frontends/"+file, "Frontend imported. To use it, choose it for a device", nil)
}

// shareFrontend downloads a frontend's file.
func (s *Server) shareFrontend(w http.ResponseWriter, r *http.Request, file string) {
	b, err := export.LayoutFile(s.St.FrontendsDir(), file)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		back(w, r, "/frontends/"+file, "", err)
		return
	}
	w.Header().Set("Content-Type", "application/toml")
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`.toml"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// builtIn explains how a built-in frontend works.
func (s *Server) builtIn(w http.ResponseWriter, r *http.Request) {
	p := export.GetPreset("", r.PathValue("id"))
	if p.File() != "" || p.Problem != "" {
		s.notFound(w, r)
		return
	}
	// The library's own folder names can change where a console goes.
	folders := map[string][]string{}
	for _, g := range s.St.Games() {
		if f := p.Folder(g); !g.Missing && !slices.Contains(folders[g.System], f) {
			folders[g.System] = append(folders[g.System], f)
		}
	}
	var here, others []folderField
	for _, sys := range systems.All() {
		if fs := folders[sys.ID]; fs != nil {
			slices.Sort(fs)
			here = append(here, folderField{sys.ID, sys.Name, strings.Join(fs, ", ")})
		} else {
			others = append(others, folderField{sys.ID, sys.Name, p.Folder(&store.Game{System: sys.ID})})
		}
	}
	s.render(w, r, "builtin", p.Name, map[string]any{"P": p, "UsedBy": s.usedBy(p.ID), "Examples": examples(p, s.St.Games()), "Here": here, "Others": others})
}

type folderField struct {
	ID, Name, Folder string
}

type example struct{ Title, ROM, Art, Manual string }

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
			out = append(out, example{g.Title(), rom, art, p.ManualExample(g)})
		}
		if len(out) == 4 {
			break
		}
	}
	if out == nil { // no games yet, so make one up
		const f = "gba/My Game.gba"
		g := &store.Game{System: "gba", Folder: "gba", Path: f, Launch: f}
		if rom, art := p.Example(g); rom != "" {
			out = append(out, example{"My Game", rom, art, p.ManualExample(g)})
		}
	}
	return out
}

func (s *Server) frontend(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if f, ok := strings.CutSuffix(file, ".toml"); ok { // frontend names have no dots
		s.shareFrontend(w, r, f)
		return
	}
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
			Manual: r.FormValue("manual"), Gone: r.FormValue("gone"), Systems: map[string]string{}}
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
		"UsedBy": s.usedBy(p.ID), "SavedAs": filepath.Join(s.St.FrontendsDir(), file+".toml"), "Unreadable": err != nil && le == nil}
	if err == nil {
		data["Examples"] = examples(p, s.St.Games())
	}
	s.render(w, r, "frontend", p.Name, data)
}

func (s *Server) updateFrontend(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	file := r.PathValue("file")
	l := export.Layout{Name: r.FormValue("name"), ROMs: r.FormValue("roms"), Art: r.FormValue("art"), ArtFormat: r.FormValue("art_format"),
		Manual: r.FormValue("manual"), Gone: r.FormValue("gone"), Systems: map[string]string{}}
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
	if ds := s.usedBy("custom:" + file); len(ds) > 0 {
		back(w, r, "/frontends/"+file, "", errors.New("“"+ds[0].Name+"” uses this frontend. Choose another one for it first"))
		return
	}
	err := export.DeleteLayout(s.St.FrontendsDir(), file)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	back(w, r, "/export", "Frontend deleted", err)
}
