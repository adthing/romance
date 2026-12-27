package web

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"time"

	"romance/internal/jobs"
)

// AppID identifies the romance using a data folder, without naming the folder.
func AppID(dataDir string) string {
	return fmt.Sprintf("romance %x", sha256.Sum256([]byte(dataDir)))
}

// appID lets a second romance recognise that this one is already running.
func (s *Server) appID(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, AppID(s.Cfg.DataDir))
}

// quit stops romance, but asks first if that would interrupt something.
func (s *Server) quit(w http.ResponseWriter, r *http.Request) {
	var active []jobs.Status
	for _, j := range s.Jobs.List() {
		if j.Active() {
			active = append(active, j)
		}
	}
	if len(active) > 0 && r.FormValue("anyway") == "" {
		s.render(w, r, "quit", "Quit", active)
		return
	}
	s.render(w, r, "stopped", "Stopped", nil)
	// Leave time for this last page to load its styles.
	time.AfterFunc(time.Second, s.Quit)
}
