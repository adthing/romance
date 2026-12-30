// Package jobs runs background work and reports its progress.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"
)

const (
	Running  = "running"
	Done     = "done"
	Failed   = "failed"
	Canceled = "stopped"
)

// Status is a snapshot of a job.
type Status struct {
	ID, Key, Title string
	State          string
	Done, Total    int
	Current        string
	Message        string
	Problems       []string
	Review         int // games with new choices to look at
	Started, Ended time.Time
}

func (s Status) Percent() int {
	if s.State == Done {
		return 100
	}
	if s.Total == 0 {
		return 0
	}
	return s.Done * 100 / s.Total
}

func (s Status) Active() bool { return s.State == Running }

type job struct {
	Status
	cancel context.CancelFunc
}

// Handle lets the running function report progress.
type Handle struct {
	m *Manager
	j *job
}

func (h Handle) Progress(done, total int, current string) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	h.j.Done, h.j.Total, h.j.Current = done, total, current
}

func (h Handle) Problem(format string, a ...any) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	if len(h.j.Problems) < 200 {
		h.j.Problems = append(h.j.Problems, fmt.Sprintf(format, a...))
	}
}

func (h Handle) Message(s string) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	h.j.Message = s
}

// Review says how many games got new choices that weren't picked for the user.
func (h Handle) Review(n int) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	h.j.Review = n
}

type Manager struct {
	mu   sync.Mutex
	list []*job
	n    int
	wg   sync.WaitGroup
	base context.Context
	stop context.CancelFunc
}

func New() *Manager {
	ctx, stop := context.WithCancel(context.Background())
	return &Manager{base: ctx, stop: stop}
}

var ErrBusy = errors.New("this is already running")

// Start runs fn in the background. Only one job per key runs at a time.
func (m *Manager) Start(key, title string, fn func(context.Context, Handle) error) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.base.Err() != nil {
		return "", errors.New("romance is shutting down")
	}
	for _, j := range m.list {
		if j.Key == key && j.State == Running {
			return j.ID, ErrBusy
		}
	}
	m.n++
	ctx, cancel := context.WithCancel(m.base)
	j := &job{Status{ID: fmt.Sprint(m.n), Key: key, Title: title, State: Running, Started: time.Now()}, cancel}
	m.list = append([]*job{j}, m.list...)
	for len(m.list) > 30 && m.list[len(m.list)-1].State != Running {
		m.list = m.list[:len(m.list)-1]
	}
	m.wg.Go(func() {
		defer cancel()
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("job %q crashed: %v", title, r)
					err = errors.New("internal error, see the server log")
				}
			}()
			return fn(ctx, Handle{m, j})
		}()
		m.mu.Lock()
		defer m.mu.Unlock()
		j.Ended, j.Current = time.Now(), ""
		switch {
		case err == nil:
			j.State = Done
		case errors.Is(err, context.Canceled):
			j.State = Canceled
		default:
			j.State, j.Message = Failed, err.Error()
		}
	})
	return j.ID, nil
}

// ErrActive means something is running that must finish first.
var ErrActive = errors.New("romance is busy. Wait until it finishes, or stop it in Activity, then try again")

// Exclusive runs fn while no job is running, and keeps new ones from starting
// until it returns. fn must be quick and must not use the Manager.
func (m *Manager) Exclusive(fn func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.list {
		if j.State == Running {
			return ErrActive
		}
	}
	return fn()
}

func (m *Manager) snapshot(j *job) Status {
	s := j.Status
	s.Problems = append([]string(nil), s.Problems...)
	return s
}

func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, len(m.list))
	for i, j := range m.list {
		out[i] = m.snapshot(j)
	}
	return out
}

// Active lists the jobs that are still running.
func (m *Manager) Active() []Status {
	return slices.DeleteFunc(m.List(), func(s Status) bool { return !s.Active() })
}

// ActiveTitles names the jobs that quitting would stop.
func (m *Manager) ActiveTitles() (titles []string) {
	for _, s := range m.Active() {
		titles = append(titles, s.Title)
	}
	return titles
}

func (m *Manager) Get(id string) (Status, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.list {
		if j.ID == id {
			return m.snapshot(j), true
		}
	}
	return Status{}, false
}

func (m *Manager) Cancel(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.list {
		if j.ID == id {
			j.cancel()
		}
	}
}

// Stopping reports whether Shutdown was called.
func (m *Manager) Stopping() bool { return m.base.Err() != nil }

// Shutdown stops every job and waits for them to finish cleanly.
func (m *Manager) Shutdown() {
	m.stop()
	m.wg.Wait()
}
