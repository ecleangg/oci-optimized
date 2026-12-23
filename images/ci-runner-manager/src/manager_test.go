package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"
)

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time          { return c.t }
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func testConfig() *Config {
	c := &Config{
		Sizes:    testSizes,
		Backends: map[string]BackendConfig{"linux": {Type: "lxc", MaxTotal: 6}, "windows": {Type: "windows", MaxTotal: 2}},
		Pools: []PoolConfig{
			{Name: "linux-small", Backend: "linux", Size: "small", Labels: []string{"eclean", "small"}, MaxRunners: 6},
			{Name: "linux-large", Backend: "linux", Size: "large", Labels: []string{"eclean", "large"}, MaxRunners: 2},
		},
	}
	c.defaults()
	return c
}

type rig struct {
	m  *Manager
	gh *fakeGitHub
	be *memBackend
	ck *testClock
}

func newRig(t *testing.T, mutate func(*Config)) *rig {
	t.Helper()
	cfg := testConfig()
	if mutate != nil {
		mutate(cfg)
	}
	ck := &testClock{t: time.Unix(1_800_000_000, 0)}
	gh := &fakeGitHub{}
	be := newMemBackend(ck.now)
	m := NewManager(cfg, gh, map[string]Backend{"linux": be, "windows": newMemBackend(ck.now)}, NewMetrics(), quietLog())
	m.now = ck.now
	for i, p := range cfg.Pools {
		m.setScaleSet(p.Name, 100+i)
	}
	return &rig{m, gh, be, ck}
}

func (r *rig) names(t *testing.T) []string {
	t.Helper()
	var out []string
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for n := range r.m.runners {
		out = append(out, n)
	}
	return out
}

func TestScalesToAssignedJobsWithinPoolCap(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-large", 5)
	r.m.Tick(ctx)
	if got := r.be.count(); got != 2 {
		t.Fatalf("large pool (cap 2) has %d runners for 5 jobs", got)
	}
	r.m.setAssigned("linux-small", 3)
	r.m.Tick(ctx)
	if got := r.be.count(); got != 5 {
		t.Fatalf("runners = %d, want 2 large + 3 small", got)
	}
	r.m.Tick(ctx) // nothing changed: nothing more is made
	if got := r.be.count(); got != 5 {
		t.Fatalf("a quiet tick changed the count to %d", got)
	}
	s := r.m.Snapshot()
	if s.Runners["linux-small"] != 3 || s.Runners["linux-large"] != 2 || s.Assigned["linux-small"] != 3 {
		t.Errorf("snapshot = %+v", s)
	}
}

func TestBackendCapIsSharedAndQueuesTheRest(t *testing.T) {
	r := newRig(t, func(c *Config) {
		c.Backends["linux"] = BackendConfig{Type: "lxc", MaxTotal: 6}
		c.Pools[0].MaxRunners = 6
		c.Pools[1].MaxRunners = 6
	})
	ctx := context.Background()
	r.m.setAssigned("linux-small", 6)
	r.m.setAssigned("linux-large", 6)
	r.m.Tick(ctx)
	if got := r.be.count(); got != 6 {
		t.Fatalf("12 jobs with a cap of 6 made %d guests", got)
	}
	// A finished job frees one guest, and the next tick uses the slot.
	var done string
	for _, n := range r.names(t) {
		done = n
	}
	r.m.jobStarted(done)
	r.m.jobCompleted(done)
	r.m.Tick(ctx)
	if got := r.be.count(); got != 6 {
		t.Fatalf("after one job ended there are %d guests, want 6 again", got)
	}
	if len(r.be.reaped) != 1 {
		t.Errorf("reaped = %v", r.be.reaped)
	}
	// Completed jobs are the normal end, not a reaped-stuck event.
	if r.m.metrics.reapedTotal["idle"]+r.m.metrics.reapedTotal["lifetime"]+r.m.metrics.reapedTotal["orphan"] != 0 {
		t.Errorf("a finished job counted as reaped: %v", r.m.metrics.reapedTotal)
	}
}

