package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"
)

var libraryMu sync.RWMutex // guards Config.Library once romance is running

// LibraryDir is the user's ROM folder, or "" if none is set.
func (c *Config) LibraryDir() string {
	libraryMu.RLock()
	defer libraryMu.RUnlock()
	return c.Library
}

// SetLibrary saves dir, which must come from CheckLibrary, in config.toml and
// uses it from now on. No job may be running.
func (c *Config) SetLibrary(dir string) error {
	if c.LibraryFlag {
		return errors.New("the ROM folder was set with -library when romance started. Start it without -library to choose one here")
	}
	if _, err := save(c.File, "", map[string]string{"library": dir}); err != nil {
		return err
	}
	libraryMu.Lock()
	defer libraryMu.Unlock()
	c.Library = dir
	return nil
}

// ExampleLibrary is what a ROM folder's path looks like on this system.
func ExampleLibrary() string {
	switch runtime.GOOS {
	case "windows":
		return `D:\ROMs`
	case "darwin":
		return "/Users/you/ROMs"
	}
	return "/home/you/ROMs"
}

// OpenFolder turns what the user typed into a full path, and lists what is in it.
func OpenFolder(typed string) (string, []os.DirEntry, error) {
	p := strings.TrimSpace(typed)
	// "Copy as path" on Windows adds quotes.
	if len(p) > 1 && p[0] == '"' && p[len(p)-1] == '"' {
		p = p[1 : len(p)-1]
	}
	if p == "" {
		return "", nil, errors.New("enter the folder that holds your ROMs")
	}
	if strings.ContainsFunc(p, unicode.IsControl) {
		return "", nil, errors.New("this path contains a character that can't be saved. Try pasting it again")
	}
	p = expand(p)
	if !filepath.IsAbs(p) {
		return "", nil, errors.New("enter a full path, such as " + ExampleLibrary())
	}
	p = filepath.Clean(p)
	fi, err := os.Stat(p)
	var des []os.DirEntry
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", nil, errors.New("there is no folder here. Check the path, and that the drive is connected")
	case err == nil && !fi.IsDir():
		return "", nil, errors.New("this is a file. Enter the folder that holds your ROMs")
	case err == nil:
		des, err = os.ReadDir(p)
	}
	if err != nil {
		return "", nil, errors.New("romance can't read this folder. Check that you are allowed to open it")
	}
	return p, des, nil
}

// CheckLibrary turns what the user typed into the full path of a ROM folder that
// can be read.
func (c *Config) CheckLibrary(typed string) (string, error) {
	p, _, err := OpenFolder(typed)
	if err != nil {
		return "", err
	}
	if Overlaps(p, c.DataDir) {
		return "", errors.New("the ROM folder can't contain romance's own data folder, or be inside it: " + c.DataDir)
	}
	return p, nil
}
