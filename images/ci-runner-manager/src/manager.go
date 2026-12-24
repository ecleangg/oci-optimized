package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// GitHub is what the manager needs from GitHub; the scale set client implements it (github.go), the tests fake it.
type GitHub interface {
	// GenerateJIT registers a one-job ephemeral runner called runnerName in the pool's scale set.
	GenerateJIT(ctx context.Context, scaleSetID int, runnerName string) (string, error)
	// RemoveRunner deletes a runner's registration by name; a runner GitHub does not know is not an error. GitHub
	// refuses while the runner has a job ("job still running").
	RemoveRunner(ctx context.Context, runnerName string) error
}

type runner struct {
	name    string
	pool    string // "" when adopted and its pool is unknown
	backend string
	id      string // "" while being created
	created time.Time
	started bool // GitHub has given it a job
	done    bool // its job is over: reap it
	adopted bool // found at startup, not made by this process
}

type poolState struct {
	cfg        PoolConfig
	scaleSetID int
	assigned   int
}

// Manager keeps each pool's runners at what GitHub reports it needs (the scale set's assigned jobs), within the pool
// cap and the backend's total cap, and reaps what is stuck or orphaned. All backend work starts in run's one
// goroutine (creates run in parallel beside it); the listeners only record state and kick it.
type Manager struct {
	cfg      *Config
	gh       GitHub
	backends map[string]Backend
	metrics  *Metrics
	log      *slog.Logger
	now      func() time.Time

	mu      sync.Mutex
	pools   map[string]*poolState
	order   []string
	runners map[string]*runner // by runner name
	rot     int
	adopted map[string]bool // backends whose guests were adopted at startup
	kick    chan struct{}

	creating sync.WaitGroup // creates in flight
}

func NewManager(cfg *Config, gh GitHub, backends map[string]Backend, m *Metrics, log *slog.Logger) *Manager {
	mg := &Manager{cfg: cfg, gh: gh, backends: backends, metrics: m, log: log, now: time.Now,
		pools: map[string]*poolState{}, runners: map[string]*runner{}, adopted: map[string]bool{}, kick: make(chan struct{}, 1)}
	for _, p := range cfg.Pools {
		mg.pools[p.Name] = &poolState{cfg: p}
		mg.order = append(mg.order, p.Name)
	}
	return mg
}

func (m *Manager) wake() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

func (m *Manager) setScaleSet(pool string, id int) {
	m.mu.Lock()
	m.pools[pool].scaleSetID = id
	m.mu.Unlock()
}

func (m *Manager) setAssigned(pool string, n int) {
	m.mu.Lock()
	m.pools[pool].assigned = n
	m.mu.Unlock()
	m.wake()
}

func (m *Manager) jobStarted(name string) {
	m.mu.Lock()
	if r := m.runners[name]; r != nil {
		r.started = true
	}
	m.mu.Unlock()
}

func (m *Manager) jobCompleted(name string) {
	m.mu.Lock()
	if r := m.runners[name]; r != nil {
		r.started, r.done = true, true
	}
	m.mu.Unlock()
	m.wake()
}

// Run drives the backends until ctx ends. Guests are left alone on exit: their jobs finish, and the next start
// adopts them. A pass doesn't wait for its creates (a Windows VM without a spare takes most of a minute): the next
// pass counts them as runners being created, so a slow create holds up no other pool.
func (m *Manager) Run(ctx context.Context) {
	defer m.creating.Wait()
	t := time.NewTicker(m.cfg.Reaper.Interval.D())
	defer t.Stop()
	for {
		m.pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.kick:
		}
	}
}

// Tick is one pass and the creates it started.
func (m *Manager) Tick(ctx context.Context) {
	m.pass(ctx)
	m.creating.Wait()
}

// pass reaps, then scales. Reaping first frees the capacity the scaling may use.
func (m *Manager) pass(ctx context.Context) {
	m.maintain(ctx)
	m.reconcile(ctx)
}

func newRunnerName(pool string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return pool + "-" + hex.EncodeToString(b)
}

