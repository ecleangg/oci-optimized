package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// Proxmox locks a template while it clones it: parallel creates must take turns on it, not fail "CT is locked (disk)".
func TestLXCParallelCreatesTakeTurnsOnTheTemplate(t *testing.T) {
	b, f, _ := newTestLXC(t)
	f.cloneBusy = 3
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Go(func() {
			if _, err := b.Create(context.Background(), jitFor("linux-small-0000000"+string(rune('0'+i))), "small"); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("Create: %v", err)
	}
	if got := f.ids(); len(got) != 8 {
		t.Errorf("guests = %v", got)
	}
}

func TestLXCCloneRetriesALockedTemplateOnce(t *testing.T) {
	b, f, _ := newTestLXC(t)
	f.extLocks = 1 // an operator's clone, say
	if _, err := b.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small"); err != nil {
		t.Fatalf("Create = %v", err)
	}
	if n := f.count("POST /lxc/9996/clone"); n != 2 {
		t.Errorf("%d clone requests, want 2", n)
	}

	b, f, _ = newTestLXC(t)
	f.extLocks = 5
	_, err := b.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small")
	if err == nil || !strings.Contains(err.Error(), "is locked") {
		t.Fatalf("Create = %v", err)
	}
	if n := f.count("POST /lxc/9996/clone"); n != 2 {
		t.Errorf("%d clone requests, want 2 (one retry)", n)
	}
}

// After a clone that failed, the pool's token reads the never-made vmid's config as a 403, not "does not exist": that
// is a guest outside the pool, gone as far as the manager is concerned, and nothing is destroyed.
func TestLXCFailedCloneCleansUpWithThePoolToken(t *testing.T) {
	b, f, mail := newTestLXC(t)
	f.poolToken = true
	f.fail["POST /clone"] = true
	_, err := b.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small")
	if err == nil || strings.Contains(err.Error(), "cleaning up") {
		t.Fatalf("Create = %v, want the clone's error alone", err)
	}
	if n := f.count("DELETE"); n != 0 {
		t.Errorf("%d destroys", n)
	}
	if code, _ := fetchJIT(mail, "10.103.100.1:1"); code != 404 {
		t.Error("the JIT config stayed in the mailbox")
	}
	// The other steps still clean up behind themselves with the pool's token.
	delete(f.fail, "POST /clone")
	f.fail["POST /status/start"] = true
	if _, err := b.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small"); err == nil || strings.Contains(err.Error(), "cleaning up") {
		t.Fatalf("Create = %v", err)
	}
	if got := f.ids(); len(got) != 0 {
		t.Errorf("guests left behind: %v", got)
	}
}

