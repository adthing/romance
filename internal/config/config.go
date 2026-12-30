// Package config reads config.toml, which holds paths and optional API keys.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

type ScreenScraper struct {
	DevID       string `toml:"dev_id"`
	DevPassword string `toml:"dev_password"`
	User        string `toml:"user"`
	Password    string `toml:"password"`
}

type IGDB struct {
	ClientID     string `toml:"client_id"`
	ClientSecret string `toml:"client_secret"`
}

type SteamGridDB struct {
	APIKey string `toml:"api_key"`
}

type Config struct {
	Library       string            `toml:"library"` // may change while running: use LibraryDir
	Listen        string            `toml:"listen"`
	AllowedHosts  []string          `toml:"allowed_hosts"`
	ESDEMedia     string            `toml:"esde_media"`
	Folders       map[string]string `toml:"folders"`
	ScreenScraper ScreenScraper     `toml:"screenscraper"`
	IGDB          IGDB              `toml:"igdb"`
	SteamGridDB   SteamGridDB       `toml:"steamgriddb"`

	DataDir  string   `toml:"-"`
	File     string   `toml:"-"`
	Warnings []string `toml:"-"`

	LibraryFlag bool `toml:"-"` // Library comes from -library, which wins over config.toml
}

// DefaultListen is the address used unless config.toml or -listen has another.
const DefaultListen = "127.0.0.1:8080"

const template = `# romance configuration. Restart romance after editing this file by hand.
# Keys can also be set on the Settings page.

# Folder holding your ROMs. romance only ever reads it. You can also choose it in romance.
# On Windows, use single quotes: 'D:\ROMs'
library = ""

# Address to listen on. There is no login, so anyone who can reach this address
# can use romance. Use "0.0.0.0:8080" to open it to your network.
listen = "127.0.0.1:8080"

# Extra host names you use to reach romance, e.g. ["nas.local"].
allowed_hosts = []

# Only for ES-DE libraries whose downloaded_media folder is somewhere else.
esde_media = ""

# Folder names romance doesn't recognise, mapped to an ES-DE system name.
[folders]
# "My Game Boy games" = "gb"

# Optional: https://www.screenscraper.fr
[screenscraper]
dev_id = ""
dev_password = ""
user = ""
password = ""

# Optional: create an application at https://dev.twitch.tv/console
[igdb]
client_id = ""
client_secret = ""

# Optional: https://www.steamgriddb.com/profile/preferences/api
[steamgriddb]
api_key = ""
`

// ExampleCard is what a card's path looks like on this system.
func ExampleCard() string {
	switch runtime.GOOS {
	case "windows":
		return `E:\`
	case "darwin":
		return "/Volumes/SDCARD"
	}
	return "/media/you/SDCARD"
}

// DefaultDataDir follows the XDG convention, or uses AppData on Windows.
func DefaultDataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "romance")
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".local", "share", "romance")
	if local := os.Getenv("LocalAppData"); runtime.GOOS == "windows" && local != "" {
		// Earlier versions used the first folder: keep using it if it's there.
		if _, err := os.Stat(dir); err != nil {
			return filepath.Join(local, "romance")
		}
	}
	return dir
}

// Load reads config.toml from dataDir, creating it on first run. A non-empty
// library overrides the configured one.
func Load(dataDir, library string) (*Config, error) {
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	c := &Config{DataDir: dataDir, File: filepath.Join(dataDir, "config.toml")}
	if _, err := os.Stat(c.File); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(c.File, []byte(template), 0o600); err != nil {
			return nil, err
		}
	}
	md, err := toml.DecodeFile(c.File, c)
	if err != nil {
		// Parse errors can quote the offending line, which may hold a key.
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return nil, fmt.Errorf("%s: syntax error on line %d", c.File, pe.Position.Line)
		}
		return nil, fmt.Errorf("%s: could not be read; check that every value has the right type", c.File)
	}
	for _, k := range md.Undecoded() {
		c.Warnings = append(c.Warnings, "Unknown setting in config.toml: "+k.String())
	}
	// Windows has no such permissions, and Go reports every file as readable.
	if fi, err := os.Stat(c.File); runtime.GOOS != "windows" && err == nil && fi.Mode().Perm()&0o077 != 0 {
		c.Warnings = append(c.Warnings, "Other users can read config.toml. Run: chmod 600 "+c.File)
	}
	if library != "" {
		c.Library, c.LibraryFlag = library, true
	}
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if c.Library != "" {
		c.Library = expand(c.Library)
		if c.Library, err = filepath.Abs(c.Library); err != nil {
			return nil, err
		}
		if Overlaps(c.Library, dataDir) {
			return nil, fmt.Errorf("the data folder %s and the library %s must not contain each other", dataDir, c.Library)
		}
	}
	c.ESDEMedia = expand(c.ESDEMedia)
	return c, nil
}

func expand(p string) string {
	if p == "~" || len(p) > 1 && p[0] == '~' && os.IsPathSeparator(p[1]) {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

// Overlaps reports whether one path equals or contains the other, following
// symlinks where they exist.
func Overlaps(a, b string) bool {
	a, b = resolve(a), resolve(b)
	return within(a, b) || within(b, a)
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
