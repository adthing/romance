package web

import (
	"errors"
	"net/http"
	"time"

	"romance/internal/cleanup"
	"romance/internal/config"
)

// deletePlan works out what one of the actions under Delete data would delete.
func (s *Server) deletePlan(what string) (*cleanup.Plan, error) {
	switch what {
	case "missing":
		return cleanup.Missing(s.Cfg.DataDir, s.Lib.Root(), s.St)
	case "cache":
		return cleanup.Cache(s.Cfg.DataDir)
	case "everything":
		return cleanup.Everything(s.Cfg.DataDir)
	}
	return nil, errUnknownDelete
}

var errUnknownDelete = errors.New("that page doesn't exist")

func (s *Server) previewDelete(w http.ResponseWriter, r *http.Request) {
	what := r.PathValue("what")
	p, err := s.deletePlan(what)
	if err != nil {
		back(w, r, "/settings", "", err)
		return
	}
	d := map[string]any{"What": what, "P": p, "File": "file", "FilesWord": "files", "ShowFiles": true, "Counted": "In", "Count": s.Cfg.DataDir}
	title := ""
	switch what {
	case "missing":
		title = "Delete missing game data"
		n := plural(len(p.Items), "game", "games")
		d["Counted"], d["Count"], d["File"], d["FilesWord"], d["ShowFiles"] = "Missing", n, "image", "images", false
		d["Help"] = "No game files are deleted: these are already gone from your ROM folder. This deletes only what romance still has about them: artwork, choices, history and their places in your sets. If a file comes back later, it starts as a new game."
		d["Confirm"], d["Button"] = "Delete this data for good. This can't be undone.", "Delete data for "+n
	case "cache":
		title = "Delete cached files"
		d["Help"] = "Your artwork and choices stay. romance downloads these lists again the next time you find artwork; LaunchBox's is about 110 MB."
		d["Confirm"], d["Button"] = "Delete these files.", "Delete cached files"
	case "everything":
		title = "Delete all romance data"
		d["Help"] = "romance starts again as if it was just installed, and you need to set your library folder in config.toml again. Your ROMs aren't touched, and neither is anything on your cards."
		d["Confirm"], d["Button"] = "Delete all of this for good. This can't be undone.", "Delete all romance data"
		if s.Cfg.Listen != config.DefaultListen {
			p.Warnings = append(p.Warnings, "romance is at "+s.Cfg.Listen+" now. Unless you set that with -listen, it will be at http://"+config.DefaultListen+" afterwards, and only on the computer it runs on.")
		}
	}
	d["Heading"] = title
	s.render(w, r, "delete", title, d)
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request) {
	what := r.PathValue("what")
	here := "/settings/delete/" + what
	if r.PostFormValue("confirm") == "" {
		if _, err := s.deletePlan(what); err != nil {
			here = "/settings"
		}
		back(w, r, here, "", errors.New("nothing was deleted. Tick the box to confirm"))
		return
	}
	msg := ""
	err := s.Jobs.Exclusive(func() error {
		p, err := s.deletePlan(what)
		if err != nil {
			return err
		}
		if p.Token() != r.PostFormValue("token") {
			return errors.New("nothing was deleted, because the list has changed. Look at it again, then confirm")
		}
		switch what {
		case "missing":
			n, err := s.St.DeleteMissing(p.Games)
			msg = "Deleted romance's data for " + plural(n, "missing game", "missing games")
			return err
		case "cache":
			msg = "Cached files deleted"
			return s.Scrape.ClearCache()
		}
		return nil
	})
	switch {
	case errors.Is(err, errUnknownDelete):
		back(w, r, "/settings", "", err)
	case err != nil:
		back(w, r, here, "", err)
	case what == "everything":
		// The files go once romance has stopped using them: see main.
		s.render(w, r, "restarting", "Starting again", nil)
		time.AfterFunc(time.Second, s.Reset) // time for this page to load its styles
	default:
		back(w, r, "/settings", msg, nil)
	}
}