func TestSharedCapIsFairBetweenPools(t *testing.T) {
	r := newRig(t, func(c *Config) {
		c.Backends["linux"] = BackendConfig{Type: "lxc", MaxTotal: 4}
		c.Pools[0].MaxRunners = 4
		c.Pools[1].MaxRunners = 4
	})
	for range 8 { // 8 ticks: each starts on another pool
		r.m.setAssigned("linux-small", 4)
		r.m.setAssigned("linux-large", 4)
		r.m.Tick(context.Background())
		for _, n := range r.names(t) {
			r.m.jobCompleted(n)
		}
		r.m.Tick(context.Background())
	}
	small, large := 0, 0
	for _, n := range r.gh.jits {
		if strings.HasPrefix(n, "linux-small-") {
			small++
		} else {
			large++
		}
	}
	if small == 0 || large == 0 {
		t.Errorf("one pool starved: small %d, large %d", small, large)
	}
}

func TestCreateFailureRemovesRegistrationAndRetries(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.be.createErr = errors.New("proxmox is down")
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(ctx)
	if got := len(r.names(t)); got != 0 {
		t.Fatalf("a failed create left a record: %v", r.names(t))
	}
	if got := r.gh.removedNames(); len(got) != 1 || !strings.HasPrefix(got[0], "linux-small-") {
		t.Errorf("registration not removed: %v", got)
	}
	if r.m.metrics.createFailures["linux-small"] != 1 {
		t.Errorf("create failures = %v", r.m.metrics.createFailures)
	}
	r.be.createErr = nil
	r.m.Tick(ctx) // the demand is still there: the next tick tries again
	if r.be.count() != 1 {
		t.Errorf("no retry: %d guests", r.be.count())
	}
}

func TestNoLaneIsNotACreateFailure(t *testing.T) {
	r := newRig(t, nil)
	r.be.createErr = fmt.Errorf("create: %w", errNoLane)
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(context.Background())
	if got := len(r.names(t)); got != 0 {
		t.Errorf("a waiting create left a record: %v", r.names(t))
	}
	if got := r.gh.removedNames(); len(got) != 1 {
		t.Errorf("registration not removed: %v", got)
	}
	if r.m.metrics.createFailures["linux-small"] != 0 {
		t.Errorf("capacity wait counted as a failure: %v", r.m.metrics.createFailures)
	}
}

func TestJITFailure(t *testing.T) {
	r := newRig(t, nil)
	r.gh.jitFail = errors.New("401")
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(context.Background())
	if r.be.count() != 0 || r.m.metrics.createFailures["linux-small"] != 1 {
		t.Errorf("guests %d, failures %v", r.be.count(), r.m.metrics.createFailures)
	}
}

func TestReapsRunnerThatNeverGotAJob(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-small", 2)
	r.m.Tick(ctx)
	names := r.names(t)
	r.m.jobStarted(names[0]) // one takes its job, the other never does
	r.ck.advance(9 * time.Minute)
	r.m.Tick(ctx)
	if r.be.count() != 2 {
		t.Fatal("reaped before the idle timeout")
	}
	r.ck.advance(2 * time.Minute)
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(ctx)
	if r.be.count() != 1 {
		t.Fatalf("guests = %d, want the busy one only", r.be.count())
	}
	if r.m.metrics.reapedTotal["idle"] != 1 {
		t.Errorf("reaped = %v", r.m.metrics.reapedTotal)
	}
	if len(r.gh.removedNames()) != 1 {
		t.Errorf("registration of the stuck runner not removed: %v", r.gh.removedNames())
	}
}

