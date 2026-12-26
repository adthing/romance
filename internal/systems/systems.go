// Package systems maps the folder names used by different frontends, and the
// identifiers used by scrapers, onto one list of consoles.
package systems

import (
	"regexp"
	"sort"
	"strings"
)

// System describes one console. ID is the ES-DE folder name.
type System struct {
	ID            string
	Name          string
	Tags          []string // NextUI/MinUI tags; the first is used when creating a folder
	Libretro      string   // libretro-thumbnails playlist name
	IGDB          int      // platform ID, 0 if unknown
	ScreenScraper int      // systemeid, 0 if unknown
}

// Folder is the default NextUI/MinUI folder name.
func (s System) Folder() string {
	if len(s.Tags) == 0 {
		return ""
	}
	return s.Name + " (" + s.Tags[0] + ")"
}

var all = []System{
	{"gb", "Game Boy", []string{"GB"}, "Nintendo - Game Boy", 33, 9},
	{"gbc", "Game Boy Color", []string{"GBC"}, "Nintendo - Game Boy Color", 22, 10},
	{"gba", "Game Boy Advance", []string{"GBA", "MGBA"}, "Nintendo - Game Boy Advance", 24, 12},
	{"sgb", "Super Game Boy", []string{"SGB"}, "Nintendo - Game Boy", 33, 127},
	{"nes", "Nintendo Entertainment System", []string{"FC"}, "Nintendo - Nintendo Entertainment System", 18, 3},
	{"fds", "Famicom Disk System", []string{"FDS"}, "Nintendo - Family Computer Disk System", 51, 106},
	{"snes", "Super Nintendo Entertainment System", []string{"SFC", "SUPA"}, "Nintendo - Super Nintendo Entertainment System", 19, 4},
	{"n64", "Nintendo 64", []string{"N64"}, "Nintendo - Nintendo 64", 4, 14},
	{"nds", "Nintendo DS", []string{"NDS"}, "Nintendo - Nintendo DS", 20, 15},
	{"virtualboy", "Virtual Boy", []string{"VB"}, "Nintendo - Virtual Boy", 87, 11},
	{"pokemini", "Pokémon mini", []string{"PKM"}, "Nintendo - Pokemon Mini", 166, 211},
	{"mastersystem", "Sega Master System", []string{"SMS"}, "Sega - Master System - Mark III", 64, 2},
	{"genesis", "Sega Genesis", []string{"MD"}, "Sega - Mega Drive - Genesis", 29, 1},
	{"gamegear", "Sega Game Gear", []string{"GG"}, "Sega - Game Gear", 35, 21},
	{"segacd", "Sega CD", []string{"SEGACD"}, "Sega - Mega-CD - Sega CD", 78, 20},
	{"sega32x", "Sega 32X", []string{"32X"}, "Sega - 32X", 30, 19},
	{"sg-1000", "Sega SG-1000", []string{"SG1000"}, "Sega - SG-1000", 84, 109},
	{"saturn", "Sega Saturn", []string{"SATURN"}, "Sega - Saturn", 32, 22},
	{"dreamcast", "Sega Dreamcast", []string{"DC"}, "Sega - Dreamcast", 23, 23},
	{"psx", "Sony PlayStation", []string{"PS"}, "Sony - PlayStation", 7, 57},
	{"psp", "Sony PlayStation Portable", []string{"PSP"}, "Sony - PlayStation Portable", 38, 61},
	{"pcengine", "TurboGrafx-16", []string{"PCE"}, "NEC - PC Engine - TurboGrafx 16", 86, 31},
	{"ngp", "Neo Geo Pocket", []string{"NGP"}, "SNK - Neo Geo Pocket", 119, 25},
	{"ngpc", "Neo Geo Pocket Color", []string{"NGPC"}, "SNK - Neo Geo Pocket Color", 120, 82},
	{"arcade", "Arcade", []string{"FBN"}, "FBNeo - Arcade Games", 52, 75},
	{"atari2600", "Atari 2600", []string{"A2600"}, "Atari - 2600", 59, 26},
	{"atari5200", "Atari 5200", []string{"A5200"}, "Atari - 5200", 66, 40},
	{"atari7800", "Atari 7800", []string{"A7800"}, "Atari - 7800", 60, 41},
	{"atarilynx", "Atari Lynx", []string{"LYNX"}, "Atari - Lynx", 61, 28},
	{"colecovision", "Colecovision", []string{"COLECO"}, "Coleco - ColecoVision", 68, 48},
	{"msx", "Microsoft MSX", []string{"MSX"}, "Microsoft - MSX", 27, 113},
	{"amstradcpc", "Amstrad CPC", []string{"CPC"}, "Amstrad - CPC", 25, 65},
	{"amiga", "Amiga", []string{"PUAE"}, "Commodore - Amiga", 16, 64},
	{"c64", "Commodore 64", []string{"C64"}, "Commodore - 64", 15, 66},
	{"c128", "Commodore 128", []string{"C128"}, "", 0, 0},
	{"vic20", "Commodore VIC20", []string{"VIC"}, "Commodore - VIC-20", 71, 73},
	{"plus4", "Commodore Plus4", []string{"PLUS4"}, "Commodore - Plus-4", 0, 99},
	{"pet", "Commodore PET", []string{"PET"}, "Commodore - PET", 0, 0},
	{"pico8", "Pico-8", []string{"P8"}, "", 0, 234},
	{"doom", "Doom", []string{"PRBOOM"}, "DOOM", 0, 0},
}

// Other ES-DE folder names for the same consoles.
var aliases = map[string]string{
	"megadrive": "genesis", "sfc": "snes", "famicom": "nes", "tg16": "pcengine",
	"megacd": "segacd", "fbneo": "arcade", "mame": "arcade", "pico-8": "pico8",
	"supergb": "sgb", "snesna": "snes", "msx1": "msx", "sega32xna": "sega32x",
}

var (
	byID   = map[string]System{}
	byTag  = map[string]System{}
	byName = map[string]System{}
	tagRe  = regexp.MustCompile(`\(([A-Za-z0-9]+)\)\s*$`)
)

func init() {
	for _, s := range all {
		byID[s.ID] = s
		byName[strings.ToLower(s.Name)] = s
		for _, t := range s.Tags {
			byTag[t] = s
		}
	}
}

// Get returns the system with this ID.
func Get(id string) (System, bool) { s, ok := byID[id]; return s, ok }

// Name returns a readable name even for an unknown ID.
func Name(id string) string {
	if s, ok := byID[id]; ok {
		return s.Name
	}
	return id
}

// All lists every system by name.
func All() []System {
	out := append([]System(nil), all...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Tag extracts the NextUI/MinUI tag from a folder name.
func Tag(folder string) string {
	if m := tagRe.FindStringSubmatch(folder); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

// Identify recognises a ROM folder. Overrides map folder names to system IDs.
func Identify(folder string, overrides map[string]string) (System, bool) {
	if id, ok := overrides[folder]; ok {
		return Get(id)
	}
	if t := Tag(folder); t != "" {
		if s, ok := byTag[t]; ok {
			return s, true
		}
	}
	l := strings.ToLower(folder)
	if a, ok := aliases[l]; ok {
		l = a
	}
	if s, ok := byID[l]; ok {
		return s, true
	}
	s, ok := byName[l]
	return s, ok
}
