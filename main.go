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

	"romance/internal/config"
	"romance/internal/export"
	"romance/internal/jobs"
	"romance/internal/library"
	"romance/internal/scrape"
	"romance/internal/store"
	"romance/internal/web"
)

func main() {
	data := flag.String("data", config.DefaultDataDir(), "folder for romance's own files")
	lib := flag.String("library", "", "ROM folder (overrides config.toml)")
	listen := flag.String("listen", "", "address to listen on (overrides config.toml)")
	flag.Parse()
	log.SetFlags(log.Ltime)
	if err := run(*data, *lib, *listen); err != nil {
		fmt.Fprintln(os.Stderr, "romance:", err)
		os.Exit(1)
	}
}

func run(data, lib, listen string) error {
	cfg, err := config.Load(data, lib)
	if err != nil {
		return err
	}
	if listen != "" {
		cfg.Listen = listen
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
	srv := &http.Server{Addr: cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	select {
	case err := <-failed: // e.g. the port is taken; don't touch anything else
		return err
	case <-time.After(100 * time.Millisecond):
	}
	log.Printf("romance is at http://%s (settings: %s)", cfg.Listen, cfg.File)
	if cfg.Library != "" {
		if err := s.StartScan(); err != nil {
			log.Print(err)
		}
	}
	s.Scrape.Resume(j)

	select {
	case err := <-failed:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	stop() // a second Ctrl-C quits at once
	log.Print("stopping")
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(sctx)
	j.Shutdown()
	return nil
}
