package romname

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var (
	unusual = regexp.MustCompile(`(?i)[\(\[](beta|proto|demo|sample|unl|pirate|hack|aftermarket|virtual console|kiosk)`)
	// GoodTools marks bad dumps, hacks, overdumps, pirates, trainers, fixes and
	// alternates this way. Translations, [T+Eng], aren't among them.
	altered = regexp.MustCompile(`\[[bhoptfa]\d*\w?\]`)
	hackTag = regexp.MustCompile(`(?i)[\(\[][^\)\]]*\bhack\b`)
	discTag = regexp.MustCompile(`(?i)[\(\[]((?:dis[ck]|cd|side|tape|part|vol|volume|cart)\b[^\)\]]*)[\)\]]`)
	revTag  = regexp.MustCompile(`(?i)[\(\[](?:rev(?:ision)?[ .]*(\d[\d.]*|[a-z])|v(?:ersion)?[ .]*(\d[\d.]*[a-z]?)|prg[ .]*(\d+))[\)\]]`)
)

// Unusual reports whether a name is tagged as something other than a normal
// release, such as a beta.
func Unusual(name string) bool { return unusual.MatchString(name) }

// Key is the same for versions of one game: other regions, revisions and dumps.
// Discs of a game differ. It is empty if the name can't be compared, which
// includes hacks: they are games of their own.
//
// It is stricter than Normalize, because games with equal keys may replace each
// other on a card.
func Key(name string) string {
	if hackTag.MatchString(name) {
		return ""
	}
	words := strings.FieldsFunc(accents.Replace(strings.ToLower(Clean(name))), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && r != '+'
	})
	words = slices.DeleteFunc(words, func(w string) bool { return w == "the" || w == "and" })
	if len(words) == 0 {
		return ""
	}
	return strings.Join(words, " ") + "|" + Disc(name)
}

// Disc is a name's disc, side or part, or "".
func Disc(name string) string {
	var l []string
	for _, m := range discTag.FindAllStringSubmatch(name, -1) {
		l = append(l, strings.ToLower(m[1]))
	}
	return strings.Join(l, ",")
}

// Compare orders versions of one game, best first, for someone who prefers a
// region: normal releases before oddities, then by region, then the latest
// revision.
func Compare(a, b, region string) int {
	odd := func(n string) int { return truth(unusual.MatchString(n) || altered.MatchString(n)) }
	good := func(n string) int { return truth(strings.Contains(n, "[!]")) }
	return cmp.Or(
		cmp.Compare(odd(a), odd(b)),
		cmp.Compare(regionRank(a, region), regionRank(b, region)),
		cmp.Compare(good(b), good(a)),
		compareRevisions(revision(b), revision(a)),
		cmp.Compare(len(a), len(b)),
		cmp.Compare(a, b),
	)
}

func truth(b bool) int {
	if b {
		return 1
	}
	return 0
}

// regionRank is how far down the list of acceptable regions a name's best one is.
func regionRank(name, region string) int {
	order := []string{region, "wor"}
	if slices.Contains([]string{"uk", "fr", "de", "es", "it"}, region) {
		order = []string{region, "eu", "wor"}
	}
	have := Regions(name)
	if len(have) == 0 {
		return len(order) // unknown, so better than one known to be another
	}
	order = append(order, "", "us", "eu", "uk", "au", "jp")
	best := len(order)
	for _, r := range have {
		if i := slices.Index(order, r); i >= 0 {
			best = min(best, i)
		}
	}
	return best
}

func revision(name string) string {
	m := revTag.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1] + m[2] + m[3])
}

func compareRevisions(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		n, err1 := strconv.Atoi(x[i])
		m, err2 := strconv.Atoi(y[i])
		c := cmp.Compare(x[i], y[i])
		if err1 == nil && err2 == nil {
			c = cmp.Compare(n, m)
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(x), len(y))
}
