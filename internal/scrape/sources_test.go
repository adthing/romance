package scrape

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"romance/internal/config"
	"romance/internal/jobs"
	"romance/internal/store"
)

func zipped(t *testing.T, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		f, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(f, files[i+1])
	}
	z.Close()
	return b.Bytes()
}

// The ROMs in these tests contain "hello".
const helloSHA1, helloCRC = "aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d", "3610a686"

func (w *world) hasheous(t *testing.T, size int, asked *[]string) *hasheous {
	h := newHasheous()
	h.api = serve(t, func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*asked = append(*asked, string(b))
		if len(*asked) == 1 {
			rw.WriteHeader(429) // asks again after a pause
			return
		}
		fmt.Fprintf(rw, `{"name":"Tetris","signature":{"rom":{"size":%d}},"metadata":[{"source":"IGDB","id":"7"},{"source":"LaunchBox","id":"2"},
			{"source":"SteamGridDb","id":"9"},{"source":"Steam","id":""},{"source":"Wikipedia","id":"https://x"}]}`, size)
	})
	fast(h.c)
	return h
}

func TestHasheous(t *testing.T) {
	w := newWorld(t, game("ff01", "gb", "Odd name.gb"), game("ff02", "gb", "Zip.zip"), game("ff03", "gb", "Two.zip"))
	ctx := context.Background()
	zips := map[string][]byte{"ff02": zipped(t, "a.gb", "hello"), "ff03": zipped(t, "a.gb", "hello", "b.gb", "x")}
	for id, b := range zips {
		os.WriteFile(w.m.abs(w.get(id).Launch), b, 0o644)
	}
	var asked []string
	h := w.hasheous(t, 5, &asked)
	w.st.UpdateGame("ff01", func(g *store.Game) error {
		g.Lookups = map[string]store.Lookup{"igdb": {At: time.Now()}, "libretro": {At: time.Now(), Found: true}}
		return nil
	})
	if n, err := w.m.Run(ctx, h, "ff01", ""); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	g := w.get("ff01")
	if g.Identity == nil || g.Identity.IDs["igdb"] != 7 || g.Identity.IDs["launchbox"] != 2 || len(g.Identity.IDs) != 3 || g.Review {
		t.Fatalf("%+v", g.Identity)
	}
	if _, ok := g.Lookups["igdb"]; ok || !g.Lookups["libretro"].Found || !g.Lookups["hasheous"].Found {
		t.Errorf("only sources that found nothing should be asked again: %v", g.Lookups)
	}
	if n, _ := w.m.Run(ctx, h, "ff01", ""); n != 0 {
		t.Error("the same answer counted as new")
	}
	if n, err := w.m.Run(ctx, h, "ff02", ""); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	n := len(asked)
	w.m.Run(ctx, h, "ff03", "")
	w.m.Run(ctx, h, "ff01", "a search")
	if len(asked) != n {
		t.Error("asked about something it can't know")
	}
	if want := fmt.Sprint([]string{`{"sha1":"` + helloSHA1 + `"}`, `{"sha1":"` + helloSHA1 + `"}`, `{"sha1":"` + helloSHA1 + `"}`, `{"crc":"` + helloCRC + `"}`}); fmt.Sprint(asked) != want {
		t.Error(asked)
	}
	// The same CRC with another size is another file.
	w.st.UpdateGame("ff02", func(g *store.Game) error { g.Identity = nil; return nil })
	h = w.hasheous(t, 6, &asked)
	if w.m.Run(ctx, h, "ff02", ""); w.get("ff02").Identity != nil {
		t.Error("believed a CRC whose size differs")
	}
	// Once the file changes, what it was recognised as no longer counts.
	if q := w.m.query(g, ""); q.known("igdb") != 7 || w.m.query(g, "text").known("igdb") != 0 {
		t.Error("known")
	}
	c := g.Clone()
	c.Files[0].Size++
	if w.m.query(c, "").known("igdb") != 0 {
		t.Error("used for a changed file")
	}
}