func TestKeepsAnIdleLookingRunnerThatHasAJob(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(ctx)
	name := r.names(t)[0]
	// It took a job just before the idle timeout, and the message about it has not come yet.
	r.gh.busy = map[string]bool{name: true}
	r.ck.advance(11 * time.Minute)
	r.m.Tick(ctx)
	if r.be.count() != 1 || r.m.metrics.reapedTotal["idle"] != 0 {
		t.Fatalf("a busy runner's guest was reaped: %d left, %v", r.be.count(), r.m.metrics.reapedTotal)
	}
	r.m.jobCompleted(name)
	r.m.setAssigned("linux-small", 0)
	r.m.Tick(ctx)
	if r.be.count() != 0 {
		t.Error("the finished job's guest stayed")
	}
}

func TestTakesBackAnOrphanThatHasAJob(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.Tick(ctx) // first pass: adoption is over for the backend
	const name = "linux-small-aaaaaaaa"
	r.be.items["7"] = Instance{ID: "7", Name: name, Created: r.ck.now().Add(-time.Hour)}
	r.gh.busy = map[string]bool{name: true}
	r.m.Tick(ctx)
	if r.be.count() != 1 || r.m.Snapshot().Runners["linux-small"] != 1 {
		t.Fatalf("a busy orphan was not taken back: %d guests, %+v", r.be.count(), r.m.Snapshot())
	}
	r.m.jobCompleted(name)
	r.m.Tick(ctx)
	if r.be.count() != 0 {
		t.Error("the finished job's guest stayed")
	}
}

func TestGuestCreatedDuringTheListingIsKept(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-small", 1)
	r.m.reconcile(ctx)
	// The list is taken without the guest, and the create ends before the pass reads it.
	r.m.creating.Wait()
	name := r.names(t)[0]
	in := r.be.items["1"]
	id := r.m.runners[name].id
	delete(r.be.items, "1")
	r.m.runners[name].id = ""
	r.be.listed = func() {
		r.be.items["1"] = in
		r.m.mu.Lock()
		r.m.runners[name].id = id
		r.m.mu.Unlock()
		r.be.listed = nil
	}
	r.m.Tick(ctx)
	if got := r.names(t); len(got) != 1 || got[0] != name {
		t.Errorf("runners = %v, want %s: its guest was only missing from an older list", got, name)
	}
}

func TestReapsRunnerPastMaxLifetime(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(ctx)
	r.m.jobStarted(r.names(t)[0])
	r.ck.advance(5*time.Hour + 59*time.Minute)
	r.m.Tick(ctx)
	if r.be.count() != 1 {
		t.Fatal("a job under the limit was reaped")
	}
	r.ck.advance(2 * time.Minute)
	r.m.setAssigned("linux-small", 0)
	r.m.Tick(ctx)
	if r.be.count() != 0 || r.m.metrics.reapedTotal["lifetime"] != 1 {
		t.Errorf("guests %d, reaped %v", r.be.count(), r.m.metrics.reapedTotal)
	}
}

func TestReapsOrphansButNotYoungOnes(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.Tick(ctx) // first pass: adoption is over for the backend
	r.be.items["9"] = Instance{ID: "9", Name: "", Created: r.ck.now()}
	r.be.items["10"] = Instance{ID: "10", Name: "stray", Created: r.ck.now().Add(-time.Hour)}
	r.m.Tick(ctx)
	if _, ok := r.be.items["9"]; !ok {
		t.Error("a guest from this minute was reaped (a create may be in flight)")
	}
	if _, ok := r.be.items["10"]; ok {
		t.Error("an hour-old orphan was kept")
	}
	if r.m.metrics.reapedTotal["orphan"] != 1 {
		t.Errorf("reaped = %v", r.m.metrics.reapedTotal)
	}
}

