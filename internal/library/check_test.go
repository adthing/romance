package library

import (
	"runtime"
	"strings"
	"testing"

	"romance/internal/store"
)

func kinds(g *store.Game) string {
	var l []string
	for _, i := range g.Issues {
		l = append(l, i.Kind)
	}
	return strings.Join(l, ",")
}

func nes(prg, chr byte, size int) string {
	b := make([]byte, size)
	copy(b, "NES\x1a")
	b[4], b[5] = prg, chr
	return string(b)
}

func gb(code byte, size int) string {
	b := make([]byte, size)
	copy(b[0x104:], nintendoLogo)
	b[0x148] = code
	for _, c := range b[0x134:0x14d] {
		b[0x14d] -= c + 1
	}
	return string(b)
}

func gba() string {
	b := make([]byte, 1<<12)
	b[0xb2] = 0x96
	return string(b)
}

func genesis(name string, start byte) string {
	b := make([]byte, 1<<12)
	copy(b[0x100:], name)
	b[6] = start
	return string(b)
}

func TestIssues(t *testing.T) {
	lib := t.TempDir()
	want := map[string]string{} // path -> kinds
	rom := func(p, content, kinds string) {
		put(t, lib+"/"+p, content)
		want[p] = kinds
	}
	rom("nes/Good.nes", nes(2, 1, 16+(2<<14)+(1<<13)), "")
	rom("nes/Half.nes", nes(2, 1, 16+(2<<14)), "short")
	rom("nes/Bigger.nes", nes(1, 0, 1<<16), "")
	rom("nes/Page.nes", "<!DOCTYPE html><title>404</title>", "damaged")
	rom("nes/Empty.nes", "", "damaged")
	rom("gb/Good.gb", gb(0, 32<<10), "")
	rom("gb/Half.gb", gb(1, 32<<10), "short")
	rom("gb/Junk.gb", strings.Repeat("junk", 200), "damaged")
	rom("gb/Lost.nes", nes(1, 0, 16+(16<<10)), "console")
	rom("gba/Good (U) [!].gba", gba(), "")
	rom("gba/Dump (U) [b1].gba", gba(), "bad")
	rom("gba/Old.gb", gb(0, 32<<10), "")
	rom("genesis/Good.bin", genesis("SEGA MEGA DRIVE", 0), "")
	rom("genesis/Unlicensed.bin", genesis("", 2), "")
	rom("genesis/Junk.bin", genesis("", 0), "damaged")
	rom("snes/Any.sfc", "no header to check", "")
	rom("psx/Lone.bin", "b", "nocue")
	rom("psx/Packed.bin.ecm", "e", "packed")
	if runtime.GOOS != "windows" { // which can't store this name either
		rom("gb/What?.gb", gb(0, 32<<10), "name")
	}
	for _, x := range []struct{ name, cue, files, kinds string }{
		{"Fine", "Fine.bin", "Fine.bin", ""},
		{"Fixable", "Old name.BIN", "Fixable.bin", "missing"},
		{"Unsure", "Old name.bin", "A.bin B.bin", "missing"},
		{"Outside", "../Fine/Fine.bin", "", "missing"},
	} {
		put(t, lib+"/psx/"+x.name+"/"+x.name+".cue", `FILE "`+x.cue+`" BINARY`)
		for f := range strings.FieldsSeq(x.files) {
			put(t, lib+"/psx/"+x.name+"/"+f, x.name)
		}
		want["psx/"+x.name] = x.kinds
	}
	put(t, lib+"/psx/Direct/Direct.m3u", "Track 1.bin")
	put(t, lib+"/psx/Direct/Track 1.bin", "1")
	put(t, lib+"/psx/Direct/Track 2.ape", "2")
	want["psx/Direct"] = "nocue,packed"

	l, st := open(t, lib)
	scan(t, l)
	g := byPath(st)
	for p, k := range want {
		if g[p] == nil || kinds(g[p]) != k {
			t.Errorf("%s: want %q, got %+v", p, k, g[p])
		}
	}
	if len(g) != len(want) {
		t.Errorf("%d games, want %d", len(g), len(want))
	}
	if f := g["psx/Fixable"].Issues[0].Fix; !strings.Contains(f, "“Fixable.bin”") {
		t.Error("no suggestion:", f)
	}
	if f := g["psx/Unsure"].Issues[0].Fix; f != "" {
		t.Error("guessed:", f)
	}
	if len(Issues(st.Games(), false)[g["nes/Empty.nes"].ID]) != 1 {
		t.Error("empty files look identical")
	}

	// A second scan changes nothing. Fixing a file clears what was ignored.
	id := g["gb/Half.gb"].ID
	st.UpdateGame(id, func(g *store.Game) error { g.Ignored = []string{g.Issues[0].Key()}; return nil })
	before, _ := st.Game(id)
	scan(t, l)
	if after, _ := st.Game(id); after != before {
		t.Error("an unchanged game was saved again")
	}
	if !Issues(st.Games(), false)[id][0].Ignored {
		t.Error("not ignored")
	}
	put(t, lib+"/gb/Half.gb", gb(1, 64<<10))
	scan(t, l)
	if after, _ := st.Game(id); len(after.Issues) != 0 || len(after.Ignored) != 0 {
		t.Errorf("%+v", after)
	}
}

// Games saved by an older version are checked once, although nothing changed.
func TestChecksOldGames(t *testing.T) {
	lib := t.TempDir()
	put(t, lib+"/gb/Half.gb", gb(1, 32<<10))
	l, st := open(t, lib)
	scan(t, l)
	g := st.Games()[0]
	st.UpdateGame(g.ID, func(g *store.Game) error { g.Issues, g.Checked = nil, 0; return nil })
	scan(t, l)
	if g := st.Games()[0]; kinds(g) != "short" || g.Checked != checkVersion {
		t.Fatalf("%+v", g)
	}
}

func TestFolderIssue(t *testing.T) {
	game := func(launch string, files ...string) *store.Game {
		g := &store.Game{Path: "psx/Name", IsDir: true, Launch: "psx/Name/" + launch}
		for _, f := range files {
			g.Files = append(g.Files, store.File{Path: "psx/Name/" + f})
		}
		return g
	}
	for want, g := range map[string]*store.Game{
		"":                  game("NAME.cue", "NAME.cue", "x.bin"),
		"to “Nmae”":         game("Nmae.cue", "Nmae.cue", "Nmae.bin"),
		"called “Name.m3u”": game("Name (Disc 1).cue", "Name (Disc 1).cue", "Name (Disc 2).cue"),
		"to “Other (USA)”":  game("Other (USA).m3u", "Other (USA).m3u", "1.cue", "2.cue"),
	} {
		is := folderIssue(g)
		if want == "" && is != nil || want != "" && (len(is) != 1 || !strings.Contains(is[0].Fix, want)) {
			t.Errorf("%q: %+v", want, is)
		}
	}
}