const launchBoxXML = `<?xml version="1.0" standalone="yes"?><LaunchBox>
<Game><Name>Tetris</Name><DatabaseID>1</DatabaseID><Platform>Nintendo Entertainment System</Platform></Game>
<Game><Name>Tetris</Name><ReleaseDate>1989-06-14T00:00:00-07:00</ReleaseDate><Overview>Blocks &amp; lines</Overview><MaxPlayers>2</MaxPlayers><DatabaseID>2</DatabaseID>
<CommunityRating>4</CommunityRating><Platform>Nintendo Game Boy</Platform><Genres>Puzzle; Strategy</Genres><Developer>Bullet-Proof</Developer></Game>
<Game><Name>Star Fox</Name><ReleaseYear>1993</ReleaseYear><DatabaseID>3</DatabaseID><Platform>Nintendo Game Boy</Platform></Game>
<Game><Name>テトリス</Name><DatabaseID>4</DatabaseID><Platform>Nintendo Game Boy</Platform></Game>
<Game><Name>Street Fighter II: The World Warrior</Name><DatabaseID>5</DatabaseID><Platform>Arcade</Platform></Game>
<Game><Name>Halo</Name><DatabaseID>6</DatabaseID><Platform>Windows</Platform></Game>
<GameAlternateName><AlternateName>Starwing</AlternateName><DatabaseID>3</DatabaseID><Region>Europe</Region></GameAlternateName>
<GameImage><DatabaseID>2</DatabaseID><FileName>jp.png</FileName><Type>Box - Front</Type><Region>Japan</Region></GameImage>
<GameImage><DatabaseID>2</DatabaseID><FileName>us.png</FileName><Type>Box - Front</Type><Region>United States</Region></GameImage>
<GameImage><DatabaseID>2</DatabaseID><FileName>back.png</FileName><Type>Box - Back</Type></GameImage>
<GameImage><DatabaseID>2</DatabaseID><FileName>../x.png</FileName><Type>Box - Front</Type></GameImage>
<GameImage><DatabaseID>2</DatabaseID><FileName>logo.png</FileName><Type>Clear Logo</Type></GameImage>
<GameImage><DatabaseID>3</DatabaseID><FileName>sf-us.png</FileName><Type>Box - Front</Type><Region>North America</Region></GameImage>
<GameImage><DatabaseID>3</DatabaseID><FileName>sf-jp.png</FileName><Type>Box - Front</Type><Region>Japan</Region></GameImage>
</LaunchBox>`

