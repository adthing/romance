package jobs

import (
	"context"
	"slices"
	"testing"
)

func TestActive(t *testing.T) {
	m := New()
	if got := m.ActiveTitles(); len(got) != 0 {
		t.Error("active before any job:", got)
	}
	finished := make(chan bool)
	m.Start("scan", "Scan", func(context.Context, Handle) error { close(finished); return nil })
	<-finished
	m.wg.Wait()
	m.Start("export", "Export to Brick", func(ctx context.Context, _ Handle) error { <-ctx.Done(); return ctx.Err() })
	if got := m.ActiveTitles(); !slices.Equal(got, []string{"Export to Brick"}) {
		t.Error("active jobs:", got)
	}
	m.Shutdown()
	if got := m.Active(); len(got) != 0 {
		t.Error("active after stopping:", got)
	}
}
