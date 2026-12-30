// Command romance manages a folder of retro game ROMs and exports them to
// handhelds.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"romance/internal/cleanup"
	"romance/internal/config"
	"romance/internal/export"
	"romance/internal/jobs"
	"romance/internal/library"
	"romance/internal/scrape"
	"romance/internal/store"
	"romance/internal/version"
	"romance/internal/web"
)

func main() {
	data := flag.String("data", config.DefaultDataDir(), "folder for romance's own files")
	lib := flag.String("library", "", "ROM folder (overrides config.toml)")
	addr := flag.String("listen", "", "address to listen on (overrides config.toml)")
	socket := flag.String("socket", "", "Unix socket that accepts reload requests (for development)")
	reload := flag.Bool("reload", false, "restart the romance listening on -socket, then exit")
	server := flag.Bool("server", false, "only run the server: no window, tray icon, Quit button or log file")
	showVersion := flag.Bool("version", false, "print the version, then exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("romance", version.Version)
		return
	}
	log.SetFlags(log.Ltime)
	exe, err := os.Executable() // before a rebuild replaces the file
	if *reload {
		err = requestReload(*socket, 30*time.Second)
		if err == nil {
			fmt.Println("romance reloaded")
		}
	} else if err == nil {
		err = run(*data, *lib, *addr, *socket, !*server, false)
		for errors.Is(err, errReset) {
			os.Setenv(reloadedEnv, "1") // the window is still there
			err = run(*data, *lib, *addr, *socket, !*server, true)
		}
		if errors.Is(err, errReload) {
			os.Setenv(reloadedEnv, "1")
			err = syscall.Exec(exe, os.Args, os.Environ()) // returns only on failure
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "romance:", err)
		if !*server && !*reload {
			showError("romance can't start", err.Error())
		}
		os.Exit(1)
	}
}

// errReset asks main to run again with an empty data folder.
var errReset = errors.New("reset")

// run is romance from start to stop. With reset, it first deletes everything
// in the data folder: nothing else is using the folder at that point.
func run(data, lib, addr, socket string, app, reset bool) error {
	var problems []string
	if reset {
		problems = cleanup.DeleteEverything(data)
	}
	cfg, err := config.Load(data, lib)
	if err != nil {
		return err
	}
	cfg.Warnings = append(cfg.Warnings, problems...)
	if addr != "" {
		cfg.Listen = addr
	}
	ln, err := listen(cfg, app)
	if err == errOpened {
		return nil
	} else if err != nil {
		return err
	}
	defer ln.Close()
	if app {
		defer logToFile(cfg.DataDir)()
	}
	for _, w := range cfg.Warnings {
		log.Print("warning: ", w)
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	l := library.New(cfg, st)
	j := jobs.New()
	s := &web.Server{Cfg: cfg, St: st, Lib: l, Jobs: j, Scrape: scrape.New(cfg, st, l.Abs), Export: &export.Exporter{Cfg: cfg, St: st, Abs: l.Abs}}
	again := make(chan struct{}, 1)
	s.Reset = func() {
		select {
		case again <- struct{}{}:
		default: // already asked
		}
	}
	quit := make(chan struct{}, 1)
	if app {
		s.PickFolder = pickFolder
		s.OpenFolder = openFolder
		s.Quit = func() {
			select {
			case quit <- struct{}{}:
			default: // already asked
			}
		}
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	var reload <-chan struct{} // never ready without -socket
	if socket != "" {
		l, c, err := listenReload(socket)
		if err != nil {
			return err
		}
		defer l.Close()
		reload = c
	}
	log.Printf("romance is at http://%s (settings: %s)", cfg.Listen, cfg.File)
	if cfg.LibraryDir() != "" {
		if err := s.StartScan(); err != nil {
			log.Print(err)
		}
	}
	s.Scrape.Resume(j)
	var icon *tray
	if app {
		show := func() {
			if err := openWindow(appURL(ln.Addr().String())); err != nil {
				log.Print(err)
				showError("romance can't open its window", err.Error())
			}
		}
		if icon, err = startTray(show, s.Quit, j.ActiveTitles); err != nil {
			log.Print("can't show the tray icon: ", err)
		}
		defer icon.remove()
		if os.Getenv(reloadedEnv) == "" { // after a reload the window is still there
			go show()
		}
	}

	var result error
	select {
	case err := <-failed:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	case <-quit:
	case <-reload:
		result = errReload
	case <-again:
		result = errReset
	}
	stop() // a second Ctrl-C quits at once
	log.Print("stopping")
	icon.showStopping()
	shutdown(srv, j)
	return result
}

// shutdown stops the jobs, then the server. The server goes last because its
// address is what keeps a second romance from using the same data folder.
func shutdown(srv *http.Server, j *jobs.Manager) {
	j.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if srv.Shutdown(ctx) != nil {
		srv.Close() // ends searches that are still going
	}
}