func TestLaunchBox(t *testing.T) {
	w := newWorld(t, game("ab01", "gb", "Tetris (U).gb"), game("ab02", "gb", "Starwing (Europe).gb"), game("ab03", "gb", "Nothing.gb"),
		game("ab04", "arcade", "sf2.zip"), game("ab05", "gb", "Odd name.gb"), game("ab06", "gb", "(J).gb"),
		game("ab07", "neogeo", "sf2.zip"))
	ctx := context.Background()
	data := zipped(t, "Metadata.xml", launchBoxXML, "Mame.xml", `<LaunchBox><MameFile><FileName>sf2</FileName><Name>Street Fighter II: The World Warrior (World 910522)</Name></MameFile></LaunchBox>`)
	full, checks, broken := 0, 0, false
	u := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/Metadata.zip":
			rw.Write(pic())
		case broken:
			rw.WriteHeader(500)
		case r.Header.Get("If-None-Match") == "v1":
			checks++
			rw.WriteHeader(304)
		default:
			full++
			rw.Header().Set("ETag", "v1")
			rw.Write(data)
		}
	})
	open := func() *launchBox {
		l := newLaunchBox(w.dir)
		l.file, l.imageHost = u+"Metadata.zip", u
		fast(l.images)
		return l
	}
	l := open()
	broken = true
	if _, err := w.m.Run(ctx, l, "ab01", ""); !errors.Is(err, ErrStop) {
		t.Fatal("a batch should stop asking when the list can't be loaded:", err)
	}
	broken = false
	if l.Preparing() == "" {
		t.Error("doesn't announce the download")
	}
	if n, err := w.m.Run(ctx, l, "ab01", ""); n != 4 || err != nil {
		t.Fatal(n, err)
	}
	g := w.get("ab01")
	if b := g.Pick(store.BoxArt); b == nil || b.Region != "us" || b.File == "" || g.Pick(store.Logo) == nil {
		t.Fatalf("%+v", b)
	}
	if m := g.Pick(store.MetaKind).Meta; m.Released != "1989-06-14" || m.Description != "Blocks & lines" || m.Genre != "Puzzle, Strategy" || m.Players != "1-2" || m.Rating != .8 {
		t.Errorf("%+v", m)
	}
	// Found by its European name, but neither cover is European.
	if _, err := w.m.Run(ctx, l, "ab02", ""); err != nil || w.get("ab02").Title() != "Star Fox" || w.get("ab02").Pick(store.BoxArt) != nil {
		t.Error(err, w.get("ab02").Selected)
	}
	for _, id := range []string{"ab03", "ab06"} {
		if n, err := w.m.Run(ctx, l, id, ""); n != 0 || err != nil {
			t.Error(id, n, err)
		}
	}
	if w.m.Run(ctx, l, "ab04", ""); w.get("ab04").Title() != "Street Fighter II: The World Warrior" {
		t.Error("arcade:", w.get("ab04").Title())
	}
	if w.m.Run(ctx, l, "ab07", ""); w.get("ab07").Title() != "Street Fighter II: The World Warrior" {
		t.Error("Neo Geo with an arcade name:", w.get("ab07").Title())
	}
	if n, _ := w.m.Run(ctx, l, "ab03", "wing"); n != 3 {
		t.Error("manual search found", n)
	}
	w.st.UpdateGame("ab05", func(g *store.Game) error {
		g.Identity = &store.Identity{Key: fileKey(g.LaunchFile()), IDs: map[string]int{"launchbox": 2}}
		return nil
	})
	if w.m.Run(ctx, l, "ab05", ""); w.get("ab05").Title() != "Tetris" {
		t.Error("didn't use the recognised game")
	}

	// After a restart the saved list is used, and checked once it is old.
	l = open()
	if l.Preparing() != "" {
		t.Error("would download again")
	}
	l.info.At = time.Now().Add(-2 * launchBoxMaxAge)
	if n, err := w.m.Run(ctx, l, "ab03", "tetris"); n != 4 || err != nil || full != 1 || checks != 1 {
		t.Error(n, err, full, checks)
	}
	l.info.At, broken = time.Now().Add(-2*launchBoxMaxAge), true
	if _, err := w.m.Run(ctx, l, "ab01", ""); err != nil {
		t.Error("an old list is better than none:", err)
	}
	if _, err := l.Image(ctx, store.Candidate{URL: "https://evil.example/x"}); err == nil {
		t.Error("fetched from another site")
	}
	if left, _ := filepath.Glob(l.cache + "/.tmp-*"); len(left) != 0 {
		t.Error("left behind", left)
	}
}

