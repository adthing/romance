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
	LaunchBox     string   // platform name, empty if unknown
}

// Folder is the default NextUI/MinUI folder name.
func (s System) Folder() string {
	if len(s.Tags) == 0 {
		return ""
	}
	return s.Name + " (" + s.Tags[0] + ")"
}

var all = []System{
	{"gb", "Game Boy", []string{"GB"}, "Nintendo - Game Boy", 33, 9, "Nintendo Game Boy"},
	{"gbc", "Game Boy Color", []string{"GBC"}, "Nintendo - Game Boy Color", 22, 10, "Nintendo Game Boy Color"},
	{"gba", "Game Boy Advance", []string{"GBA", "MGBA"}, "Nintendo - Game Boy Advance", 24, 12, "Nintendo Game Boy Advance"},
	{"sgb", "Super Game Boy", []string{"SGB"}, "Nintendo - Game Boy", 33, 127, "Nintendo Game Boy"},
	{"nes", "Nintendo Entertainment System", []string{"FC"}, "Nintendo - Nintendo Entertainment System", 18, 3, "Nintendo Entertainment System"},
	{"fds", "Famicom Disk System", []string{"FDS"}, "Nintendo - Family Computer Disk System", 51, 106, "Nintendo Famicom Disk System"},
	{"snes", "Super Nintendo Entertainment System", []string{"SFC", "SUPA"}, "Nintendo - Super Nintendo Entertainment System", 19, 4, "Super Nintendo Entertainment System"},
	{"n64", "Nintendo 64", []string{"N64"}, "Nintendo - Nintendo 64", 4, 14, "Nintendo 64"},
	{"nds", "Nintendo DS", []string{"NDS"}, "Nintendo - Nintendo DS", 20, 15, "Nintendo DS"},
	{"virtualboy", "Virtual Boy", []string{"VB"}, "Nintendo - Virtual Boy", 87, 11, "Nintendo Virtual Boy"},
	{"pokemini", "Pokémon mini", []string{"PKM"}, "Nintendo - Pokemon Mini", 166, 211, "Nintendo Pokemon Mini"},
	{"mastersystem", "Sega Master System", []string{"SMS"}, "Sega - Master System - Mark III", 64, 2, "Sega Master System"},
	{"genesis", "Sega Genesis", []string{"MD"}, "Sega - Mega Drive - Genesis", 29, 1, "Sega Genesis"},
	{"gamegear", "Sega Game Gear", []string{"GG"}, "Sega - Game Gear", 35, 21, "Sega Game Gear"},
	{"segacd", "Sega CD", []string{"SEGACD"}, "Sega - Mega-CD - Sega CD", 78, 20, "Sega CD"},
	{"sega32x", "Sega 32X", []string{"32X"}, "Sega - 32X", 30, 19, "Sega 32X"},
	{"sg-1000", "Sega SG-1000", []string{"SG1000"}, "Sega - SG-1000", 84, 109, "Sega SG-1000"},
	{"saturn", "Sega Saturn", []string{"SATURN"}, "Sega - Saturn", 32, 22, "Sega Saturn"},
	{"dreamcast", "Sega Dreamcast", []string{"DC"}, "Sega - Dreamcast", 23, 23, "Sega Dreamcast"},
	{"psx", "Sony PlayStation", []string{"PS"}, "Sony - PlayStation", 7, 57, "Sony Playstation"},
	{"psp", "Sony PlayStation Portable", []string{"PSP"}, "Sony - PlayStation Portable", 38, 61, "Sony PSP"},
	{"pcengine", "TurboGrafx-16", []string{"PCE"}, "NEC - PC Engine - TurboGrafx 16", 86, 31, "NEC TurboGrafx-16"},
	{"ngp", "Neo Geo Pocket", []string{"NGP"}, "SNK - Neo Geo Pocket", 119, 25, "SNK Neo Geo Pocket"},
	{"ngpc", "Neo Geo Pocket Color", []string{"NGPC"}, "SNK - Neo Geo Pocket Color", 120, 82, "SNK Neo Geo Pocket Color"},
	{"arcade", "Arcade", []string{"FBN"}, "FBNeo - Arcade Games", 52, 75, "Arcade"},
	{"atari2600", "Atari 2600", []string{"A2600"}, "Atari - 2600", 59, 26, "Atari 2600"},
	{"atari5200", "Atari 5200", []string{"A5200"}, "Atari - 5200", 66, 40, "Atari 5200"},
	{"atari7800", "Atari 7800", []string{"A7800"}, "Atari - 7800", 60, 41, "Atari 7800"},
	{"atarilynx", "Atari Lynx", []string{"LYNX"}, "Atari - Lynx", 61, 28, "Atari Lynx"},
	{"colecovision", "Colecovision", []string{"COLECO"}, "Coleco - ColecoVision", 68, 48, "ColecoVision"},
	{"msx", "Microsoft MSX", []string{"MSX"}, "Microsoft - MSX", 27, 113, "Microsoft MSX"},
	{"amstradcpc", "Amstrad CPC", []string{"CPC"}, "Amstrad - CPC", 25, 65, "Amstrad CPC"},
	{"amiga", "Amiga", []string{"PUAE"}, "Commodore - Amiga", 16, 64, "Commodore Amiga"},
	{"c64", "Commodore 64", []string{"C64"}, "Commodore - 64", 15, 66, "Commodore 64"},
	{"c128", "Commodore 128", []string{"C128"}, "", 0, 0, "Commodore 128"},
	{"vic20", "Commodore VIC20", []string{"VIC"}, "Commodore - VIC-20", 71, 73, "Commodore VIC-20"},
	{"plus4", "Commodore Plus4", []string{"PLUS4"}, "Commodore - Plus-4", 0, 99, "Commodore Plus 4"},
	{"pet", "Commodore PET", []string{"PET"}, "Commodore - PET", 0, 0, "Commodore PET"},
	{"pico8", "Pico-8", []string{"P8"}, "", 0, 234, "PICO-8"},
	{"doom", "Doom", []string{"PRBOOM"}, "DOOM", 0, 0, ""},
	{"n3ds", "Nintendo 3DS", []string{"3DS"}, "Nintendo - Nintendo 3DS", 37, 17, "Nintendo 3DS"},
	{"gc", "Nintendo GameCube", []string{"GC"}, "Nintendo - GameCube", 21, 13, "Nintendo GameCube"},
	{"wii", "Nintendo Wii", []string{"WII"}, "Nintendo - Wii", 5, 16, "Nintendo Wii"},
	{"wiiu", "Nintendo Wii U", []string{"WIIU"}, "Nintendo - Wii U", 41, 18, "Nintendo Wii U"},
	{"switch", "Nintendo Switch", []string{"NSW"}, "", 130, 225, "Nintendo Switch"},
	{"ps2", "Sony PlayStation 2", []string{"PS2"}, "Sony - PlayStation 2", 8, 58, "Sony Playstation 2"},
	{"ps3", "Sony PlayStation 3", []string{"PS3"}, "Sony - PlayStation 3", 9, 59, "Sony Playstation 3"},
	{"psvita", "Sony PlayStation Vita", []string{"PSVITA"}, "Sony - PlayStation Vita", 46, 62, "Sony Playstation Vita"},
	{"supergrafx", "PC Engine SuperGrafx", []string{"SUPERGRAFX"}, "NEC - PC Engine SuperGrafx", 128, 105, "PC Engine SuperGrafx"},
	{"pcfx", "NEC PC-FX", []string{"PCFX"}, "NEC - PC-FX", 274, 72, "NEC PC-FX"},
	{"neogeo", "Neo Geo", []string{"NEOGEO"}, "SNK - Neo Geo", 80, 142, "SNK Neo Geo AES"},
	{"wonderswan", "WonderSwan", []string{"WS"}, "Bandai - WonderSwan", 57, 45, "WonderSwan"},
	{"wonderswancolor", "WonderSwan Color", []string{"WSC"}, "Bandai - WonderSwan Color", 123, 46, "WonderSwan Color"},
	{"atarijaguar", "Atari Jaguar", []string{"JAGUAR"}, "Atari - Jaguar", 62, 27, "Atari Jaguar"},
	{"intellivision", "Intellivision", []string{"INTELLIVISION"}, "Mattel - Intellivision", 67, 115, "Mattel Intellivision"},
	{"vectrex", "Vectrex", []string{"VECTREX"}, "GCE - Vectrex", 70, 102, "GCE Vectrex"},
	{"dos", "DOS", []string{"DOS"}, "DOS", 13, 135, "MS-DOS"},
	{"pc", "IBM PC", []string{"PC"}, "DOS", 13, 135, "MS-DOS"},
	{"scummvm", "ScummVM", []string{"SCUMMVM"}, "ScummVM", 0, 123, "ScummVM"},
}

