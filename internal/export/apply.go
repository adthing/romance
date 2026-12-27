package export

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"romance/internal/artwork"
	"romance/internal/jobs"
	"romance/internal/store"
)

// ErrChanged means the plan the user approved is no longer accurate.
var ErrChanged = errors.New("something changed since the preview; check the new preview and try again")

// Apply carries out a plan. token must come from the plan the user approved.
func (e *Exporter) Apply(ctx context.Context, d *store.Device, token string, h jobs.Handle) (err error) {
	if d.Zip { // switched from a card since the preview
		return ErrChanged
	}
	h.Progress(0, 0, "Checking the card")
	c, p, m, err := e.plan(d)
	if err != nil {
		return err
	}
	defer c.Close()
	if p.Token != token {
		return ErrChanged
	}
	if !p.Fits() {
		return errors.New("not enough space on the card")
	}
	// Leftovers from an interrupted export.
	if err := c.root.RemoveAll(tmpDir); err != nil {
		return fmt.Errorf("can't write to the card: %w", unwrapPath(err))
	}
	if err := c.root.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("can't write to the card: %w", unwrapPath(err))
	}
	// The manifest must describe the card even if the export is interrupted.
	defer func() {
		c.root.RemoveAll(tmpDir)
		if werr := c.writeJSON(manifestFile, m); werr != nil && err == nil {
			err = fmt.Errorf("can't save the list of exported files: %w", unwrapPath(werr))
		}
		c.root.Remove(tmpDir)
	}()
	saved := time.Now()

	var total, done int64
	for _, o := range p.Ops {
		if o.Action == Add || o.Action == Update {
			total += o.Size
		}
	}
	const mb = 1 << 20
	progress := func(cur string) { h.Progress(int(done/mb), int(max(total/mb, 1)), cur) }
	copied, removed, failed := 0, 0, 0

	// Forget files that were deleted on the card by someone else, unless the
	// frontend wants them left that way.
	for k, w := range m.Files {
		if _, leave := p.leave[k]; leave {
			continue
		}
		if _, fi := c.resolve(w.Path); fi == nil {
			delete(m.Files, k)
		}
	}
	for _, o := range p.Of(Remove) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		progress("Removing " + path.Base(o.Dest))
		// Look again: the card may have been used since the plan was made.
		fi, err := c.root.Stat(o.existing)
		if err == nil && !m.Files[key(o.Dest)].untouched(fi) {
			h.Problem("%s changed on the card, so it was kept", o.Dest)
			continue
		}
		if err == nil {
			err = c.root.Remove(o.existing)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			h.Problem("%s: %v", o.Dest, unwrapPath(err))
			failed++
			continue
		}
		delete(m.Files, key(o.Dest))
		removed++
	}
	c.prune(m)

	for _, o := range p.Ops {
		if o.Action != Add && o.Action != Update {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		progress(path.Base(o.Dest))
		w, err := c.put(ctx, m, o, func(n int64) { done += n; progress(path.Base(o.Dest)) })
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			h.Problem("%s: %v", o.Dest, unwrapPath(err))
			if failed++; failed >= 20 {
				return errors.New("too many files failed; is the card full, locked or removed?")
			}
			continue
		}
		copied++
		if o.gamelist != nil {
			sys := path.Base(path.Dir(o.Dest)) + "/"
			for k, v := range p.gamelist {
				if strings.HasPrefix(k, sys) {
					m.Gamelist[k] = v
				}
			}
		} else {
			m.Files[key(o.Dest)] = w
		}
		if time.Since(saved) > 15*time.Second {
			if err := c.writeJSON(manifestFile, m); err != nil {
				return fmt.Errorf("can't write to the card: %w", unwrapPath(err))
			}
			saved = time.Now()
		}
	}
	for _, o := range p.Of(Conflict) {
		h.Problem("%s: %s", o.Dest, o.Reason)
	}
	h.Message(fmt.Sprintf("%d files copied, %d removed, %d left alone, %d failed", copied, removed, len(p.Of(Conflict)), failed))
	if failed > 0 {
		return fmt.Errorf("%d files failed", failed)
	}
	return nil
}

