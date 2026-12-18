package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testWindowsConfig() WindowsConfig {
	return WindowsConfig{
		TemplateTag: "ci-windows-current", Pool: "ci-jobs", VMIDStart: 60000, VMIDEnd: 60999,
		IPv4Base: "10.103.100.0", IPv4Prefix: 16, Gateway4: "10.103.0.1",
		IPv6Base: "fdec:1e:ca:103:100::", IPv6Prefix: 64, Gateway6: "fdec:1e:ca:103::1",
		DNS: []string{"9.9.9.9", "2620:fe::fe"}, CPUUnits: 20, FirewallGroup: "ci_windows_job",
		LaneHolders: []int{9980, 9981, 9982}, SpareMaxAge: Duration(8 * time.Hour), AgentTimeout: Duration(5 * time.Second),
	}
}

// newTestWindows is a backend on the fake Proxmox whose spare top-ups run inline; spare "" keeps none.
func newTestWindows(t *testing.T, f *fakePVE, spare string) (*windowsBackend, *atomic.Int32) {
	if f == nil {
		f = newFakePVE(t)
	}
	cfg := testWindowsConfig()
	cfg.SpareSize = spare
	failed := &atomic.Int32{}
	b := NewWindowsBackend(testPX(f), cfg, testSizes, quietLog(), func() { failed.Add(1) })
	b.poll = time.Millisecond
	b.spawn = func(fn func()) { fn() }
	return b, failed
}

