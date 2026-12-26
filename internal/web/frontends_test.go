package web

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"romance/internal/store"
)

func TestFrontends(t *testing.T) {
	s, h := newServer(t)
	where := func(form url.Values, p string) string {
		t.Helper()
		w := do(h, "POST", p, form)
		if w.Code != 303 {
			t.Fatal(p, w.Code)
		}
		return w.Header().Get("Location")
	}
	page := func(p string) string { return do(h, "GET", p, nil).Body.String() }

	to := where(url.Values{"name": {"My <b>Pad"}, "start": {"esde"}}, "/frontends")
	if !strings.HasPrefix(to, "/frontends/my-b-pad?ok=") {
		t.Fatal(to)
	}
	const at = "/frontends/my-b-pad"
	b := page(at)
	for _, want := range []string{"My &lt;b&gt;Pad", "Roms/gb/&lt;script&gt;x.gb", "Art/gb/&lt;script&gt;x.png", `name="systems.gb" value="gb"`} {
		if !strings.Contains(b, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if to := where(url.Values{"name": {"my <B>pad"}}, "/frontends"); !strings.Contains(page(to), "already a frontend called") {
		t.Error(to)
	}

	sum := func() string {
		_, x, _ := strings.Cut(page(at), `name="sum" value="`)
		x, _, _ = strings.Cut(x, `"`)
		return x
	}
	form := func(kv ...string) url.Values {
		v := url.Values{"name": {"Pad"}, "roms": {"Games"}, "art": {"Pics/{system}/{name}"}, "art_format": {"png"}, "gone": {"leave"}, "systems.gb": {"GB"}, "sum": {sum()}}
		for i := 0; i < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	// Errors keep what was typed and sit at their field.
	for _, x := range [][3]string{{"art", "Pics/{nope}", "isn&#39;t known"}, {"art_width", "wide", "whole number"}, {"systems.gb", "../x", "without . or .."}, {"systems.nes", "a:b", "can&#39;t store"}} {
		b := page(where(form(x[0], x[1]), at))
		if !strings.Contains(b, x[2]) || !strings.Contains(b, `value="`+x[1]+`"`) || !strings.Contains(b, `value="Games"`) || strings.Count(b, `role="alert"`) != 1 {
			t.Errorf("%s: %s", x[0], b)
		}
	}
	old := form()
	if to := where(old, at); !strings.Contains(to, "ok=") || !strings.Contains(page(at), "Games/GB/") {
		t.Fatal(to)
	}
	if b := page(where(old, at)); !strings.Contains(b, "changed since you opened") || !strings.Contains(b, old.Get("sum")) {
		t.Error("saved over a newer file")
	}

	// A device keeps its choice when the file breaks or goes missing.
	card := t.TempDir()
	dev, _, _ := strings.Cut(where(url.Values{"name": {"D"}, "path": {card}, "preset": {"custom:my-b-pad"}}, "/devices"), "?")
	where(nil, dev+"/setup")
	if b := page(dev); !strings.Contains(b, "Preview export") {
		t.Error("not ready:", b)
	}
	if to := where(nil, at+"/delete"); !strings.Contains(to, "error=") {
		t.Error("deleted a frontend in use")
	}
	file := filepath.Join(s.St.FrontendsDir(), "my-b-pad.toml")
	check := func(what string) {
		t.Helper()
		b := page(dev)
		if strings.Contains(b, "Preview export") || !strings.Contains(b, "Can't export") || !strings.Contains(b, `value="custom:my-b-pad" selected`) {
			t.Errorf("%s: %s", what, b)
		}
		where(url.Values{"name": {"E"}, "path": {card}, "preset": {"custom:my-b-pad"}}, dev)
		if d, _ := s.St.Device(strings.TrimPrefix(dev, "/devices/")); d.Name != "E" || d.Preset != "custom:my-b-pad" {
			t.Errorf("%s: %+v", what, d)
		}
		if to := where(url.Values{"name": {"F"}, "path": {card}, "preset": {"custom:my-b-pad"}}, "/devices"); !strings.Contains(to, "field=preset") {
			t.Error("a new device can use it:", to)
		}
		page("/devices")
		page("/frontends")
	}
	os.WriteFile(file, []byte("name = ["), 0o600)
	check("broken")
	if b := page(at); !strings.Contains(b, "mistake on line 1") || strings.Contains(b, `name="roms"`) {
		t.Error(b)
	}
	os.Remove(file)
	check("missing")

	s.St.UpdateDevice(strings.TrimPrefix(dev, "/devices/"), func(d *store.Device) error { d.Preset = "nextui"; return nil })
	os.WriteFile(file, []byte("name = 'Pad'\n[systems]\ngb = 'GB'\n"), 0o600)
	if to := where(nil, at+"/delete"); !strings.HasPrefix(to, "/frontends?ok=") {
		t.Error(to)
	}
	if to := where(nil, at+"/delete"); !strings.Contains(to, "error=") {
		t.Error(to)
	}
}
