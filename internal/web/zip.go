package web

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	"romance/internal/jobs"
)

// zip sends an export as a download. It runs as a job, so Activity shows its
// progress and can stop it, and nothing else changes the data meanwhile.
func (s *Server) zip(w http.ResponseWriter, r *http.Request) {
	d, ok := s.St.Device(r.PathValue("id"))
	if !ok {
		s.notFound(w, r)
		return
	}
	preview := "/devices/" + d.ID + "/preview"
	p, err := s.Export.PlanZip(d, r.FormValue("token"))
	if err != nil {
		back(w, r, preview, "", err)
		return
	}
	out := &download{w: w, name: strings.NewReplacer("/", "-", `\`, "-").Replace(d.Name) + ".zip"}
	var failed error
	complete := false // stays false if the job crashes
	done := make(chan struct{})
	_, err = s.Jobs.Start("export:zip:"+d.ID, "Zip for "+d.Name, func(ctx context.Context, h jobs.Handle) error {
		defer close(done)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(r.Context(), cancel)()
		// A paused download blocks writing, which only a deadline ends.
		defer context.AfterFunc(ctx, func() { http.NewResponseController(w).SetWriteDeadline(time.Now()) })()
		out.lost = cancel
		err := p.WriteZip(ctx, out, h)
		if ctx.Err() != nil {
			h.Message("The download ended before it was complete.")
			return context.Canceled
		}
		failed, complete = err, err == nil
		return err
	})
	if err != nil {
		back(w, r, preview, "", err)
		return
	}
	<-done
	switch {
	case complete:
	case failed != nil && !out.started:
		back(w, r, preview, "", failed)
	default:
		panic(http.ErrAbortHandler) // so that the browser reports a failed download
	}
}

// download sends its headers with the first data, so that a failure before that
// can still be shown on a page.
type download struct {
	w       http.ResponseWriter
	name    string
	started bool
	lost    func() // called when the browser is gone
}

func (d *download) Write(b []byte) (int, error) {
	if !d.started {
		d.started = true
		h := d.w.Header()
		h.Set("Content-Type", "application/zip")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.name}))
		h.Set("Cache-Control", "no-store")
	}
	n, err := d.w.Write(b)
	if err != nil {
		d.lost()
	}
	return n, err
}