func TestLXCReapWithThePoolToken(t *testing.T) {
	b, f, _ := newTestLXC(t)
	f.poolToken = true
	ctx := context.Background()
	// Never made (or already destroyed): outside the pool, so gone.
	if err := b.Reap(ctx, "60005", "linux-small-0a1b2c3d"); err != nil {
		t.Errorf("Reap of a missing vmid = %v", err)
	}
	// A pool member whose config is refused is not taken for gone, and is left alone.
	if _, err := b.Create(ctx, jitFor("linux-small-0a1b2c3d"), "small"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.forbid[60000] = true
	f.mu.Unlock()
	if err := b.Reap(ctx, "60000", "linux-small-0a1b2c3d"); !isForbidden(err) {
		t.Errorf("Reap of a refused pool member = %v, want the 403", err)
	}
	if f.count("DELETE") != 0 || f.cts[60000] == nil {
		t.Error("the guest was destroyed")
	}
	// The name check of #57 still holds.
	f.mu.Lock()
	delete(f.forbid, 60000)
	f.mu.Unlock()
	if err := b.Reap(ctx, "60000", "linux-small-ffffffff"); !errors.Is(err, ErrGuestReplaced) {
		t.Errorf("Reap under another name = %v, want ErrGuestReplaced", err)
	}
	if err := b.Reap(ctx, "60000", "linux-small-0a1b2c3d"); err != nil {
		t.Fatal(err)
	}
	if len(f.ids()) != 0 {
		t.Error("the guest is still there")
	}
}

func TestWindowsParallelCreatesTakeTurnsOnTheTemplate(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	f.cloneBusy = 3
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for i := range 3 {
		wg.Go(func() {
			if _, err := b.Create(context.Background(), jitFor("windows-small-0000000"+string(rune('0'+i))), "small"); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("Create: %v", err)
	}
	if got := f.clones(); len(got) != 3 {
		t.Errorf("clones = %v", got)
	}
}

// The Linux and Windows templates are different guests: a clone of one does not wait for a clone of the other.
func TestClonesOfDifferentTemplatesDoNotWait(t *testing.T) {
	f := newFakePVE(t)
	px := testPX(f)
	lxc := NewLXCBackend(px, testLXCConfig(), testSizes, NewMailbox(time.Minute))
	win := NewWindowsBackend(px, testWindowsConfig(), testSizes, quietLog(), func() {})
	win.poll = time.Millisecond
	win.spawn = func(func()) {}
	v, _ := px.clones.LoadOrStore("/nodes/pve1/lxc/9996", &sync.Mutex{})
	v.(*sync.Mutex).Lock() // a Linux clone is running
	done := make(chan error, 1)
	go func() {
		_, err := win.Create(context.Background(), jitFor("windows-small-0a1b2c3d"), "small")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Windows Create = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the Windows clone waited for the Linux template")
	}
	v.(*sync.Mutex).Unlock()
	if _, err := lxc.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small"); err != nil {
		t.Fatalf("Linux Create = %v", err)
	}
}

func TestWindowsFailedCloneCleansUpWithThePoolToken(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	f.poolToken = true
	f.fail["POST /clone"] = true
	_, err := b.Create(context.Background(), jitFor("windows-small-0a1b2c3d"), "small")
	if err == nil || strings.Contains(err.Error(), "cleaning up") {
		t.Fatalf("Create = %v, want the clone's error alone", err)
	}
	if n := f.count("DELETE"); n != 0 {
		t.Errorf("%d destroys", n)
	}
	if f.vm(9980).cfg["scsi0"] == "" {
		t.Error("the lane's disk moved")
	}
}

// blockingBackend's creates wait until released: a Windows VM made without a spare.
type blockingBackend struct {
	*memBackend
	release chan struct{}
}

func (b *blockingBackend) Create(ctx context.Context, jit, size string) (string, error) {
	<-b.release
	return b.memBackend.Create(ctx, jit, size)
}

// A slow create in one backend must not hold up the next pass for the others.
func TestSlowCreateDoesNotHoldUpOtherPools(t *testing.T) {
	cfg := testConfig()
	cfg.Pools = append(cfg.Pools, PoolConfig{Name: "windows-small", Backend: "windows", Size: "small", Labels: []string{"eclean", "windows"}, MaxRunners: 1})
	ck := &testClock{t: time.Unix(1_800_000_000, 0)}
	linux := newMemBackend(ck.now)
	win := &blockingBackend{newMemBackend(ck.now), make(chan struct{})}
	m := NewManager(cfg, &fakeGitHub{}, map[string]Backend{"linux": linux, "windows": win}, NewMetrics(), quietLog())
	m.now = ck.now
	for i, p := range cfg.Pools {
		m.setScaleSet(p.Name, 100+i)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	m.setAssigned("windows-small", 1)
	go func() { m.Run(ctx); close(stopped) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		m.mu.Lock()
		n := len(m.runners)
		m.mu.Unlock()
		if n == 1 {
			break // the Windows create is under way
		}
		if time.Now().After(deadline) {
			t.Fatal("the Windows create never started")
		}
		time.Sleep(time.Millisecond)
	}
	m.setAssigned("linux-small", 1)
	for linux.count() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("the Linux create waited for the Windows one")
		}
		time.Sleep(time.Millisecond)
	}
	close(win.release)
	cancel()
	<-stopped // Run waits for the create it started
	if win.count() != 1 {
		t.Errorf("windows guests = %d", win.count())
	}
}

// On a loaded host the start task can fail "unable to get PID" while the container comes up a moment later: the
// create carries on once it is running.
func TestLXCSlowStartCarriesOn(t *testing.T) {
	b, f, mail := newTestLXC(t)
	f.slowStart = 3
	id, err := b.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small")
	if err != nil || id != "60000" {
		t.Fatalf("Create = %q, %v", id, err)
	}
	if f.cts[60000].status != "running" || f.count("DELETE") != 0 {
		t.Errorf("status %s, %d destroys", f.cts[60000].status, f.count("DELETE"))
	}
	if code, _ := fetchJIT(mail, "10.103.100.1:1"); code != 200 {
		t.Errorf("JIT fetch = %d", code)
	}
}

func TestLXCStartThatNeverRunsFails(t *testing.T) {
	b, f, mail := newTestLXC(t)
	f.slowStart = -1
	_, err := b.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small")
	if err == nil || !strings.Contains(err.Error(), "unable to get PID") || strings.Contains(err.Error(), "cleaning up") {
		t.Fatalf("Create = %v", err)
	}
	if got := f.ids(); len(got) != 0 {
		t.Errorf("guests left behind: %v", got)
	}
	if code, _ := fetchJIT(mail, "10.103.100.1:1"); code != 404 {
		t.Error("the JIT config stayed in the mailbox")
	}
}

// A container that stopped between the status read and the stop is destroyed all the same.
func TestLXCReapOfAContainerThatJustStopped(t *testing.T) {
	b, f, _ := newTestLXC(t)
	ctx := context.Background()
	if _, err := b.Create(ctx, jitFor("linux-small-0a1b2c3d"), "small"); err != nil {
		t.Fatal(err)
	}
	f.stopGone = true
	if err := b.Reap(ctx, "60000", "linux-small-0a1b2c3d"); err != nil {
		t.Fatalf("Reap = %v", err)
	}
	if len(f.ids()) != 0 {
		t.Error("the guest is still there")
	}
}