func TestAdoptsRunningGuestsAtStartup(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	// A restart: two guests from before, one of them an hour old and busy with a job.
	r.be.items["1"] = Instance{ID: "1", Name: "linux-small-aaaaaaaa", Created: r.ck.now().Add(-time.Hour)}
	r.be.items["2"] = Instance{ID: "2", Name: "linux-large-bbbbbbbb", Created: r.ck.now().Add(-time.Hour)}
	r.m.Tick(ctx)
	if r.be.count() != 2 {
		t.Fatalf("a running job's guest was reaped at startup: %d left", r.be.count())
	}
	s := r.m.Snapshot()
	if s.Runners["linux-small"] != 1 || s.Runners["linux-large"] != 1 {
		t.Errorf("adopted runners not counted: %+v", s)
	}
	// Its job ends: the guest goes.
	r.m.jobCompleted("linux-small-aaaaaaaa")
	r.m.Tick(ctx)
	if _, ok := r.be.items["1"]; ok || r.be.count() != 1 {
		t.Errorf("the finished job's guest stayed: %v", r.be.items)
	}
}

func TestDropsRunnerWhoseGuestVanished(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(ctx)
	r.be.items = map[string]Instance{} // destroyed by hand
	r.m.setAssigned("linux-small", 0)
	r.m.Tick(ctx)
	if len(r.names(t)) != 0 {
		t.Errorf("the record stayed: %v", r.names(t))
	}
}

func TestFailedListOrReapIsRetried(t *testing.T) {
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(ctx)
	n := r.names(t)[0]
	r.m.jobCompleted(n)
	r.m.setAssigned("linux-small", 0)
	r.be.listErr = errors.New("api down")
	r.m.Tick(ctx)
	if r.be.count() != 1 {
		t.Fatal("reaped without listing")
	}
	r.be.listErr, r.be.reapErr = nil, errors.New("busy")
	r.m.Tick(ctx)
	if r.be.count() != 1 || len(r.names(t)) != 1 {
		t.Fatal("a failed reap dropped the record")
	}
	r.be.reapErr = nil
	r.m.Tick(ctx)
	if r.be.count() != 0 || len(r.names(t)) != 0 {
		t.Errorf("never reaped: %d guests", r.be.count())
	}
}

// lxcRig is a manager over the real LXC backend and the fake Proxmox API.
func lxcRig(t *testing.T) (*Manager, *fakePVE, *testClock) {
	t.Helper()
	f := newFakePVE(t)
	ck := &testClock{t: time.Unix(1_800_000_000, 0)}
	be := NewLXCBackend(testPX(f), testLXCConfig(), testSizes, NewMailbox(time.Minute))
	m := NewManager(testConfig(), &fakeGitHub{}, map[string]Backend{"linux": be, "windows": newMemBackend(time.Now)}, NewMetrics(), quietLog())
	m.now = ck.now
	m.setScaleSet("linux-small", 100)
	return m, f, ck
}

func TestIdleReapWithDestroyWarningsCountsOnce(t *testing.T) {
	m, f, ck := lxcRig(t)
	ctx := context.Background()
	m.setAssigned("linux-small", 1)
	m.Tick(ctx)
	f.destroyWarns = true // the destroy task ends "WARNINGS: 1" but the guest is gone
	ck.advance(11 * time.Minute)
	m.setAssigned("linux-small", 0)
	m.Tick(ctx)
	m.Tick(ctx)
	if n := f.count("DELETE"); n != 1 {
		t.Errorf("%d destroys, want 1", n)
	}
	if got := m.metrics.reapedTotal["idle"]; got != 1 {
		t.Errorf("idle reaps = %d, want 1", got)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.runners) != 0 || len(f.ids()) != 0 {
		t.Errorf("runners %v, guests %v", m.runners, f.ids())
	}
}