// Other ES-DE folder names for the same consoles.
var aliases = map[string]string{
	"megadrive": "genesis", "sfc": "snes", "famicom": "nes", "tg16": "pcengine",
	"megacd": "segacd", "fbneo": "arcade", "mame": "arcade", "pico-8": "pico8",
	"supergb": "sgb", "snesna": "snes", "msx1": "msx", "sega32xna": "sega32x",
	"3ds": "n3ds", "gamecube": "gc", "ngc": "gc", "jaguar": "atarijaguar",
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

// Familiar short names, for places too small for the full one.
var short = map[string]string{
	"gb": "GB", "gbc": "GBC", "gba": "GBA", "nes": "NES", "fds": "Famicom Disk", "snes": "SNES", "n64": "N64", "nds": "DS",
	"mastersystem": "Master System", "genesis": "Genesis", "gamegear": "Game Gear", "sega32x": "32X", "sg-1000": "SG-1000",
	"saturn": "Saturn", "dreamcast": "Dreamcast", "psx": "PS1", "psp": "PSP", "pcengine": "TG-16", "ngp": "NGP", "ngpc": "NGPC",
	"atarilynx": "Lynx", "msx": "MSX", "amstradcpc": "CPC", "c64": "C64", "c128": "C128", "vic20": "VIC-20", "plus4": "Plus/4", "pet": "PET",
	"n3ds": "3DS", "gc": "GameCube", "wii": "Wii", "wiiu": "Wii U", "switch": "Switch", "ps2": "PS2", "ps3": "PS3", "psvita": "Vita",
	"supergrafx": "SuperGrafx", "pcfx": "PC-FX", "wonderswancolor": "WS Color", "atarijaguar": "Jaguar", "pc": "PC",
}

// Short returns a short name, or the full one if there is none.
func Short(id string) string {
	if s, ok := short[id]; ok {
		return s
	}
	return Name(id)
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