// reconcile creates runners where a pool has fewer than the jobs assigned to it (up to its cap and its backend's).
func (m *Manager) reconcile(ctx context.Context) {
	type job struct {
		pool PoolConfig
		ssid int
		name string
	}
	var jobs []job
	m.mu.Lock()
	used := map[string]int{} // by backend, every guest still held, done or not
	perPool := map[string]int{}
	for _, r := range m.runners {
		used[r.backend]++
		if !r.done && r.pool != "" {
			perPool[r.pool]++
		}
	}
	// Rotate the start so a pool that comes first does not always win the shared cap.
	m.rot++
	for i := range m.order {
		p := m.pools[m.order[(i+m.rot)%len(m.order)]]
		if p.scaleSetID == 0 {
			continue
		}
		want := min(p.assigned, p.cfg.MaxRunners) - perPool[p.cfg.Name]
		room := m.cfg.Backends[p.cfg.Backend].MaxTotal - used[p.cfg.Backend]
		for ; want > 0 && room > 0; want, room = want-1, room-1 {
			name := newRunnerName(p.cfg.Name)
			m.runners[name] = &runner{name: name, pool: p.cfg.Name, backend: p.cfg.Backend, created: m.now()}
			used[p.cfg.Backend]++
			jobs = append(jobs, job{p.cfg, p.scaleSetID, name})
		}
	}
	m.mu.Unlock()

	for _, j := range jobs {
		m.creating.Add(1)
		go func() {
			defer m.creating.Done()
			if err := m.create(ctx, j.pool, j.ssid, j.name); err != nil {
				if errors.Is(err, errNoLane) {
					// Every lane is in a job: capacity, not a failure. The demand stays and the next pass retries.
					m.log.Info("no runner lane free, waiting", "pool", j.pool.Name, "runner", j.name)
				} else {
					m.log.Error("create runner failed", "pool", j.pool.Name, "runner", j.name, "error", err)
					m.metrics.createFailed(j.pool.Name)
				}
				m.mu.Lock()
				delete(m.runners, j.name)
				m.mu.Unlock()
				// The JIT registration may exist without a guest: drop it so it does not linger.
				if rerr := m.gh.RemoveRunner(context.WithoutCancel(ctx), j.name); rerr != nil {
					m.log.Warn("remove registration failed", "runner", j.name, "error", rerr)
				}
			}
		}()
	}
}

func (m *Manager) create(ctx context.Context, p PoolConfig, ssid int, name string) error {
	jit, err := m.gh.GenerateJIT(ctx, ssid, name)
	if err != nil {
		return fmt.Errorf("jit config: %w", err)
	}
	id, err := m.backends[p.Backend].Create(ctx, jit, p.Size)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.runners[name].id = id
	m.mu.Unlock()
	m.log.Info("runner created", "pool", p.Name, "runner", name, "id", id)
	return nil
}

// listRetryWait is the pause before a backend list that failed is tried once more.
var listRetryWait = 2 * time.Second

