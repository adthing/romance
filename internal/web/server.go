// Package web serves the user interface.
package web

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"romance/internal/artwork"
	"romance/internal/config"
	"romance/internal/export"
	"romance/internal/jobs"
	"romance/internal/library"
	"romance/internal/scrape"
	"romance/internal/store"
	"romance/internal/systems"
)

//go:embed templates static themes
var assets embed.FS

type Server struct {
	Cfg    *config.Config
	St     *store.Store
	Lib    *library.Library
	Scrape *scrape.Manager
	Export *export.Exporter
	Jobs   *jobs.Manager
	Quit   func() // stops romance; nil unless it runs as a desktop app
	// PickFolder shows the system's window for choosing a folder. It returns "" if
	// the user cancels. nil unless romance runs as a desktop app that has one.
	PickFolder func(start string) (string, error)
	// OpenFolder shows a folder in the system's file manager. nil unless romance
	// runs as a desktop app.
	OpenFolder func(dir string) error
	Reset      func() // deletes everything in the data folder and starts again

	picking sync.Mutex // held while that window is open
	pages   map[string]*template.Template
}

func size(n int64) string {
	switch {
	case n < 0:
		return "unknown"
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", n>>10)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// imageInfo describes a downloaded image, or returns "" if there is no file yet.
func (s *Server) imageInfo(c store.Candidate) string {
	if c.File == "" {
		return ""
	}
	w, h, n, err := artwork.Measure(s.Scrape.ArtPath(c))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d × %d, %s", w, h, size(n))
}

// fileSize is the size of a downloaded file, or "" if there is none yet.
func (s *Server) fileSize(c store.Candidate) string {
	if c.File == "" {
		return ""
	}
	fi, err := os.Stat(s.Scrape.ArtPath(c))
	if err != nil {
		return ""
	}
	return size(fi.Size())
}

// sentence starts an error with a capital, unless it begins with our own name.
func sentence(s string) string {
	if s == "" || strings.HasPrefix(s, "romance") {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

var titleTags = regexp.MustCompile(`(?:\s*(?:\([^()]*\)|\[[^\[\]]*\]))+$`)

// gameName is a title without the tags at its end, such as "(USA) (Rev 1)".
func gameName(title string) string {
	if n := titleTags.ReplaceAllString(title, ""); n != "" {
		return n
	}
	return title
}

// gameTags is what gameName leaves out.
func gameTags(title string) string {
	return strings.TrimSpace(strings.TrimPrefix(title, gameName(title)))
}

func (s *Server) load() {
	funcs := template.FuncMap{
		"size": size, "plural": plural, "system": systems.Name, "short": systems.Short, "name": gameName, "tags": gameTags, "kind": store.KindName, "source": s.Scrape.SourceName, "imageInfo": s.imageInfo, "fileSize": s.fileSize, "manualSource": s.Scrape.Manuals, "setSummary": setSummary, "playersText": playersText, "ratingText": ratingText,
		"has":    func(l []string, v string) bool { return slices.Contains(l, v) },
		"date":   func(t time.Time) string { return t.Local().Format("2 Jan 2006 15:04") },
		"dict":   dict,
		"blocks": blocks, "amount": jobAmount, "needsKeys": needsKeys, "sentence": sentence, "worst": worst, "issuesURL": issuesURL, "exampleCard": config.ExampleCard, "exampleLibrary": config.ExampleLibrary, "frontendURL": frontendURL,
		"first": func(n int, ops []export.Op) []export.Op { return ops[:min(n, len(ops))] },
	}
	s.pages = map[string]*template.Template{}
	files, _ := fs.Glob(assets, "templates/*.html")
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".html")
		if name == "layout" {
			continue
		}
		s.pages[name] = template.Must(template.New(name).Funcs(funcs).ParseFS(assets, "templates/layout.html", f))
	}
}

func dict(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

type page struct {
	Title  string
	Nav    string
	Theme  string
	Notice string
	Error  string
	Active int
	App    bool // show the Quit button
	Data   any
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name, title string, data any) {
	p := page{Title: title, Nav: name, Theme: s.St.Settings().Theme, Notice: r.URL.Query().Get("ok"), Error: sentence(r.URL.Query().Get("error")), App: s.Quit != nil, Data: data}
	if wrong(r) != nil {
		p.Error = "" // the form shows it
	}
	for _, j := range s.Jobs.List() {
		if j.Active() {
			p.Active++
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.pages[name].ExecuteTemplate(w, "layout", p); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}

func (s *Server) partial(w http.ResponseWriter, page, block string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.pages[page].ExecuteTemplate(w, block, data); err != nil {
		log.Printf("template %s/%s: %v", page, block, err)
	}
}

// back redirects after a form, showing the outcome on the next page.
func back(w http.ResponseWriter, r *http.Request, to, ok string, err error) {
	u, perr := url.Parse(to)
	if perr != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		u = &url.URL{Path: "/"}
	}
	q := u.Query()
	q.Del("ok")
	q.Del("error")
	if err != nil {
		q.Set("error", err.Error())
	} else if ok != "" {
		q.Set("ok", ok)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (s *Server) Handler() http.Handler {
	s.load()
	m := http.NewServeMux()
	static, _ := fs.Sub(assets, "static")
	m.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	m.HandleFunc("GET /{$}", s.games)
	m.HandleFunc("GET /covers", s.covers)
	m.HandleFunc("POST /scan", s.scan)
	m.HandleFunc("POST /bulk", s.bulk)
	m.HandleFunc("GET /games/{id}", s.game)
	m.HandleFunc("GET /games/{id}/image/{cand}", s.image)
	m.HandleFunc("GET /games/{id}/manual/{cand}", s.manual)
	m.HandleFunc("GET /games/{id}/art/{kind}", s.selectedArt)
	m.HandleFunc("POST /games/{id}/select", s.selectCandidate)
	m.HandleFunc("POST /games/{id}/search", s.search)
	m.HandleFunc("POST /games/{id}/upload", s.upload)
	m.HandleFunc("POST /games/{id}/details", s.saveDetails)
	m.HandleFunc("POST /games/{id}/reviewed", s.reviewed)
	m.HandleFunc("POST /games/{id}/ignore", s.ignoreIssue)
	m.HandleFunc("GET /issues", s.issuesPage)
	m.HandleFunc("POST /issues/ignore", s.ignoreNote)
	m.HandleFunc("GET /sets", s.sets)
	m.HandleFunc("POST /sets", s.createSet)
	m.HandleFunc("GET /sets/{id}", s.set)
	m.HandleFunc("POST /sets/{id}", s.updateSet)
	m.HandleFunc("POST /sets/{id}/game", s.changeSetGame)
	m.HandleFunc("POST /sets/{id}/delete", s.deleteSet)
	m.HandleFunc("GET /export", s.exportPage)
	m.HandleFunc("GET /devices", toExport)
	m.HandleFunc("GET /frontends", toExport)
	m.HandleFunc("POST /devices", s.createDevice)
	m.HandleFunc("GET /devices/{id}", s.device)
	m.HandleFunc("POST /devices/{id}", s.updateDevice)
	m.HandleFunc("POST /devices/{id}/setup", s.setupDevice)
	m.HandleFunc("GET /devices/{id}/preview", s.preview)
	m.HandleFunc("POST /devices/{id}/export", s.export)
	m.HandleFunc("POST /devices/{id}/zip", s.zip)
	m.HandleFunc("POST /devices/{id}/delete", s.deleteDevice)
	m.HandleFunc("GET /frontends/built-in/{id}", s.builtIn)
	m.HandleFunc("POST /export/import", s.importFrontend) // not under /frontends, where a file could have this name
	m.HandleFunc("POST /frontends", s.createFrontend)
	m.HandleFunc("GET /frontends/{file}", s.frontend)
	m.HandleFunc("POST /frontends/{file}", s.updateFrontend)
	m.HandleFunc("POST /frontends/{file}/delete", s.deleteFrontend)
	m.HandleFunc("GET /activity", s.activity)
	m.HandleFunc("GET /activity/list", s.activityList)
	m.HandleFunc("POST /activity/{id}/stop", s.stopJob)
	m.HandleFunc("GET /settings", s.settings)
	m.HandleFunc("POST /settings", s.saveSettings)
	m.HandleFunc("GET /settings/library/browse", s.browse)
	m.HandleFunc("POST /settings/library/pick", s.pickFolder)
	m.HandleFunc("POST /settings/folder", s.openDataFolder)
	m.HandleFunc("POST /settings/library", s.saveLibrary)
	m.HandleFunc("POST /settings/keys/{source}", s.saveKeys)
	m.HandleFunc("GET /settings/delete/{what}", s.previewDelete)
	m.HandleFunc("POST /settings/delete/{what}", s.delete)
	m.HandleFunc("GET /theme.css", s.theme)
	m.HandleFunc("GET /app/id", s.appID)
	if s.Quit != nil {
		m.HandleFunc("POST /quit", s.quit)
	}

	// There is no login, so stop other websites from using romance through the
	// user's browser: cross-site posts, and names that resolve to this machine.
	return s.checkHost(headers(http.NewCrossOriginProtection().Handler(limit(m))))
}

func limit(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		most := int64(40 << 20)
		if strings.HasSuffix(r.URL.Path, "/upload") {
			most = artwork.MaxManual + 1<<20 // and the rest of the form
		}
		r.Body = http.MaxBytesReader(w, r.Body, most)
		h.ServeHTTP(w, r)
	})
}

func headers(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) checkHost(h http.Handler) http.Handler {
	host, _ := os.Hostname()
	allowed := []string{"localhost", strings.ToLower(host)}
	for _, a := range s.Cfg.AllowedHosts {
		allowed = append(allowed, strings.ToLower(a))
	}
	if l, _, err := net.SplitHostPort(s.Cfg.Listen); err == nil && l != "" {
		allowed = append(allowed, strings.ToLower(l))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.Host
		if n, _, err := net.SplitHostPort(name); err == nil {
			name = n
		}
		name = strings.ToLower(strings.Trim(name, "[]"))
		if net.ParseIP(name) == nil && !slices.Contains(allowed, name) {
			http.Error(w, "This address isn't allowed. Add it to allowed_hosts in config.toml.", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	back(w, r, "/", "", errors.New("that no longer exists"))
}
