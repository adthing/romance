package web

import (
	"errors"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"romance/internal/config"
	"romance/internal/library"
	"romance/internal/systems"
)

// folder is a row on the page for choosing the ROM folder.
type folder struct{ Name, Path, System string }

// libraryPage is the page whose form for the ROM folder was used.
func libraryPage(r *http.Request) string {
	if r.FormValue("back") == "/" {
		return "/"
	}
	return "/settings"
}

// sameComputer reports whether a window that romance opens would appear in front
// of the user, rather than on another computer.
func sameComputer(r *http.Request) bool {
	a, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && a.Addr().Unmap().IsLoopback()
}

// canPick reports whether the user can use the system's window for choosing a folder.
func (s *Server) canPick(r *http.Request) bool { return s.PickFolder != nil && sameComputer(r) }

// canOpen reports whether the user can open folders in the system's file manager.
func (s *Server) canOpen(r *http.Request) bool { return s.OpenFolder != nil && sameComputer(r) }

// openDataFolder shows the data folder in the system's file manager. The page
// stays as it is unless that fails.
func (s *Server) openDataFolder(w http.ResponseWriter, r *http.Request) {
	dir := s.Cfg.DataDir
	if !s.canOpen(r) {
		back(w, r, "/settings", "", errors.New("romance can only open its folder in the desktop app, on the computer running it. The folder is "+dir))
		return
	}
	if err := s.OpenFolder(dir); err != nil {
		log.Print("can't open the data folder: ", err)
		back(w, r, "/settings", "", errors.New("the folder couldn't be opened. Open it yourself: "+dir))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pickFolder shows the system's window for choosing a folder, waits for it, then
// shows the folder on the browse page to confirm. That page is also what to use
// if the window can't be shown.
func (s *Server) pickFolder(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	from, typed := libraryPage(r), r.PostFormValue("library")
	show := func(page, dir string) {
		http.Redirect(w, r, page+"?"+url.Values{"back": {from}, "library": {dir}}.Encode(), http.StatusSeeOther)
	}
	const browse = "/settings/library/browse"
	if !s.canPick(r) || s.Cfg.LibraryFlag {
		show(browse, typed)
		return
	}
	if !s.picking.TryLock() {
		err := errors.New("the window for choosing a folder is already open. Use or close that one first")
		back(w, r, again(from, r, err, "library"), "", err)
		return
	}
	defer s.picking.Unlock()
	start, _, err := config.OpenFolder(typed)
	if err != nil {
		start = s.Cfg.LibraryDir()
	}
	dir, err := s.PickFolder(start)
	switch {
	case err != nil:
		log.Print("can't show the window for choosing a folder: ", err)
		show(browse, typed)
	case dir == "": // cancelled: keep what was typed
		show(from, typed)
	default:
		show(browse, dir)
	}
}

// browse lets the user find the ROM folder by opening folders. It shows only
// their names, on the computer running romance.
func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.LibraryFlag {
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
		return
	}
	d := map[string]any{"Back": libraryPage(r)}
	typed := strings.TrimSpace(r.FormValue("library"))
	dir, des, err := config.OpenFolder(typed)
	if err != nil {
		if typed != "" {
			d["Problem"], d["Typed"] = err.Error(), typed
		}
		var rows []folder
		for _, p := range config.Places() {
			rows = append(rows, folder{Name: p, Path: p})
		}
		d["Folders"] = rows
		s.render(w, r, "browse", "Choose your ROM folder", d)
		return
	}
	d["Dir"], d["Folders"] = dir, s.folders(dir, des)
	if up := filepath.Dir(dir); up != dir {
		d["Up"] = up
	}
	consoles := 0
	root := library.ROMRoot(dir)
	if root != dir {
		des, _ = os.ReadDir(root)
	}
	for _, f := range s.folders(root, des) {
		if f.System != "" {
			consoles++
		}
	}
	d["Consoles"] = consoles
	if sys, ok := systems.Identify(filepath.Base(dir), s.Cfg.Folders); ok && consoles == 0 {
		d["Inside"] = sys.Name
	}
	s.render(w, r, "browse", "Choose your ROM folder", d)
}

// folders lists the folders in dir that a user would recognise.
func (s *Server) folders(dir string, des []os.DirEntry) (out []folder) {
	for _, de := range des {
		n := de.Name()
		if n[0] == '.' || n[0] == '$' || n == "System Volume Information" {
			continue
		}
		p := filepath.Join(dir, n)
		if !de.IsDir() {
			if de.Type()&(os.ModeSymlink|os.ModeIrregular) == 0 {
				continue
			}
			if fi, err := os.Stat(p); err != nil || !fi.IsDir() { // a link, perhaps to a folder
				continue
			}
		}
		f := folder{Name: n, Path: p}
		if sys, ok := systems.Identify(n, s.Cfg.Folders); ok {
			f.System = sys.Name
		}
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b folder) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}
