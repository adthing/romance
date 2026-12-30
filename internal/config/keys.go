package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/BurntSushi/toml"

	"romance/internal/store"
)

var saving sync.Mutex

// SaveKeys changes values in one section of config.toml, keeping the user's
// comments and everything else. An empty value removes a key. It returns the
// file's new contents. Errors never include a value.
func SaveKeys(file, section string, values map[string]string) (*Config, error) {
	for _, v := range values {
		if strings.ContainsFunc(v, unicode.IsControl) {
			return nil, errors.New("a key contains a character that can't be saved; try pasting it again")
		}
	}
	return save(file, section, values)
}

// save changes values in one section of config.toml. The section "" is the top
// of the file, before any other.
func save(file, section string, values map[string]string) (*Config, error) {
	saving.Lock()
	defer saving.Unlock()
	// Keep a symlinked config file a symlink.
	if p, err := filepath.EvalSymlinks(file); err == nil {
		file = p
	}
	old, err := os.ReadFile(file)
	if err != nil {
		return nil, errors.New("can't read config.toml")
	}
	var before Config
	if _, err := toml.Decode(string(old), &before); err != nil {
		return nil, errors.New("config.toml has a mistake in it; fix that by hand first")
	}
	text := string(old)
	for k, v := range values {
		text = setValue(text, section, k, v)
	}
	// Make sure the edit did exactly what was intended, whatever the file
	// looked like.
	want := before
	if err := apply(&want, section, values); err != nil {
		return nil, err
	}
	var after Config
	if _, err := toml.Decode(text, &after); err != nil || !reflect.DeepEqual(after, want) {
		what := "[" + section + "]"
		if section == "" {
			what = "library"
		}
		return nil, fmt.Errorf("config.toml is laid out in a way romance can't edit; change %s by hand", what)
	}
	if err := store.WriteFile(file, []byte(text)); err != nil {
		return nil, errors.New("can't write config.toml")
	}
	return &after, nil
}

func apply(c *Config, section string, values map[string]string) error {
	fields := map[string]*string{}
	switch section {
	case "":
		fields["library"] = &c.Library
	case "igdb":
		fields["client_id"], fields["client_secret"] = &c.IGDB.ClientID, &c.IGDB.ClientSecret
	case "steamgriddb":
		fields["api_key"] = &c.SteamGridDB.APIKey
	case "screenscraper":
		s := &c.ScreenScraper
		fields["dev_id"], fields["dev_password"], fields["user"], fields["password"] = &s.DevID, &s.DevPassword, &s.User, &s.Password
	}
	for k, v := range values {
		f := fields[k]
		if f == nil {
			return errors.New("unknown key")
		}
		*f = v
	}
	return nil
}

func setValue(text, section, key, value string) string {
	q, _ := json.Marshal(value) // also a valid TOML string without control characters
	if strings.Contains(value, `\`) && !strings.Contains(value, "'") {
		q = []byte("'" + value + "'") // easier to read for Windows paths
	}
	line := key + " = " + string(q)
	header := regexp.MustCompile(`^\s*\[\s*` + section + `\s*\]\s*(#.*)?$`)
	entry := regexp.MustCompile(`^\s*` + key + `\s*=`)
	lines := strings.Split(text, "\n")
	at := -1
	for i, l := range lines {
		if at < 0 && section != "" {
			if header.MatchString(l) {
				at = i
			}
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			break
		}
		if entry.MatchString(l) {
			lines[i] = line
			return strings.Join(lines, "\n")
		}
	}
	if section == "" {
		return line + "\n" + text
	}
	if at < 0 {
		return strings.TrimRight(text, "\n") + "\n\n[" + section + "]\n" + line + "\n"
	}
	lines[at] += "\n" + line
	return strings.Join(lines, "\n")
}