func TestReapOfReusedIDIsNotRetriedAndLeavesTheNewGuest(t *testing.T) {
	m, f, ck := lxcRig(t)
	ctx := context.Background()
	m.setAssigned("linux-small", 1)
	m.Tick(ctx)
	ck.advance(11 * time.Minute)
	// Our guest vanishes and a later job's takes its vmid.
	f.mu.Lock()
	f.cts[60000].cfg["hostname"] = "linux-small-a452f2f0"
	f.cts[60000].cfg["description"] = fmt.Sprintf("%s created=%d runner=linux-small-a452f2f0 size=small", descPrefix, ck.now().Unix())
	f.mu.Unlock()
	m.setAssigned("linux-small", 0)
	m.Tick(ctx)
	m.Tick(ctx)
	if f.count("DELETE") != 0 || f.count("POST /lxc/60000/status/stop") != 0 {
		t.Error("the new guest was touched")
	}
	if got := m.metrics.reapedTotal["idle"]; got != 1 {
		t.Errorf("idle reaps = %d, want 1", got)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.runners) != 0 || f.cts[60000] == nil {
		t.Errorf("runners %v, guest %v", m.runners, f.cts[60000])
	}
}

type fakeSession struct{ acquired []int64 }

func (s *fakeSession) AcquireJobs(_ context.Context, ids []int64) ([]int64, error) {
	s.acquired = append(s.acquired, ids...)
	return ids, nil
}

func TestPoolScalerHandlesMessages(t *testing.T) {
	r := newRig(t, nil)
	r.m.Tick(context.Background())
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(context.Background())
	name := r.names(t)[0]
	sess := &fakeSession{}
	sc := &poolScaler{m: r.m, pool: "linux-small", sess: sess}
	var msg scaleset.RunnerScaleSetMessage
	msg.JobAvailableMessages = []*scaleset.JobAvailable{{JobMessageBase: scaleset.JobMessageBase{RunnerRequestID: 42}}}
	msg.JobStartedMessages = []*scaleset.JobStarted{{RunnerName: name}}
	msg.Statistics = &scaleset.RunnerScaleSetStatistic{TotalAssignedJobs: 3}
	if err := sc.Scale(context.Background(), &msg); err != nil {
		t.Fatal(err)
	}
	if len(sess.acquired) != 1 || sess.acquired[0] != 42 {
		t.Errorf("acquired = %v", sess.acquired)
	}
	if !r.m.runners[name].started || r.m.pools["linux-small"].assigned != 3 {
		t.Error("started or assigned not recorded")
	}
	msg = scaleset.RunnerScaleSetMessage{JobCompletedMessages: []*scaleset.JobCompleted{{RunnerName: name}, {RunnerName: "someone-else"}}}
	if err := sc.Scale(context.Background(), &msg); err != nil {
		t.Fatal(err)
	}
	if !r.m.runners[name].done {
		t.Error("completion not recorded")
	}
	if err := sc.Scale(context.Background(), nil); err != nil {
		t.Errorf("nil message: %v", err)
	}
}

func TestMetricsOutput(t *testing.T) {
	r := newRig(t, nil)
	r.m.metrics.reaped("idle")
	r.m.metrics.createFailed("linux-small")
	r.m.setAssigned("linux-large", 4)
	rec := httptest.NewRecorder()
	r.m.metrics.Handler(r.m.Snapshot).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`ci_runner_manager_assigned_jobs{pool="linux-large"} 4`,
		`ci_runner_manager_runners{pool="linux-small"} 0`,
		`ci_runner_manager_reaped_total{reason="idle"} 1`,
		`ci_runner_manager_create_failures_total{pool="linux-small"} 1`,
		"# TYPE ci_runner_manager_reaped_total counter",
		"# TYPE ci_runner_manager_runners gauge",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q:\n%s", want, body)
		}
	}
	rec = httptest.NewRecorder()
	r.m.metrics.Handler(r.m.Snapshot).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != 200 {
		t.Errorf("healthz = %d", rec.Code)
	}
}

