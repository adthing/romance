package export

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"romance/internal/jobs"
	"romance/internal/store"
)

func (e *env) asZip(on bool) {
	e.t.Helper()
	if _, err := e.st.UpdateDevice(e.dev, func(d *store.Device) error { d.Zip = on; return nil }); err != nil {
		e.t.Fatal(err)
	}
}

// writeZip runs WriteZip as a job and returns what it wrote and how it ended.
func writeZip(p *Plan) ([]byte, jobs.Status) {
	var b bytes.Buffer
	j := jobs.New()
	id, _ := j.Start("x", "x", func(ctx context.Context, h jobs.Handle) error { return p.WriteZip(ctx, &b, h) })
	for {
		if s, _ := j.Get(id); !s.Active() {
			return b.Bytes(), s
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestZipMatchesCard(t *testing.T) {
	const own = "name = 'Own'\nroms = 'Games'\nart = 'Pics/{system}/{name}'\n[systems]\ngb = 'GB'\npsx = 'PS'\n"
	for _, preset := range []string{"nextui", "minui", "esde", "own"} {
		t.Run(preset, func(t *testing.T) {
			e := setup(t, "nextui", "gb", "psx")
			if preset == "own" {
				put(t, e.st.FrontendsDir()+"/own.toml", own)
				preset = customPrefix + "own"
			}
			e.st.UpdateDevice(e.dev, func(d *store.Device) error { d.Preset = preset; return nil })
			before := snapshot(t, e.lib)
			e.export()

			e.asZip(true)
			p := e.plan()
			if len(p.Of(Conflict)) > 0 || !p.Fits() {
				t.Fatalf("%+v", p.Ops)
			}
			if got := len(p.Warnings) > 0; got != (preset == "esde") {
				t.Error("warnings:", p.Warnings)
			}
			b, s := writeZip(p)
			if s.State != jobs.Done {
				t.Fatal(s.State, s.Message)
			}
			z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, f := range z.File {
				names = append(names, f.Name)
				r, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(r)
				if err != nil || string(got) != e.read(f.Name) {
					t.Errorf("%s differs from the card: %v", f.Name, err)
				}
				if f.Method != zip.Store || f.Modified.Year() < 1980 {
					t.Errorf("%+v", f.FileHeader)
				}
			}
			slices.Sort(names)
			e.wantTree(names...)
			if snapshot(t, e.lib) != before {
				t.Error("the library was modified")
			}

			// The card is as it was, and can be used again.
			e.asZip(false)
			if p := e.plan(); p.Changes() != 0 {
				t.Errorf("%+v", p.Ops)
			}
		})
	}
}

func TestZipNeedsApproval(t *testing.T) {
	e := setup(t, "nextui", "gb")
	e.export()
	card := e.plan().Token
	e.asZip(true)
	p := e.plan()
	if _, err := e.ex.PlanZip(e.device(), card); err != ErrChanged {
		t.Error("a card's token was accepted:", err)
	}
	if _, err := e.ex.PlanZip(e.device(), p.Token); err != nil {
		t.Error(err)
	}
	if err := e.ex.Apply(context.Background(), e.device(), p.Token, jobs.Handle{}); err != ErrChanged {
		t.Error("a zip device wrote to a card:", err)
	}
	e.systems("gb", "psx")
	if _, err := e.ex.PlanZip(e.device(), p.Token); err != ErrChanged {
		t.Error(err)
	}
	e.systems()
	if _, err := e.ex.PlanZip(e.device(), e.plan().Token); err == nil || err == ErrChanged {
		t.Error("an empty zip:", err)
	}
	e.asZip(false)
	if _, err := e.ex.PlanZip(e.device(), p.Token); err != ErrChanged {
		t.Error(err)
	}
}

func TestZipStopsAtFailure(t *testing.T) {
	e := setup(t, "nextui", "gb")
	e.asZip(true)
	p := e.plan()
	os.WriteFile(e.lib+"/Roms/Game Boy (GB)/Tetris (World).gb", []byte("longer than before"), 0o644)
	b, s := writeZip(p)
	if s.State != jobs.Failed || !strings.Contains(s.Message, "Tetris (World).gb") {
		t.Error(s.State, s.Message)
	}
	if _, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); err == nil {
		t.Error("an incomplete zip can be opened")
	}
}
