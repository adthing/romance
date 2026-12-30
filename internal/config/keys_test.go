package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestSaveKeys(t *testing.T) {
	c, err := Load(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(c.File, 0o644)
	secret := `a"b\c<é> # not a comment`
	if _, err := SaveKeys(c.File, "igdb", map[string]string{"client_id": "id", "client_secret": secret}); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveKeys(c.File, "screenscraper", map[string]string{"user": "me"}); err != nil {
		t.Fatal(err)
	}
	n, err := Load(c.DataDir, "")
	if err != nil || n.IGDB.ClientID != "id" || n.IGDB.ClientSecret != secret || n.ScreenScraper.User != "me" || n.Listen != c.Listen {
		t.Fatalf("%+v %v", n, err)
	}
	b, _ := os.ReadFile(c.File)
	if strings.Count(string(b), "#") < strings.Count(template, "#") {
		t.Error("lost comments")
	}
	// Windows has no such permissions: the user's profile folder is private there.
	if fi, _ := os.Stat(c.File); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Error("readable by others:", fi.Mode())
	}
	if _, err := SaveKeys(c.File, "igdb", map[string]string{"client_id": "", "client_secret": ""}); err != nil {
		t.Fatal(err)
	}
	if n, _ = Load(c.DataDir, ""); n.IGDB != (IGDB{}) || n.ScreenScraper.User != "me" {
		t.Errorf("%+v", n)
	}
}

func TestSaveKeysOddFiles(t *testing.T) {
	f := t.TempDir() + "/config.toml"
	for in, ok := range map[string]bool{
		"":                                     true,
		"library = \"/x\"":                     true,
		"[igdb] # mine\n[folders]\na = \"gb\"": true,
		"igdb = { client_id = \"old\" }\n":     false,
		"broken = \n":                          false,
	} {
		os.WriteFile(f, []byte(in), 0o600)
		_, err := SaveKeys(f, "igdb", map[string]string{"client_id": "SECRET"})
		b, _ := os.ReadFile(f)
		if (err == nil) != ok || !ok && string(b) != in {
			t.Errorf("%q: %v, now %q", in, err, b)
		}
		if err != nil && strings.Contains(err.Error(), "SECRET") {
			t.Error("error leaks the key")
		}
	}
	os.WriteFile(f, nil, 0o600)
	if _, err := SaveKeys(f, "igdb", map[string]string{"client_id": "a\nb"}); err == nil {
		t.Error("accepted a line break")
	}
}

func TestSetLibrary(t *testing.T) {
	c, err := Load(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	roms := t.TempDir()
	os.WriteFile(roms+"/file", nil, 0o600)
	for in, want := range map[string]string{
		"":                   "enter the folder",
		"roms":               "full path",
		roms + "/none":       "no folder",
		roms + "/file":       "is a file",
		roms + "/a\nb":       "can't be saved",
		c.DataDir:            "data folder",
		c.DataDir + "/../":   "data folder",
		` "` + roms + `"   `: "",
		roms + "/":           "",
	} {
		got, err := c.CheckLibrary(in)
		if want == "" && (err != nil || got != filepath.Clean(roms)) || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, dir := range []string{`D:\ROMs\new`, `D:\It's "mine"`, "/roms/é <&>"} {
		if err := c.SetLibrary(dir); err != nil || c.LibraryDir() != dir {
			t.Fatal(dir, err)
		}
		n := &Config{}
		if _, err := toml.DecodeFile(c.File, n); err != nil || n.Library != dir || n.Listen != c.Listen {
			t.Errorf("%s: saved %+v, %v", dir, n, err)
		}
	}
	b, _ := os.ReadFile(c.File)
	if strings.Count(string(b), "#") != strings.Count(template, "#") {
		t.Error("lost comments")
	}

	for in, ok := range map[string]bool{
		"":                            true,
		"[folders]\nlibrary = \"gb\"": true, // another setting with this name
		"listen = \"x\"\r\nlibrary = \"/old\"\r\n": true,
		"library = \"\"\"\n/old\"\"\"\n":           false,
		"broken = \n":                              false,
	} {
		os.WriteFile(c.File, []byte(in), 0o600)
		c.Library = "/before"
		err := c.SetLibrary("/new")
		b, _ := os.ReadFile(c.File)
		if (err == nil) != ok || !ok && (string(b) != in || c.Library != "/before") {
			t.Errorf("%q: %v, now %q", in, err, b)
		}
	}
	if c, err = Load(c.DataDir+"/other", roms); err != nil {
		t.Fatal(err)
	}
	if err := c.SetLibrary("/new"); err == nil || c.LibraryDir() == "/new" {
		t.Error("changed a folder that -library sets")
	}
}