// maintain reaps finished, stuck and orphaned guests. A backend that can't be listed is skipped this pass.
func (m *Manager) maintain(ctx context.Context) {
	now := m.now()
	// Only a guest that was there before the listing began can be missing from it: one created meanwhile (a claimed
	// Windows spare takes a second) is not in the list yet, and dropping its runner would orphan a running job.
	settled := map[string]bool{}
	m.mu.Lock()
	for name, r := range m.runners {
		if r.id != "" {
			settled[name] = true
		}
	}
	m.mu.Unlock()
	listed := map[string]map[string]Instance{} // backend -> id -> instance
	for name, b := range m.backends {
		ins, err := b.List(ctx)
		if err != nil {
			// Proxmox answers 500 "failed to read from command socket" when a guest starts or stops during the
			// listing; a second look a moment later almost always works. Only a list that fails twice is an error.
			m.log.Warn("list failed, retrying", "backend", name, "error", err)
			select {
			case <-ctx.Done():
				continue
			case <-time.After(listRetryWait):
			}
			ins, err = b.List(ctx)
		}
		if err != nil {
			m.log.Error("list failed", "backend", name, "error", err)
			continue
		}
		listed[name] = map[string]Instance{}
		for _, in := range ins {
			listed[name][in.ID] = in
		}
	}

	type victim struct {
		r      runner
		reason string
	}
	var victims []victim
	m.mu.Lock()
	for backend, ins := range listed {
		known := map[string]bool{}
		for _, r := range m.runners {
			if r.backend == backend && r.id != "" {
				known[r.id] = true
			}
			if r.backend == backend && r.id == "" {
				known[r.name] = true // being created: its instance carries the name
			}
		}
		for id, in := range ins {
			if known[id] || (in.Name != "" && known[in.Name]) {
				continue
			}
			if pool := m.poolOf(in.Name); !m.adopted[backend] && pool != "" {
				m.runners[in.Name] = &runner{name: in.Name, pool: pool, backend: backend, id: id, created: in.Created, adopted: true}
				m.log.Info("runner adopted", "runner", in.Name, "id", id)
				continue
			}
			// Not ours to keep: a create that died half way, or something that never registered. Give a create in
			// flight (whose runner name could not be read back) the idle timeout before calling it an orphan.
			if in.Created.IsZero() || now.Sub(in.Created) > m.cfg.Reaper.IdleTimeout.D() {
				victims = append(victims, victim{runner{name: in.Name, backend: backend, id: id, created: in.Created}, "orphan"})
			}
		}
		for name, r := range m.runners {
			if r.backend != backend || !settled[name] {
				continue
			}
			if _, ok := ins[r.id]; !ok {
				m.log.Warn("runner's guest is gone", "runner", name, "id", r.id)
				delete(m.runners, name)
			}
		}
		m.adopted[backend] = true
	}
	for _, r := range m.runners {
		if r.id == "" || listed[r.backend] == nil {
			continue
		}
		age := now.Sub(r.created)
		switch {
		case r.done:
			victims = append(victims, victim{*r, "completed"})
		case age > m.cfg.Reaper.MaxLifetime.D():
			victims = append(victims, victim{*r, "lifetime"})
		case !r.started && !r.adopted && age > m.cfg.Reaper.IdleTimeout.D():
			victims = append(victims, victim{*r, "idle"})
		}
	}
	m.mu.Unlock()

	for _, v := range victims {
		// An idle runner or an orphan goes only once GitHub has let go of it: the message that a job started comes up
		// to a minute late, so it may be busy after all. Then it is a runner like any other, until its job ends or
		// the lifetime does. Any other error keeps the guest until the next pass.
		if v.reason == "idle" || (v.reason == "orphan" && v.r.name != "") {
			if err := m.gh.RemoveRunner(ctx, v.r.name); err != nil {
				m.log.Warn("not reaped: GitHub keeps the registration", "runner", v.r.name, "id", v.r.id, "reason", v.reason, "error", err)
				m.keep(v.r, err)
				continue
			}
		}
		err := m.backends[v.r.backend].Reap(ctx, v.r.id, v.r.name)
		if errors.Is(err, ErrGuestReplaced) {
			m.log.Warn("runner's guest id was reused, left alone", "runner", v.r.name, "id", v.r.id, "reason", v.reason, "error", err)
			err = nil
		}
		if err != nil {
			m.log.Error("reap failed", "runner", v.r.name, "id", v.r.id, "reason", v.reason, "error", err)
			continue
		}
		if v.reason != "completed" {
			m.metrics.reaped(v.reason)
			m.log.Warn("runner reaped", "runner", v.r.name, "id", v.r.id, "reason", v.reason)
			if v.reason == "lifetime" {
				if err := m.gh.RemoveRunner(ctx, v.r.name); err != nil {
					m.log.Warn("remove registration failed", "runner", v.r.name, "error", err)
				}
			}
		}
		m.mu.Lock()
		delete(m.runners, v.r.name)
		m.mu.Unlock()
	}
}

// keep records what a refused removal says of a runner: with a job running it is started, and an orphan is ours again.
func (m *Manager) keep(r runner, err error) {
	if !strings.Contains(err.Error(), "job still running") {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if have := m.runners[r.name]; have != nil {
		have.started = true
		return
	}
	if pool := m.poolOf(r.name); pool != "" {
		m.runners[r.name] = &runner{name: r.name, pool: pool, backend: r.backend, id: r.id, created: r.created, started: true, adopted: true}
	}
}

// poolOf finds the pool a runner name belongs to (names are <pool>-<8 hex>).
func (m *Manager) poolOf(name string) string {
	for _, p := range m.order {
		if strings.HasPrefix(name, p+"-") && len(name) == len(p)+9 {
			return p
		}
	}
	return ""
}

// Snapshot is what the metrics report.
type Snapshot struct {
	Runners  map[string]int // by pool, not done
	Assigned map[string]int
}

func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Snapshot{Runners: map[string]int{}, Assigned: map[string]int{}}
	for n, p := range m.pools {
		s.Assigned[n] = p.assigned
		s.Runners[n] = 0
	}
	for _, r := range m.runners {
		if !r.done && r.pool != "" {
			s.Runners[r.pool]++
		}
	}
	return s
}