// put writes one file through a temporary name, so that an interrupted copy
// never looks like a finished one.
func (c *card) put(ctx context.Context, m *manifest, o Op, progress func(int64)) (written, error) {
	w := written{Path: o.existing, Src: o.stamp}
	if err := c.mkdirs(m, path.Dir(o.existing)); err != nil {
		return w, err
	}
	tmp := tmpDir + "/" + store.NewID()
	var mtime time.Time
	err := func() error {
		var out *os.File
		defer func() {
			if out != nil {
				out.Close()
			}
		}()
		err := o.copyTo(ctx, func(t time.Time) (w io.Writer, err error) {
			mtime = t
			out, err = c.root.Create(tmp)
			return out, err
		}, progress)
		if err != nil {
			return err
		}
		return out.Sync()
	}()
	if err == nil {
		err = c.root.Chtimes(tmp, mtime, mtime.Truncate(2*time.Second))
	}
	var fi os.FileInfo
	if err == nil {
		fi, err = c.root.Stat(tmp)
	}
	if err == nil && o.Action == Add {
		// A file may have appeared since the plan was made.
		if _, serr := c.root.Lstat(o.existing); serr == nil {
			err = errors.New("a file appeared there during the export, so it was left alone")
		}
	}
	if err == nil {
		err = c.root.Rename(tmp, o.existing)
	}
	if err != nil {
		c.root.Remove(tmp)
		return w, err
	}
	w.Size, w.MTime = fi.Size(), fi.ModTime().UTC()
	return w, nil
}

// copyTo writes what o puts on the card, and is the same for a zip. It calls
// start with the file's time once its source has been opened.
func (o Op) copyTo(ctx context.Context, start func(time.Time) (io.Writer, error), progress func(int64)) error {
	if o.gamelist != nil || o.art {
		b := o.gamelist
		if o.art {
			var err error
			if b, err = os.ReadFile(o.src); err != nil {
				return err
			}
			if o.png {
				if b, err = artwork.PNG(b, o.width); err != nil {
					return err
				}
			}
		}
		out, err := start(time.Now())
		if err != nil {
			return err
		}
		_, err = out.Write(b)
		progress(o.Size)
		return err
	}
	in, err := os.Open(o.src)
	if err != nil {
		return err
	}
	defer in.Close()
	mtime := time.Now()
	if fi, err := in.Stat(); err == nil && fi.ModTime().Year() >= 1980 { // FAT and zip can't store earlier dates
		mtime = fi.ModTime()
	}
	out, err := start(mtime)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, &reader{ctx, in, progress})
	if err == nil && n != o.Size {
		err = errors.New("the file changed while it was being copied")
	}
	return err
}

type reader struct {
	ctx      context.Context
	r        io.Reader
	progress func(int64)
}

func (r *reader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(b)
	r.progress(int64(n))
	return n, err
}

// mkdirs creates folders and remembers which ones are romance's.
func (c *card) mkdirs(m *manifest, dir string) error {
	cur := ""
	for part := range strings.SplitSeq(dir, "/") {
		cur = path.Join(cur, part)
		err := c.root.Mkdir(cur, 0o755)
		if err == nil {
			m.Dirs[cur] = true
		} else if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return nil
}

// prune removes folders romance created that are now empty.
func (c *card) prune(m *manifest) {
	dirs := slices.Collect(mapKeys(m.Dirs))
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	for _, d := range dirs {
		// Removing a folder that isn't empty fails, which is what we want.
		if fi, err := c.root.Lstat(d); err != nil || fi.IsDir() && c.root.Remove(d) == nil {
			delete(m.Dirs, d)
		}
	}
}