func writeConfig(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const goodConfig = `{
 "github": {"org_url": "https://github.com/ecleangg", "app_client_id": "1", "app_installation_id": 2, "app_key_file": "/k"},
 "proxmox": {"url": "https://h:8006", "node": "n", "token_file": "/t"},
 "lxc": {"template_tag": "ci-current", "pool": "ci-jobs", "vmid_start": 60000, "vmid_end": 60999, "bridge": "ci",
   "ipv4_base": "10.103.100.0", "ipv4_prefix": 16, "gateway4": "10.103.0.1",
   "ipv6_base": "fdec:1e:ca:103:100::", "ipv6_prefix": 64, "gateway6": "fdec:1e:ca:103::1", "cpuunits": 50},
 "sizes": {"small": {"cores": 4, "memory_mib": 8192}},
 "backends": {"linux": {"type": "lxc", "max_total": 6}},
 "pools": [{"name": "linux-small", "backend": "linux", "size": "small", "labels": ["self-hosted", "linux", "small"], "max_runners": 6}]
}`

func TestConfigValidation(t *testing.T) {
	if _, err := LoadConfig(writeConfig(t, goodConfig)); err != nil {
		t.Fatalf("good config: %v", err)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"deploy label":     {`"small"], "max_runners"`, `"Deploy"], "max_runners"`, "deploy label"},
		"deploy pool name": {`"name": "linux-small"`, `"name": "deploy"`, "deploy label"},
		"unknown backend":  {`"backend": "linux"`, `"backend": "mac"`, "unknown backend"},
		"unknown size":     {`"size": "small", "labels"`, `"size": "huge", "labels"`, "unknown size"},
		"no cap":           {`"max_runners": 6`, `"max_runners": 0`, "max_runners"},
		"typo":             {`"max_total"`, `"max_totl"`, "unknown field"},
		"no labels":        {`"labels": ["self-hosted", "linux", "small"]`, `"labels": []`, "labels are required"},
		"windows unset":    {`"linux": {"type": "lxc"`, `"windows": {"type": "windows"`, "windows: pool"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := LoadConfig(writeConfig(t, strings.Replace(goodConfig, tc.from, tc.to, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want one with %q", err, tc.want)
			}
		})
	}
}

func TestShippedConfigIsValid(t *testing.T) {
	c, err := LoadConfig("testdata/config.json")
	if err != nil {
		t.Fatal(err)
	}
	linux := 0
	for _, p := range c.Pools {
		if c.Backends[p.Backend].Type == "lxc" {
			linux += p.MaxRunners
		}
	}
	if c.Backends["linux"].MaxTotal != 6 || linux < 6 {
		t.Errorf("Linux cap = %d (plan D21: 6), pool caps sum to %d", c.Backends["linux"].MaxTotal, linux)
	}
	if c.Backends["windows"].MaxTotal != 2 || c.Windows.SpareSize == "" || len(c.Windows.LaneHolders) != 3 {
		t.Errorf("Windows cap = %d (plan D21: 2), spare %q, lanes %v", c.Backends["windows"].MaxTotal, c.Windows.SpareSize, c.Windows.LaneHolders)
	}
	if c.Sizes["small"].MemoryMiB != 8192 || c.Sizes["large"].MemoryMiB != 24576 {
		t.Errorf("sizes = %+v (plan §3.13: 8 GiB and 24 GiB)", c.Sizes)
	}
}

func TestListFailingOnceIsRetriedWithinThePass(t *testing.T) {
	old := listRetryWait
	listRetryWait = 0
	t.Cleanup(func() { listRetryWait = old })
	r := newRig(t, nil)
	ctx := context.Background()
	r.m.setAssigned("linux-small", 1)
	r.m.Tick(ctx)
	n := r.names(t)[0]
	r.m.jobCompleted(n)
	r.m.setAssigned("linux-small", 0)
	r.be.listFailures = 1
	r.m.Tick(ctx)
	if r.be.count() != 0 {
		t.Fatal("a list that failed once was not retried in the same pass")
	}
}