func TestSteamGridDB(t *testing.T) {
	w := newWorld(t, game("ac01", "gb", "Tetris (U).gb"), game("ac02", "gb", "Odd name.gb"))
	ctx := context.Background()
	var u string
	u = serve(t, func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/img/") {
			if r.Header.Get("Authorization") != "" {
				t.Error("sent the key with an image request")
			}
			rw.Write(pic())
			return
		}
		if r.Header.Get("Authorization") != "Bearer SGKEY" {
			rw.WriteHeader(401)
			return
		}
		switch {
		case r.URL.Path == "/search/autocomplete/Tetris":
			fmt.Fprint(rw, `{"success":true,"data":[{"id":9,"name":"Tetris"},{"id":10,"name":"Tetris Effect"}]}`)
		case r.URL.Path == "/grids/game/9":
			if r.URL.Query().Get("nsfw") != "false" || strings.Contains(r.URL.Query().Get("dimensions"), "460x215") {
				t.Error(r.URL.RawQuery)
			}
			fmt.Fprintf(rw, `{"success":true,"data":[{"id":1,"style":"no_logo","url":"%simg/1.png"},{"id":2,"url":"https://evil.example/2.png"}]}`, u)
		case r.URL.Path == "/logos/game/9":
			fmt.Fprintf(rw, `{"success":true,"data":[{"id":1,"style":"official","url":"%simg/l.png"}]}`, u)
		default:
			t.Error("unexpected", r.URL.Path)
			rw.WriteHeader(404)
		}
	})
	s := newSteamGridDB(config.SteamGridDB{APIKey: "SGKEY"})
	s.api, s.imageHost = u, "127.0.0.1"
	fast(s.c)
	fast(s.images)
	if n, err := w.m.Run(ctx, s, "ac01", ""); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if g := w.get("ac01"); g.Pick(store.BoxArt) != nil || !g.Review || g.Candidates[0].Title != "Tetris (no logo)" {
		t.Errorf("a match by name should only be offered: %+v", g.Candidates)
	}
	w.st.UpdateGame("ac02", func(g *store.Game) error {
		g.Identity = &store.Identity{Key: fileKey(g.LaunchFile()), Name: "Tetris", IDs: map[string]int{"steamgriddb": 9}}
		return nil
	})
	if _, err := w.m.Run(ctx, s, "ac02", ""); err != nil || w.get("ac02").Pick(store.BoxArt) == nil {
		t.Error("a recognised game's cover wasn't used:", err)
	}
	s.key.Store(&config.SteamGridDB{APIKey: "WRONGKEY"})
	if _, err := s.Search(ctx, w.m.query(w.get("ac01"), "")); !errors.Is(err, ErrStop) || strings.Contains(err.Error(), "WRONGKEY") {
		t.Error(err)
	}
}

func TestIGDBByNumber(t *testing.T) {
	w := newWorld(t, game("ad01", "gb", "Odd name.gb"))
	gone := false
	var asked []string
	u := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			fmt.Fprint(rw, `{"access_token":"t","expires_in":5000}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, string(b))
		if gone {
			fmt.Fprint(rw, `[]`)
			return
		}
		fmt.Fprint(rw, `[{"id":7,"name":"Tetris"}]`)
	})
	i := newIGDB(config.IGDB{ClientID: "id", ClientSecret: "secret"})
	i.auth, i.api = u+"token", u+"games"
	fast(i.c)
	w.st.UpdateGame("ad01", func(g *store.Game) error {
		g.Identity = &store.Identity{Key: fileKey(g.LaunchFile()), IDs: map[string]int{"igdb": 7}}
		return nil
	})
	if _, err := w.m.Run(context.Background(), i, "ad01", ""); err != nil || w.get("ad01").Title() != "Tetris" || len(asked) != 1 || !strings.Contains(asked[0], "where id = 7;") {
		t.Error(err, asked)
	}
	gone = true
	if _, err := i.Search(context.Background(), w.m.query(w.get("ad01"), "")); err != nil || len(asked) != 3 || !strings.Contains(asked[2], `search "Odd name"`) {
		t.Error("should fall back to the name:", err, asked)
	}
}

// A game recognised during a batch is asked about again at sources that had
// found nothing, within the same batch.
func TestBatchUsesIdentity(t *testing.T) {
	w := newWorld(t, game("ae01", "gb", "A.gb"))
	w.st.UpdateGame("ae01", func(g *store.Game) error {
		g.Lookups = map[string]store.Lookup{"fake": {At: time.Now().Add(-time.Hour)}}
		return nil
	})
	asked := []string{"skip the 429"}
	f := &fake{}
	w.m.scrapers = []Scraper{w.hasheous(t, 5, &asked), f}
	j := jobs.New()
	defer j.Shutdown()
	w.m.StartBatch(j, []string{"hasheous", "fake"}, []string{"ae01"}, false, false)
	for j.List()[0].Active() {
		time.Sleep(time.Millisecond)
	}
	if f.n != 1 {
		t.Errorf("asked %d times: %+v", f.n, j.List()[0])
	}
}
