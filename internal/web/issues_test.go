package web

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"romance/internal/store"
)

func TestIssuesPages(t *testing.T) {
	s, h := newServer(t)
	lib := s.Cfg.Library
	for p, b := range map[string]string{
		"gb/Copy 1.gb": "same", "gb/Copy 2.gb": "same", "gb/Zero.gb": "", "Mystery/x.rom": "x",
		"psx/Gmae/Game.cue": `FILE "Game.bin" BINARY`, "psx/Gmae/Game.bin": "disc", "psx/<b>Bad/<b>Bad.cue": `FILE "<i>.bin" BINARY`,
	} {
		os.MkdirAll(lib+"/"+p[:strings.LastIndex(p, "/")], 0o755)
		if err := os.WriteFile(lib+"/"+p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Lib.Scan(context.Background(), func(int, int, string) {}); err != nil {
		t.Fatal(err)
	}
	get := func(p string) string {
		w := do(h, "GET", p, nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "</html>") {
			t.Fatalf("%s: %d\n%s", p, w.Code, w.Body)
		}
		return w.Body.String()
	}
	find := func(path string) *store.Game {
		for _, g := range s.St.Games() {
			if g.Path == path {
				return g
			}
		}
		t.Fatal("no game", path)
		return nil
	}
	b := get("/issues")
	for _, want := range []string{"Rename the folder to “Game”", "Zero.gb” is empty", "Looks identical to", "Folder not recognised: Mystery", "&lt;i&gt;.bin"} {
		if !strings.Contains(b, want) {
			t.Error("missing:", want)
		}
	}
	if strings.Contains(b, "<i>.bin") {
		t.Error("not escaped")
	}
	if strings.Count(b, "Looks identical to") != 1 {
		t.Error("a pair is listed twice")
	}
	if b := get("/?show=warnings"); !strings.Contains(b, "Missing file") || !strings.Contains(b, `href="/issues"`) {
		t.Error("list doesn't show issues")
	}
	if b := get("/issues?kind=folder"); strings.Contains(b, "is empty") || !strings.Contains(b, "Rename the folder") {
		t.Error("one type")
	}

	// Ignoring one of a pair ignores both, and can be undone.
	one, two := find("gb/Copy 1.gb"), find("gb/Copy 2.gb")
	key := store.Issue{Kind: "same", Other: two.ID}.Key()
	do(h, "POST", "/games/"+one.ID+"/ignore", url.Values{"key": {key}, "ignore": {"1"}, "back": {"/issues"}})
	do(h, "POST", "/issues/ignore", url.Values{"key": {unknownFolder("Mystery")}, "ignore": {"1"}, "back": {"/issues"}})
	b = get("/issues")
	if strings.Contains(b, "Looks identical") || strings.Contains(b, "Mystery") || !strings.Contains(b, "2 ignored") {
		t.Error("not ignored")
	}
	if b := get("/games/" + two.ID); !strings.Contains(b, "Show again") {
		t.Error("the other game isn't ignored")
	}
	do(h, "POST", "/settings", url.Values{"theme": {""}})
	if b := get("/issues?ignored=1"); !strings.Contains(b, "Looks identical") || !strings.Contains(b, "Mystery") {
		t.Error("ignored issues are lost")
	}
	do(h, "POST", "/games/"+one.ID+"/ignore", url.Values{"key": {key}, "back": {"/issues"}})
	if !strings.Contains(get("/issues"), "Looks identical") {
		t.Error("not shown again")
	}
	if l := do(h, "POST", "/games/"+one.ID+"/ignore", url.Values{"key": {"nope"}, "back": {"/issues"}}).Header().Get("Location"); !strings.Contains(l, "error=") {
		t.Error("unknown issue:", l)
	}

	// Folder names don't matter once every device uses ES-DE.
	set, _ := s.St.UpdateSet("", func(c *store.Set) error { c.Name, c.Systems = "All", []string{"psx", "gb"}; return nil })
	d, _ := s.St.UpdateDevice("", func(d *store.Device) error {
		d.Name, d.Path, d.Preset, d.Sets = "D", t.TempDir(), "esde", []string{set.ID}
		return nil
	})
	if strings.Contains(get("/issues"), "Rename the folder") {
		t.Error("folder names matter to ES-DE")
	}
	if n := len(s.exportIssues(d)); n != 7 { // every .gb here is too small to be a game, and one .cue is wrong
		t.Error("issues in the export:", n)
	}
	do(h, "POST", "/devices/"+d.ID+"/setup", nil)
	if b := get("/devices/" + d.ID + "/preview"); !strings.Contains(b, "of these games have issues") {
		t.Error("preview doesn't show issues")
	}
}
