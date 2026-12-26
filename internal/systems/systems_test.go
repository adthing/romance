package systems

import (
	"strings"
	"testing"
)

func TestIdentify(t *testing.T) {
	for folder, want := range map[string]string{
		"gb": "gb", "Game Boy (GB)": "gb", "megadrive": "genesis", "SNES": "snes", "Sony PlayStation (PS)": "psx", "mame": "arcade",
		"ps2": "ps2", "Sony PlayStation 2 (PS2)": "ps2", "n3ds": "n3ds", "3DS": "n3ds", "gamecube": "gc", "Wii U (WIIU)": "wiiu",
		"Switch (NSW)": "switch", "WonderSwan": "wonderswan", "wonderswancolor": "wonderswancolor", "jaguar": "atarijaguar", "PC": "pc", "dos": "dos",
	} {
		if s, ok := Identify(folder, nil); !ok || s.ID != want {
			t.Errorf("%s: got %q, want %q", folder, s.ID, want)
		}
	}
}

// Two consoles sharing a folder name or tag would hide each other.
func TestNoClashes(t *testing.T) {
	seen := map[string]string{}
	claim := func(kind, v, id string) {
		k := kind + strings.ToLower(v)
		if o := seen[k]; o != "" {
			t.Errorf("%s and %s share the %s %q", o, id, kind, v)
		}
		seen[k] = id
	}
	for _, s := range all {
		claim("ID", s.ID, s.ID)
		claim("name", s.Name, s.ID)
		if len(s.Tags) == 0 {
			t.Errorf("%s has no tag, so NextUI would get no folder for it", s.ID)
		}
		for _, g := range s.Tags {
			claim("tag", g, s.ID)
		}
		for _, f := range []string{s.ID, s.Name, s.Folder()} {
			if got, _ := Identify(f, nil); got.ID != s.ID {
				t.Errorf("%q is recognised as %q, want %q", f, got.ID, s.ID)
			}
		}
	}
	for a, id := range aliases {
		if _, ok := Get(id); !ok {
			t.Errorf("alias %s points to unknown %s", a, id)
		}
		if _, ok := Get(a); ok {
			t.Errorf("alias %s hides a console", a)
		}
	}
}
