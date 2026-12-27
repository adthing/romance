package romname

import (
	"slices"
	"testing"
)

func TestKey(t *testing.T) {
	same := [][2]string{
		{"Super Metroid (JU) [!]", "Super Metroid (Europe) (Rev 1)"},
		{"Legend of Zelda, The (U) (PRG0)", "The Legend of Zelda (E)"},
		{"Pokémon Pinball (U)", "Pokemon Pinball (J)"},
		{"Game (USA) (Disc 1)", "Game (Europe) (Disc 1)"},
	}
	for _, x := range same {
		if Key(x[0]) != Key(x[1]) {
			t.Errorf("%q and %q should be versions: %q, %q", x[0], x[1], Key(x[0]), Key(x[1]))
		}
	}
	// Mixing these up would leave a game off the card.
	differ := [][2]string{
		{"Final Fantasy VII (USA) (Disc 1)", "Final Fantasy VII (USA) (Disc 2)"},
		{"Game (USA) (Disk 1 of 2) (Side A)", "Game (USA) (Disk 1 of 2) (Side B)"},
		{"Mega Man X (U)", "Mega Man 10 (U)"},
		{"ロックマン (J)", "ドラゴン (J)"},
		{"Street Fighter II", "Street Fighter II Turbo"},
		{"Game (U)", "Game+ (U)"},
	}
	for _, x := range differ {
		if Key(x[0]) == Key(x[1]) {
			t.Errorf("%q and %q should differ", x[0], x[1])
		}
	}
	for _, n := range []string{"(USA)", "", "Super Mario World (Hack by Someone)"} {
		if k := Key(n); k != "" {
			t.Errorf("%q can't be compared, but has key %q", n, k)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, x := range []struct {
		region string
		want   []string // best first
	}{
		{"us", []string{"A (USA)", "A (World)", "A", "A (Europe)", "A (Japan)", "A (USA) (Beta)"}},
		{"jp", []string{"A (Japan)", "A (USA)", "A (Europe)"}},
		{"fr", []string{"A (France)", "A (Europe)", "A (World)", "A (USA)"}},
		{"us", []string{"A (UE) (V1.10) [!]", "A (U) (V1.2) [!]", "A (U) [!]", "A (U)", "A (U) [b1]"}},
		{"us", []string{"A (USA) (Rev B)", "A (USA) (Rev A)", "A (USA)"}},
		{"us", []string{"A (J)", "A (J) [T+Eng]"}},
	} {
		got := slices.Clone(x.want)
		slices.Reverse(got)
		slices.SortFunc(got, func(a, b string) int { return Compare(a, b, x.region) })
		if !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", x.region, got, x.want)
		}
	}
	if r := Regions("X (UA)"); !slices.Contains(r, "us") || !slices.Contains(r, "au") {
		t.Error("(UA) is America and Australia:", r)
	}
}
