package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"romance/internal/jobs"
	"romance/internal/store"
)

// Batch is saved until it finishes, so it can continue after a restart. The
// lookups stored with each game say which ones are already done.
type Batch struct {
	ID       string    `json:"id"`
	Created  time.Time `json:"created"`
	Scrapers []string  `json:"scrapers"`
	Games    []string  `json:"games"`
	Refresh  bool      `json:"refresh"`           // ask again even if asked recently
	Manuals  bool      `json:"manuals,omitempty"` // download manuals too
}

// recent is how long an answer, including "nothing found", is remembered.
const recent = 30 * 24 * time.Hour

func (m *Manager) batchDir() string { return filepath.Join(m.cfg.DataDir, "batches") }

// StartBatch saves and starts a batch.
func (m *Manager) StartBatch(j *jobs.Manager, scrapers, games []string, refresh, manuals bool) error {
	if len(games) == 0 {
		return errors.New("no games selected")
	}
	var ready []string
	for _, id := range scrapers {
		if s, ok := m.Scraper(id); ok && s.Ready() == "" {
			ready = append(ready, id)
		}
	}
	if len(ready) == 0 {
		return errors.New("choose at least one source that is set up")
	}
	if s := m.Manuals(); manuals && (s == nil || !slices.Contains(ready, s.ID())) {
		return errors.New("manuals come from ScreenScraper, so tick it too")
	}
	b := Batch{ID: store.NewID(), Created: time.Now().UTC(), Scrapers: ready, Games: games, Refresh: refresh, Manuals: manuals}
	if err := store.WriteJSON(filepath.Join(m.batchDir(), b.ID+".json"), b); err != nil {
		return err
	}
	return m.start(j, b)
}

// Resume restarts batches interrupted by a shutdown.
func (m *Manager) Resume(j *jobs.Manager) {
	files, _ := filepath.Glob(filepath.Join(m.batchDir(), "*.json"))
	for _, f := range files {
		var b Batch
		raw, err := os.ReadFile(f)
		if err == nil {
			err = json.Unmarshal(raw, &b)
		}
		if err == nil {
			err = m.start(j, b)
		}
		if err != nil {
			log.Printf("can't resume %s: %v", f, err)
		}
	}
}

func (m *Manager) start(j *jobs.Manager, b Batch) error {
	var names []string
	for _, id := range b.Scrapers {
		names = append(names, m.SourceName(id))
	}
	title := fmt.Sprintf("Scrape %d games from %s", len(b.Games), strings.Join(names, ", "))
	if len(b.Games) == 1 {
		if g, ok := m.st.Game(b.Games[0]); ok {
			title = fmt.Sprintf("Scrape %s from %s", g.Title(), strings.Join(names, ", "))
		}
	}
	_, err := j.Start("batch:"+b.ID, title, func(ctx context.Context, h jobs.Handle) error {
		err := m.runBatch(ctx, b, h)
		// Keep the batch only if romance itself is stopping.
		if !j.Stopping() {
			os.Remove(filepath.Join(m.batchDir(), b.ID+".json"))
		}
		return err
	})
	return err
}

func (b Batch) skip(l store.Lookup, asked bool) bool {
	if !asked {
		return false
	}
	return l.At.After(b.Created) || !b.Refresh && time.Since(l.At) < recent
}

// wantsManual reports whether to ask s again only because it may have a manual
// that wasn't wanted the last time.
func (b Batch) wantsManual(s Scraper, g *store.Game, l store.Lookup) bool {
	_, has := s.(manualSource)
	_, chosen := g.Selected[store.Manual]
	return b.Manuals && has && l.Found && !l.Manuals && !chosen
}

func (m *Manager) runBatch(ctx context.Context, b Batch, h jobs.Handle) error {
	stopped := map[string]bool{}
	var found, nothing, skipped, failed, review int
	defer func() {
		h.Message(fmt.Sprintf("%d with new results, %d with none, %d asked recently, %d failed", found, nothing, skipped, failed))
		h.Review(review)
	}()
	for i, id := range b.Games {
		g, ok := m.st.Game(id)
		if !ok || g.Missing {
			continue
		}
		h.Progress(i, len(b.Games), g.Title())
		asked, news, bad := false, 0, false
		for _, sid := range b.Scrapers {
			s, ok := m.Scraper(sid)
			if !ok || stopped[sid] {
				continue
			}
			if now, ok := m.st.Game(id); ok { // the source before may have changed it
				g = now
			}
			l, had := g.Lookups[sid]
			if b.skip(l, had) && !b.wantsManual(s, g, l) {
				continue
			}
			asked = true
			if p, ok := s.(interface{ Preparing() string }); ok {
				if what := p.Preparing(); what != "" {
					h.Progress(i, len(b.Games), what)
				}
			}
			n, err := m.run(ctx, s, id, "", b.Manuals)
			h.Progress(i, len(b.Games), g.Title())
			news += n
			if err == nil {
				continue
			}
			if ctx.Err() != nil {
				return context.Canceled
			}
			bad = true
			h.Problem("%s, %s: %v", s.Name(), g.Title(), err)
			if errors.Is(err, ErrStop) {
				stopped[sid] = true
				h.Problem("%s was skipped for the rest of this batch", s.Name())
			}
		}
		if news > 0 {
			if g, ok := m.st.Game(id); ok && g.Review {
				review++
			}
		}
		switch {
		case !asked:
			skipped++
		case bad:
			failed++
		case news > 0:
			found++
		default:
			nothing++
		}
		if !slices.ContainsFunc(b.Scrapers, func(s string) bool { return !stopped[s] }) {
			return errors.New("every source stopped answering; see the problems below")
		}
	}
	h.Progress(len(b.Games), len(b.Games), "")
	return nil
}
