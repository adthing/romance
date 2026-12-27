package export

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"time"

	"romance/internal/jobs"
	"romance/internal/store"
)

// zipNotes says what romance can't do for the user, because it doesn't see the
// card the zip is extracted to.
func (pl *planner) zipNotes() {
	p, big, lists := pl.p, 0, false
	for _, o := range p.Of(Add) {
		if o.Size > 1<<32-1 {
			big++
		}
		lists = lists || o.gamelist != nil
	}
	if lists {
		p.Warnings = append(p.Warnings, "The zip has a new gamelist.xml for each console. If your card already has them, extracting the zip replaces them, with any edits you made on the device. To keep yours, skip those files.")
	}
	if big > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("Files larger than 4 GB: %d. A FAT32 card can't store them, but an exFAT card can.", big))
	}
	if pl.preset.tagged && len(p.Of(Add)) > 0 {
		p.Notes = append(p.Notes, "If your card already has a folder for a console under another name, its games could end up in two folders. Compare the folder names before you extract.")
	}
}

// PlanZip plans a download again and checks that it is still what the user
// approved. token must come from the plan they saw.
func (e *Exporter) PlanZip(d *store.Device, token string) (*Plan, error) {
	if !d.Zip { // switched to a card since the preview
		return nil, ErrChanged
	}
	p, err := e.Plan(d)
	if err != nil {
		return nil, err
	}
	if p.Token != token {
		return nil, ErrChanged
	}
	if len(p.Of(Add)) == 0 {
		return nil, errors.New("there is nothing to put in the zip")
	}
	return p, nil
}

// WriteZip writes the plan's files to w as a zip. It has no .romance folder: a
// manifest would claim files that the user may have chosen not to extract, and
// a later export to the card could then delete them.
//
// It stops at the first file that fails, leaving the zip unfinished, so that an
// incomplete one can't pass for a good one.
func (p *Plan) WriteZip(ctx context.Context, w io.Writer, h jobs.Handle) error {
	const mb = 1 << 20
	var done int64
	total, files := p.Bytes(), p.Of(Add)
	z := zip.NewWriter(w)
	for _, o := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		progress := func(n int64) {
			done += n
			h.Progress(int(done/mb), int(max(total/mb, 1)), path.Base(o.Dest))
		}
		progress(0)
		err := o.copyTo(ctx, func(t time.Time) (io.Writer, error) {
			// ROMs and pictures hardly compress, so don't spend time on it.
			f := &zip.FileHeader{Name: o.Dest, Method: zip.Store, Modified: t}
			f.SetMode(0o644)
			return z.CreateHeader(f)
		}, progress)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("the download was stopped, because %s failed: %w", o.Dest, unwrapPath(err))
		}
	}
	if err := z.Close(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	left := p.Of(Conflict)
	for _, o := range left {
		h.Problem("%s: %s", o.Dest, o.Reason)
	}
	h.Message(fmt.Sprintf("%d files in the zip, %d left out", len(files), len(left)))
	return nil
}
