package scrape

import (
	"path"
	"slices"
	"strings"

	"romance/internal/romname"
)

// rank orders results for a ROM: same region first, oddities last.
func rank(rom, name string) int {
	n := 0
	want, have := romname.Regions(rom), romname.Regions(name)
	for _, r := range want {
		if slices.Contains(have, r) {
			n -= 10
			break
		}
	}
	if slices.Contains(have, "wor") {
		n -= 4
	}
	if len(want) == 0 && slices.Contains(have, "us") {
		n -= 3
	}
	if romname.Unusual(name) {
		n += 20
	}
	return n
}

func stem(file string) string { return strings.TrimSuffix(file, path.Ext(file)) }
