// Package romname reads what ROM names say: the title, regions, revision and
// disc.
package romname

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	tagRe    = regexp.MustCompile(`[\(\[]([^\)\]]*)[\)\]]`)
	numberRe = regexp.MustCompile(`^\d{3,4} - `)
	wordRe   = regexp.MustCompile(`[a-z0-9]+`)
	accents  = strings.NewReplacer("é", "e", "è", "e", "ê", "e", "ë", "e", "á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a",
		"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ō", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ū", "u",
		"ñ", "n", "ç", "c", "'", "", "’", "")
	roman = map[string]string{"ii": "2", "iii": "3", "iv": "4", "v": "5", "vi": "6", "vii": "7", "viii": "8", "ix": "9", "x": "10",
		"xi": "11", "xii": "12", "xiii": "13"}
)

// Clean removes the tags and leading release number from a ROM name.
func Clean(name string) string {
	name = numberRe.ReplaceAllString(name, "")
	return strings.TrimSpace(tagRe.ReplaceAllString(name, ""))
}

// Normalize reduces a name to a form that ignores tags, punctuation, case,
// articles, "and", and whether numbers are written as numerals.
func Normalize(name string) string {
	s := accents.Replace(strings.ToLower(Clean(name)))
	var b strings.Builder
	for i, w := range wordRe.FindAllString(s, -1) {
		if w == "the" || w == "and" {
			continue
		}
		if r, ok := roman[w]; ok && i > 0 {
			w = r
		}
		b.WriteString(w)
	}
	return b.String()
}

var regionNames = map[string][]string{
	"us": {"u", "us", "usa", "united states", "america", "north america"}, "eu": {"e", "eu", "eur", "europe", "european union"},
	"jp": {"j", "jp", "japan"}, "wor": {"w", "wor", "world", "ss"}, "uk": {"uk", "united kingdom"},
	"fr": {"f", "fr", "france"}, "de": {"g", "de", "germany"}, "es": {"s", "sp", "es", "spain"}, "it": {"i", "it", "italy"},
	"kr": {"k", "kr", "korea"}, "au": {"a", "au", "australia"}, "br": {"b", "br", "brazil"},
}

// Regions reads the regions from a name's tags, e.g. "(UE)" or "(USA, Europe)".
func Regions(name string) []string {
	var out []string
	add := func(s string) bool {
		s = strings.ToLower(strings.TrimSpace(s))
		for code, names := range regionNames {
			if slices.Contains(names, s) {
				if !slices.Contains(out, code) {
					out = append(out, code)
				}
				return true
			}
		}
		return false
	}
	for i, m := range tagRe.FindAllStringSubmatch(name, -1) {
		matched := false
		for p := range strings.SplitSeq(m[1], ",") {
			matched = add(p) || matched
		}
		// Old style combined tags: (UE), (JU), (UA), (JUE).
		if t := m[1]; !matched && i == 0 && len(t) <= 3 && t == strings.ToUpper(t) && strings.Trim(t, "UEJA") == "" {
			for _, c := range t {
				add(string(c))
			}
		}
		// Later tags are languages, which look the same: (USA) (En,Fr).
		if len(out) > 0 {
			break
		}
	}
	return out
}

// Region is a region that covers can be compared by.
type Region struct{ Code, Name string }

// AllRegions lists the regions in display order.
var AllRegions = []Region{{"jp", "Japanese"}, {"us", "American"}, {"eu", "European"}, {"wor", "Worldwide"}, {"uk", "British"},
	{"fr", "French"}, {"de", "German"}, {"es", "Spanish"}, {"it", "Italian"}, {"kr", "Korean"}, {"au", "Australian"}, {"br", "Brazilian"}}

// RegionCodes reads a candidate's region, which each source writes its own
// way: "jp", "us, eu" or "Japan".
func RegionCodes(region string) []string {
	if region == "" {
		return nil
	}
	return Regions("(" + region + ")")
}

var badDump = regexp.MustCompile(`\[b\d*\w?\]`)

// BadDump reports whether a name says the file was copied badly.
func BadDump(name string) bool { return badDump.MatchString(name) }

// CardProblem explains why FAT, which memory cards use, can't store a file or
// folder name. It is empty if there is no problem.
func CardProblem(name string) string {
	switch {
	case strings.ContainsAny(name, `<>:"\|?*`) || strings.ContainsFunc(name, unicode.IsControl):
		return "the name has a character FAT can't store"
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, " "):
		return "FAT can't store names ending in a dot or space"
	case len(name) > 255:
		return "the name is too long"
	}
	return ""
}
