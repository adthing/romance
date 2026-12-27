package web

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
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

	to := where(url.Values{"name": {"My <b>Pad"}, "start": {"esde"}, "form": {"frontend"}}, "/frontends")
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
	if to := where(url.Values{"name": {"my <B>pad"}, "form": {"frontend"}}, "/frontends"); !strings.Contains(page(to), "already a frontend called") {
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
		if b := page("/export"); !strings.Contains(b, ">E<") {
			t.Errorf("%s: %s", what, b)
		}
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
	if to := where(nil, at+"/delete"); !strings.HasPrefix(to, "/export?ok=") {
		t.Error(to)
	}
	if to := where(nil, at+"/delete"); !strings.Contains(to, "error=") {
		t.Error(to)
	}
}

func TestImportFrontend(t *testing.T) {
	s, h := newServer(t)
	send := func(name, content string) string {
		t.Helper()
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		if name != "" {
			f, _ := m.CreateFormFile("file", name)
			f.Write([]byte(content))
		}
		m.Close()
		r := httptest.NewRequest("POST", "/export/import", &b)
		r.Host = "localhost:8080"
		r.Header.Set("Content-Type", m.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 303 {
			t.Fatal(name, w.Code)
		}
		return w.Header().Get("Location")
	}
	page := func(p string) string { return do(h, "GET", p, nil).Body.String() }

	const shared = "# from a friend\nname = 'Import'\nroms = 'Games'\n[systems]\ngb = 'GB'\n"
	if to := send("x.toml", shared); !strings.HasPrefix(to, "/frontends/import?ok=") {
		t.Fatal(to)
	}
	w := do(h, "GET", "/frontends/import.toml", nil)
	if w.Body.String() != shared || !strings.Contains(w.Header().Get("Content-Disposition"), `"import.toml"`) {
		t.Error("the file changed:", w.Header(), w.Body)
	}
	if b := page("/export"); !strings.Contains(b, "Console folders in Games, no artwork") || !strings.Contains(b, `href="/frontends/built-in/nextui"`) {
		t.Error(b)
	}
	for _, x := range [][3]string{
		{"x.toml", shared, "already a frontend called"},
		{"x.toml", "name = 'nextui'\n[systems]\ngb = 'GB'\n", "already a frontend called"},
		{"<b>.toml", "name = [", "&lt;b&gt;.toml has a mistake on line 1"},
		{"x.toml", "name = 'Y'\n[systems]\ngb = '../x'\n", "“systems.gb”"},
		{"x.toml", "name = 'Y'\n#" + strings.Repeat("x", 1<<20), "up to 1 MB"},
		{"x.txt", shared, "choose a .toml file"},
		{"", "", "choose a .toml file"},
	} {
		b := page(send(x[0], x[1]))
		if !strings.Contains(strings.ToLower(b), strings.ToLower(x[2])) || strings.Count(b, `role="alert"`) != 1 || !strings.Contains(b, `id="file-error"`) {
			t.Errorf("%s: %s", x[2], b)
		}
	}
	if fs, _ := os.ReadDir(s.St.FrontendsDir()); len(fs) != 1 {
		t.Error("a refused file was saved:", fs)
	}
	for _, p := range []string{"/frontends/none.toml", "/frontends/..%2Fconfig.toml", "/frontends/built-in/none", "/frontends/built-in/custom:import"} {
		if w := do(h, "GET", p, nil); w.Code != 303 {
			t.Error(p, w.Code)
		}
	}
	for _, p := range []string{"/devices", "/frontends"} {
		if to := do(h, "GET", p, nil).Header().Get("Location"); to != "/export" {
			t.Error(p, to)
		}
	}
}

func TestBuiltInFrontends(t *testing.T) {
	_, h := newServer(t)
	for id, want := range map[string][]string{
		"nextui": {"Roms/Game Boy (GB)/&lt;script&gt;x.gb", "Roms/Game Boy (GB)/.media/&lt;script&gt;x.png"},
		"minui":  {"Roms/Game Boy (GB)/.res/&lt;script&gt;x.gb.png", "300 pixels wide"},
		"esde":   {"ROMs/gb/&lt;script&gt;x.gb", "ES-DE/downloaded_media/gb/covers/&lt;script&gt;x.jpg", "gamelist.xml"},
		"cocoon": {"tried on a real device", "Link the ES-DE folder"},
	} {
		b := do(h, "GET", "/frontends/built-in/"+id, nil).Body.String()
		for _, x := range want {
			if !strings.Contains(b, x) {
				t.Errorf("%s lacks %q: %s", id, x, b)
			}
		}
	}
}