const inbox = `C:\ProgramData\eclean-ci\inbox\`

func TestWindowsCreateClonesTheTemplate(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	jit := jitFor("windows-small-0a1b2c3d")
	id, err := b.Create(context.Background(), jit, "small")
	if err != nil || id != "60999" {
		t.Fatalf("Create = %q, %v", id, err)
	}
	vm := f.vm(60999)
	for k, v := range map[string]string{
		"name": "windows-small-0a1b2c3d", "pool": "ci-jobs", "full": "0", "cores": "4", "memory": "8192", "balloon": "0",
		"cpuunits": "20", "agent": "enabled=1", "onboot": "0", "tags": "ci-windows-job;lane-0;size-small",
		"scsi1": "local-zfs:vm-9980-disk-0,size=120G",
	} {
		if vm.cfg[k] != v {
			t.Errorf("%s = %q, want %q", k, vm.cfg[k], v)
		}
	}
	if d := parseWinDesc(vm.cfg["description"]); d.runner != "windows-small-0a1b2c3d" || d.template != 9990 || d.role != "job" || d.size != "small" {
		t.Errorf("description = %q", vm.cfg["description"])
	}
	if f.vm(9980).cfg["scsi0"] != "" {
		t.Error("the lane holder kept its disk")
	}
	if vm.status != "running" {
		t.Errorf("status = %s", vm.status)
	}
	// The template's firewall is gone: only the clone's own addresses and the group.
	if got := vm.ipsets["ipfilter-net0"]; len(got) != 2 || got[0] != "10.103.103.232" || got[1] != "fdec:1e:ca:103:100::3e8" {
		t.Errorf("ipset = %v", vm.ipsets)
	}
	if len(vm.rules) != 1 || vm.rules[0].Get("type") != "group" || vm.rules[0].Get("action") != "ci_windows_job" {
		t.Errorf("rules = %v", vm.rules)
	}
	for k, v := range map[string]string{"enable": "1", "policy_in": "DROP", "policy_out": "DROP", "ipfilter": "1", "macfilter": "1", "dhcp": "0"} {
		if vm.fw[k] != v {
			t.Errorf("firewall %s = %q, want %q", k, vm.fw[k], v)
		}
	}
	var net map[string]any
	if err := json.Unmarshal([]byte(vm.files[inbox+"net.json"]), &net); err != nil {
		t.Fatalf("net.json: %v", err)
	}
	if net["ip4"] != "10.103.103.232" || net["ip6"] != "fdec:1e:ca:103:100::3e8" || net["prefix4"] != 16.0 || net["gw6"] != "fdec:1e:ca:103::1" {
		t.Errorf("net.json = %v", net)
	}
	var claim struct {
		JIT string            `json:"jitconfig"`
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(vm.files[inbox+"jit.json"]), &claim); err != nil || claim.JIT != jit {
		t.Errorf("jit.json = %q, %v", vm.files[inbox+"jit.json"], err)
	}
	ins, err := b.List(context.Background())
	if err != nil || len(ins) != 1 || ins[0].ID != "60999" || ins[0].Name != "windows-small-0a1b2c3d" || ins[0].Created.IsZero() {
		t.Errorf("List = %+v, %v", ins, err)
	}
}

func TestWindowsSharesTheRangeWithContainers(t *testing.T) {
	f := newFakePVE(t)
	f.cts[60999] = &fakeCT{status: "running", cfg: map[string]string{"hostname": "linux-small-00000000"}}
	b, _ := newTestWindows(t, f, "")
	id, err := b.Create(context.Background(), jitFor("windows-small-00000001"), "small")
	if err != nil || id != "60998" {
		t.Fatalf("Create = %q, %v", id, err)
	}
	if _, err := b.Create(context.Background(), jitFor("windows-small-00000002"), "large"); err != nil {
		t.Fatal(err)
	}
	if got := f.vm(60997).cfg["tags"]; got != "ci-windows-job;lane-1;size-large" {
		t.Errorf("second clone's tags = %q", got)
	}
}

func TestWindowsReapReturnsTheLaneDisk(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	ctx := context.Background()
	id, err := b.Create(ctx, jitFor("windows-small-0a1b2c3d"), "small")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Reap(ctx, id, "someone-else"); !errors.Is(err, ErrGuestReplaced) || f.vm(60999) == nil {
		t.Fatalf("Reap of another runner's VM = %v", err)
	}
	if err := b.Reap(ctx, id, "windows-small-0a1b2c3d"); err != nil {
		t.Fatal(err)
	}
	if f.vm(60999) != nil || f.vm(9980).cfg["scsi0"] != "local-zfs:vm-9980-disk-0,size=120G" {
		t.Errorf("clone %v, holder %v", f.vm(60999), f.vm(9980).cfg)
	}
	if err := b.Reap(ctx, id, "windows-small-0a1b2c3d"); err != nil {
		t.Errorf("reaping a gone VM = %v", err)
	}
	if err := b.Reap(ctx, "9990", ""); err == nil {
		t.Error("the template was accepted as a job VM")
	}
}

func TestWindowsReapKeepsADiskWithoutLane(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	if _, err := b.Create(context.Background(), jitFor("windows-small-0a1b2c3d"), "small"); err != nil {
		t.Fatal(err)
	}
	f.vm(60999).cfg["tags"] = "ci-windows-job"
	if err := b.Reap(context.Background(), "60999", "windows-small-0a1b2c3d"); err == nil || f.vm(60999) == nil {
		t.Errorf("Reap = %v: the lane's disk would have been destroyed", err)
	}
}

func TestWindowsCreateFailureLeavesNothing(t *testing.T) {
	for _, step := range []string{"POST /clone", "PUT /config", "POST /ipfilter-net0", "POST /move_disk", "POST /status/start", "POST /agent/file-write"} {
		t.Run(step, func(t *testing.T) {
			f := newFakePVE(t)
			b, _ := newTestWindows(t, f, "")
			f.fail[step] = true
			if _, err := b.Create(context.Background(), jitFor("windows-small-0a1b2c3d"), "small"); err == nil {
				t.Fatal("Create succeeded")
			}
			delete(f.fail, step)
			if got := f.clones(); len(got) != 0 {
				t.Errorf("left behind: %v", got)
			}
			if f.vm(9980).cfg["scsi0"] == "" {
				t.Error("the lane's disk was not returned")
			}
		})
	}
}

func TestWindowsAgentTimeout(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	b.cfg.AgentTimeout = Duration(20 * time.Millisecond)
	f.fail["POST /agent/ping"] = true
	_, err := b.Create(context.Background(), jitFor("windows-small-0a1b2c3d"), "small")
	if err == nil || !strings.Contains(err.Error(), "guest agent") {
		t.Errorf("Create = %v", err)
	}
	if got := f.clones(); len(got) != 0 {
		t.Errorf("left behind: %v", got)
	}
}

func TestWindowsNoFreeLane(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	b.cfg.LaneHolders = []int{9980, 9981}
	for i := range 2 {
		if _, err := b.Create(context.Background(), jitFor("windows-small-0000000"+string(rune('0'+i))), "small"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Create(context.Background(), jitFor("windows-small-00000009"), "small"); !errors.Is(err, errNoLane) {
		t.Errorf("third Create = %v", err)
	}
	if got := f.clones(); len(got) != 2 {
		t.Errorf("clones = %v", got)
	}
}

func TestWindowsRefusesAnAmbiguousTemplate(t *testing.T) {
	f := newFakePVE(t)
	f.vms[9991].cfg["tags"] = "ci-windows;ci-windows-current"
	b, _ := newTestWindows(t, f, "small")
	if _, err := b.Create(context.Background(), jitFor("windows-small-0a1b2c3d"), "small"); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Errorf("Create = %v", err)
	}
	if len(f.cloned) != 0 {
		t.Errorf("cloned %v", f.cloned)
	}
}

func TestWindowsSpareIsKeptAndClaimed(t *testing.T) {
	f := newFakePVE(t)
	b, failed := newTestWindows(t, f, "small")
	ctx := context.Background()
	ins, err := b.List(ctx)
	if err != nil || len(ins) != 0 {
		t.Fatalf("List = %v, %v (a spare is never listed)", ins, err)
	}
	spare := f.vm(60999)
	if spare == nil || spare.cfg["name"] != "ci-win-60999" || spare.cfg["tags"] != "ci-windows-spare;lane-0;size-small" ||
		spare.files[inbox+"net.json"] == "" || spare.files[inbox+"jit.json"] != "" {
		t.Fatalf("spare = %+v", spare)
	}
	if _, err := b.List(ctx); err != nil || len(f.clones()) != 1 {
		t.Fatalf("a second List made another spare: %v %v", f.clones(), err)
	}
	clonesBefore := len(f.cloned)
	jit := jitFor("windows-small-0a1b2c3d")
	id, err := b.Create(ctx, jit, "small")
	if err != nil || id != "60999" {
		t.Fatalf("Create = %q, %v: the spare was not claimed", id, err)
	}
	if spare.cfg["name"] != "windows-small-0a1b2c3d" || spare.cfg["tags"] != "ci-windows-job;lane-0;size-small" ||
		!strings.Contains(spare.files[inbox+"jit.json"], jit) || parseWinDesc(spare.cfg["description"]).runner != "windows-small-0a1b2c3d" {
		t.Errorf("claimed spare = %+v", spare.cfg)
	}
	// The claim cloned nothing for the job; the top-up after it made the next spare on the next lane.
	if len(f.cloned) != clonesBefore+1 {
		t.Errorf("clones = %v", f.cloned)
	}
	next := f.vm(60998)
	if next == nil || next.cfg["tags"] != "ci-windows-spare;lane-1;size-small" {
		t.Fatalf("next spare = %+v", next)
	}
	ins, err = b.List(ctx)
	if err != nil || len(ins) != 1 || ins[0].Name != "windows-small-0a1b2c3d" {
		t.Errorf("List = %+v, %v", ins, err)
	}
	if failed.Load() != 0 {
		t.Errorf("spare failures = %d", failed.Load())
	}
}

func TestWindowsSpareOfAnotherSizeIsNotClaimed(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "small")
	if _, err := b.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	id, err := b.Create(context.Background(), jitFor("windows-large-0a1b2c3d"), "large")
	if err != nil || id != "60998" {
		t.Fatalf("Create = %q, %v", id, err)
	}
	if f.vm(60999).cfg["tags"] != "ci-windows-spare;lane-0;size-small" || f.vm(60998).cfg["memory"] != "24576" {
		t.Errorf("spare %v, job %v", f.vm(60999).cfg, f.vm(60998).cfg)
	}
}

func TestWindowsSpareFollowsTheTemplate(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "small")
	ctx := context.Background()
	if _, err := b.List(ctx); err != nil {
		t.Fatal(err)
	}
	// The weekly build promotes the other slot.
	f.vms[9990].cfg["tags"] = "ci-windows;ci-windows-template"
	f.vms[9991].cfg["tags"] = "ci-windows;ci-windows-current;ci-windows-template"
	if _, err := b.List(ctx); err != nil {
		t.Fatal(err)
	}
	got := f.clones()
	if len(got) != 1 || parseWinDesc(f.vm(got[0]).cfg["description"]).template != 9991 || f.cloned[len(f.cloned)-1] != 9991 {
		t.Errorf("clones %v from %v", got, f.cloned)
	}
	// The old spare's lane went back to its holder and on to the new spare.
	if len(got) == 1 && f.vm(got[0]).cfg["scsi1"] != "local-zfs:vm-9980-disk-0,size=120G" {
		t.Errorf("new spare's cache disk = %q", f.vm(got[0]).cfg["scsi1"])
	}
}

func TestWindowsReplacesASpareItDidNotMake(t *testing.T) {
	f := newFakePVE(t)
	ctx := context.Background()
	before, _ := newTestWindows(t, f, "small")
	if _, err := before.List(ctx); err != nil {
		t.Fatal(err)
	}
	// A restart: the new process can't know whether the spare it finds was finished.
	after, _ := newTestWindows(t, f, "small")
	if _, err := after.Create(ctx, jitFor("windows-small-0a1b2c3d"), "small"); err != nil {
		t.Fatal(err)
	}
	if f.vm(60999) != nil && f.vm(60999).cfg["name"] == "windows-small-0a1b2c3d" {
		t.Error("claimed a spare this process did not make")
	}
	if _, err := after.List(ctx); err != nil {
		t.Fatal(err)
	}
	spares := 0
	for _, id := range f.clones() {
		if parseWinDesc(f.vm(id).cfg["description"]).role == "spare" {
			spares++
			if !after.ready[id] {
				t.Errorf("spare %d is not the new process's", id)
			}
		}
	}
	if spares != 1 {
		t.Errorf("spares = %d", spares)
	}
}

func TestWindowsFailedSpareIsCountedAndBacksOff(t *testing.T) {
	f := newFakePVE(t)
	b, failed := newTestWindows(t, f, "small")
	f.fail["POST /clone"] = true
	if _, err := b.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if failed.Load() != 1 || f.count("POST /qemu/9990/clone") != 1 {
		t.Errorf("failures %d, clone attempts %d (want 1 and 1: the second List backs off)", failed.Load(), f.count("POST /qemu/9990/clone"))
	}
	delete(f.fail, "POST /clone")
	b.now = func() time.Time { return time.Now().Add(spareBackoff + time.Second) }
	if _, err := b.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.clones()) != 1 {
		t.Errorf("no spare after the backoff: %v", f.clones())
	}
}

func TestWindowsLeavesOperatorClonesAlone(t *testing.T) {
	f := newFakePVE(t)
	// A clone of scripts/ci-windows-vm.py: not the manager's, but its lane is taken.
	f.vms[60999] = &fakeVM{status: "running", cfg: map[string]string{"name": "ci-win-60999", "description": "Windows CI job VM, template 9990",
		"tags": "ci-windows-spare;lane-0;size-small"}}
	b, _ := newTestWindows(t, f, "small")
	ins, err := b.List(context.Background())
	if err != nil || len(ins) != 0 {
		t.Errorf("List = %v, %v", ins, err)
	}
	if f.vm(60999) == nil || f.vm(60998) == nil || f.vm(60998).cfg["tags"] != "ci-windows-spare;lane-1;size-small" {
		t.Errorf("clones %v", f.clones())
	}
}

func TestWindowsConfigValidation(t *testing.T) {
	valid := func() *Config {
		c, err := LoadConfig(writeConfig(t, goodConfig))
		if err != nil {
			t.Fatal(err)
		}
		c.Windows = testWindowsConfig()
		c.Windows.SpareSize = "small"
		c.Backends["windows"] = BackendConfig{Type: "windows", MaxTotal: 2}
		return c
	}
	if err := valid().Validate(); err != nil {
		t.Fatalf("valid: %v", err)
	}
	for name, tc := range map[string]struct {
		mutate func(*Config)
		want   string
	}{
		"no firewall":   {func(c *Config) { c.Windows.FirewallGroup = "" }, "firewall_group"},
		"few lanes":     {func(c *Config) { c.Windows.LaneHolders = c.Windows.LaneHolders[:2] }, "2 lane_holders for 3"},
		"spare size":    {func(c *Config) { c.Windows.SpareSize = "huge" }, "spare_size"},
		"no dns":        {func(c *Config) { c.Windows.DNS = nil }, "dns are required"},
		"two backends":  {func(c *Config) { c.Backends["windows2"] = BackendConfig{Type: "windows", MaxTotal: 1} }, "at most one"},
		"cap and lanes": {func(c *Config) { c.Backends["windows"] = BackendConfig{Type: "windows", MaxTotal: 3} }, "3 lane_holders for 4"},
	} {
		t.Run(name, func(t *testing.T) {
			c := valid()
			tc.mutate(c)
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want one with %q", err, tc.want)
			}
		})
	}
}

func TestWindowsRunnerFromTheManager(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	ck := &testClock{t: time.Unix(1_800_000_000, 0)}
	cfg := testConfig()
	cfg.Pools = []PoolConfig{{Name: "windows-small", Backend: "windows", Size: "small", Labels: []string{"ci-verify-win"}, MaxRunners: 2}}
	gh := &fakeGitHub{}
	m := NewManager(cfg, gh, map[string]Backend{"windows": b}, NewMetrics(), quietLog())
	m.now = ck.now
	m.setScaleSet("windows-small", 7)
	m.setAssigned("windows-small", 3)
	ctx := context.Background()
	m.Tick(ctx)
	if got := f.clones(); len(got) != 2 {
		t.Fatalf("clones = %v (the backend cap is 2)", got)
	}
	var name string
	for n := range m.runners {
		name = n
	}
	m.jobCompleted(name)
	m.setAssigned("windows-small", 0)
	m.Tick(ctx)
	if got := f.clones(); len(got) != 1 {
		t.Errorf("clones after the job = %v", got)
	}
	holding := 0
	for _, id := range []int{9980, 9981, 9982} {
		if f.vm(id).cfg["scsi0"] != "" {
			holding++
		}
	}
	if holding != 2 {
		t.Errorf("%d lane holders have their disk, want 2 (one lane is still in a job)", holding)
	}
	if m.metrics.createFailures["windows-small"] != 0 {
		t.Errorf("create failures = %v", m.metrics.createFailures)
	}
}
