package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func newTestLXC(t *testing.T) (*lxcBackend, *fakePVE, *Mailbox) {
	f := newFakePVE(t)
	mail := NewMailbox(time.Minute)
	return NewLXCBackend(testPX(f), testLXCConfig(), testSizes, mail).(*lxcBackend), f, mail
}

func fetchJIT(mail *Mailbox, from string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, "/jit", nil)
	req.RemoteAddr = from
	rec := httptest.NewRecorder()
	mail.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestLXCCreateSmall(t *testing.T) {
	b, f, mail := newTestLXC(t)
	jit := jitFor("linux-small-0a1b2c3d")
	id, err := b.Create(context.Background(), jit, "small")
	if err != nil || id != "60000" {
		t.Fatalf("Create = %q, %v", id, err)
	}
	ct := f.cts[60000]
	want := map[string]string{
		"hostname": "linux-small-0a1b2c3d", "pool": "ci-jobs", "full": "0",
		"memory": "8192", "cores": "4", "swap": "0", "cpuunits": "50", "onboot": "0", "protection": "0", "tags": "ci;small",
		"net0": "name=eth0,bridge=ci,firewall=1,ip=10.103.100.1/16,gw=10.103.0.1,ip6=fdec:1e:ca:103:100::1/64,gw6=fdec:1e:ca:103::1",
	}
	for k, v := range want {
		if ct.cfg[k] != v {
			t.Errorf("%s = %q, want %q", k, ct.cfg[k], v)
		}
	}
	if ct.status != "running" {
		t.Errorf("status = %s", ct.status)
	}
	if _, ok := ct.cfg["features"]; ok {
		t.Error("the manager must not set features (nesting is the template's)")
	}
	if f.auth != "PVEAPIToken=ci@pve!t=secret" {
		t.Errorf("auth header = %q", f.auth)
	}
	// The container asks for its config: once, and only from its own address.
	if code, _ := fetchJIT(mail, "10.103.100.2:4000"); code != 404 {
		t.Errorf("another container's address got %d", code)
	}
	if code, body := fetchJIT(mail, "10.103.100.1:4000"); code != 200 || body != jit {
		t.Errorf("own address: %d %q", code, body)
	}
	if code, _ := fetchJIT(mail, "10.103.100.1:4001"); code != 404 {
		t.Errorf("second fetch got %d, want 404", code)
	}
}

func TestLXCCreateLargeIPv6Fetch(t *testing.T) {
	b, _, mail := newTestLXC(t)
	if _, err := b.Create(context.Background(), jitFor("x-00000000"), "small"); err != nil {
		t.Fatal(err)
	}
	id, err := b.Create(context.Background(), jitFor("linux-large-ffffffff"), "large")
	if err != nil || id != "60001" {
		t.Fatalf("Create = %q, %v", id, err)
	}
	// Over IPv6 the container is fdec:1e:ca:103:100::2; fetching from it also clears the IPv4 copy.
	if code, _ := fetchJIT(mail, "[fdec:1e:ca:103:100::2]:5000"); code != 200 {
		t.Errorf("IPv6 fetch got %d", code)
	}
	if code, _ := fetchJIT(mail, "10.103.100.2:5000"); code != 404 {
		t.Errorf("IPv4 copy survived the IPv6 fetch: %d", code)
	}
}

func TestLXCLargeSizeAndNamelessJIT(t *testing.T) {
	b, f, _ := newTestLXC(t)
	if _, err := b.Create(context.Background(), "not-a-jit-config", "large"); err != nil {
		t.Fatal(err)
	}
	ct := f.cts[60000]
	if ct.cfg["memory"] != "24576" || ct.cfg["cores"] != "8" || ct.cfg["hostname"] != "ci-60000" {
		t.Errorf("large nameless: %v", ct.cfg)
	}
}

func TestLXCUnknownSize(t *testing.T) {
	b, f, _ := newTestLXC(t)
	if _, err := b.Create(context.Background(), jitFor("a-00000000"), "huge"); err == nil {
		t.Fatal("unknown size accepted")
	}
	if len(f.ids()) != 0 {
		t.Error("a guest was made for an unknown size")
	}
}

func TestLXCCreateFailureLeavesNothing(t *testing.T) {
	for _, stage := range []string{"PUT /config", "POST /status/start", "POST /firewall/rules"} {
		t.Run(stage, func(t *testing.T) {
			b, f, mail := newTestLXC(t)
			b.cfg.FirewallGroup = "ci-job"
			f.fail[stage] = true
			if _, err := b.Create(context.Background(), jitFor("p-00000000"), "small"); err == nil {
				t.Fatal("Create succeeded")
			}
			if got := f.ids(); len(got) != 0 {
				t.Errorf("guests left behind: %v", got)
			}
			if code, _ := fetchJIT(mail, "10.103.100.1:1"); code != 404 {
				t.Errorf("the JIT config stayed in the mailbox")
			}
		})
	}
}

func TestLXCFirewallGroup(t *testing.T) {
	b, f, _ := newTestLXC(t)
	b.cfg.FirewallGroup = "ci-job"
	if _, err := b.Create(context.Background(), jitFor("p-00000000"), "small"); err != nil {
		t.Fatal(err)
	}
	ct := f.cts[60000]
	if ct.fw["enable"] != "1" || ct.fw["policy_in"] != "DROP" || ct.fw["policy_out"] != "DROP" || ct.fw["ipfilter"] != "1" {
		t.Errorf("firewall options: %v", ct.fw)
	}
	if len(ct.rules) != 1 || ct.rules[0].Get("type") != "group" || ct.rules[0].Get("action") != "ci-job" {
		t.Errorf("firewall rules: %v", ct.rules)
	}
}

func TestLXCReapAndList(t *testing.T) {
	b, f, _ := newTestLXC(t)
	b.now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	if _, err := b.Create(context.Background(), jitFor("linux-small-0a1b2c3d"), "small"); err != nil {
		t.Fatal(err)
	}
	// Something outside the range is never listed.
	f.cts[5020] = &fakeCT{status: "running", cfg: map[string]string{"hostname": "deploy-runner"}}
	ins, err := b.List(context.Background())
	if err != nil || len(ins) != 1 {
		t.Fatalf("List = %v, %v", ins, err)
	}
	if ins[0].ID != "60000" || ins[0].Name != "linux-small-0a1b2c3d" || ins[0].Created.Unix() != 1_800_000_000 {
		t.Errorf("instance = %+v", ins[0])
	}
	if err := b.Reap(context.Background(), "60000", "linux-small-0a1b2c3d"); err != nil {
		t.Fatal(err)
	}
	if len(f.ids()) != 0 {
		t.Error("the guest is still there")
	}
	// Again: a guest that is gone is not an error.
	if err := b.Reap(context.Background(), "60000", "linux-small-0a1b2c3d"); err != nil {
		t.Errorf("second Reap: %v", err)
	}
	// Never outside the job range, whatever it is asked.
	for _, id := range []string{"5020", "59999", "61000", "x"} {
		if err := b.Reap(context.Background(), id, ""); err == nil {
			t.Errorf("Reap(%s) was allowed", id)
		}
	}
	if f.cts[5020] == nil {
		t.Fatal("a production guest was destroyed")
	}
}

func TestLXCVMIDRangeExhausted(t *testing.T) {
	b, _, _ := newTestLXC(t)
	b.cfg.VMIDEnd = 60001
	for range 2 {
		if _, err := b.Create(context.Background(), jitFor("p-00000000"), "small"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Create(context.Background(), jitFor("p-00000000"), "small"); err == nil || !strings.Contains(err.Error(), "no free vmid") {
		t.Errorf("third create: %v", err)
	}
}

func TestLXCAddressesAtTheRangeEnd(t *testing.T) {
	b, _, _ := newTestLXC(t)
	v4, v6, err := b.addrs(60999)
	if err != nil || v4 != netip.MustParseAddr("10.103.103.232") || v6 != netip.MustParseAddr("fdec:1e:ca:103:100::3e8") {
		t.Errorf("60999 -> %v %v %v", v4, v6, err)
	}
}

func TestRunnerName(t *testing.T) {
	for in, want := range map[string]string{
		jitFor("Linux-Small-0A1B"): "linux-small-0a1b",
		jitFor("bad name!"):        "",
		"???":                      "",
	} {
		if got := runnerName(in); got != want {
			t.Errorf("runnerName = %q, want %q", got, want)
		}
	}
}

func TestMailboxExpires(t *testing.T) {
	m := NewMailbox(time.Minute)
	now := time.Unix(0, 0)
	m.now = func() time.Time { return now }
	a := netip.MustParseAddr("10.103.100.1")
	m.Deposit("jit", a)
	now = now.Add(2 * time.Minute)
	if _, ok := m.take(a); ok {
		t.Error("an expired config was released")
	}
}

func TestWindowsStub(t *testing.T) {
	var b Backend = windowsBackend{}
	if _, err := b.Create(context.Background(), "x", "small"); err != ErrNotImplemented {
		t.Errorf("Create = %v", err)
	}
	if ins, err := b.List(context.Background()); err != nil || len(ins) != 0 {
		t.Errorf("List = %v, %v", ins, err)
	}
}

func TestLXCClonesTheCurrentTemplate(t *testing.T) {
	b, f, _ := newTestLXC(t)
	if _, err := b.Create(context.Background(), jitFor("p-00000000"), "small"); err != nil {
		t.Fatal(err)
	}
	// The weekly rebuild moves the tag to the other slot: the next clone follows it.
	f.cts[9996].cfg["tags"] = ""
	f.cts[9997].cfg["tags"] = "ci-current"
	if _, err := b.Create(context.Background(), jitFor("p-11111111"), "small"); err != nil {
		t.Fatal(err)
	}
	if len(f.cloned) != 2 || f.cloned[0] != 9996 || f.cloned[1] != 9997 {
		t.Errorf("clones came from %v, want 9996 then 9997", f.cloned)
	}
	// Tags are a list: the current one can sit among others.
	f.cts[9997].cfg["tags"] = "ci;ci-current;weekly"
	if _, err := b.Create(context.Background(), jitFor("p-22222222"), "small"); err != nil {
		t.Errorf("tag among others: %v", err)
	}
}

func TestLXCRefusesAnAmbiguousTemplate(t *testing.T) {
	for name, mutate := range map[string]func(f *fakePVE){
		"no template tagged":   func(f *fakePVE) { f.cts[9996].cfg["tags"] = "" },
		"two templates tagged": func(f *fakePVE) { f.cts[9997].cfg["tags"] = "ci-current" },
		"tagged but not a template": func(f *fakePVE) {
			f.cts[9996].cfg["template"] = "0"
			f.cts[9996].cfg["tags"] = "ci-current"
		},
		"a similar tag":             func(f *fakePVE) { f.cts[9996].cfg["tags"] = "ci-current-old" },
		"template outside the pool": func(f *fakePVE) { f.cts[9996].cfg["pool"] = "" },
	} {
		t.Run(name, func(t *testing.T) {
			b, f, mail := newTestLXC(t)
			mutate(f)
			if _, err := b.Create(context.Background(), jitFor("p-00000000"), "small"); err == nil {
				t.Fatal("Create succeeded")
			}
			if len(f.ids()) != 0 || len(f.cloned) != 0 {
				t.Errorf("a clone was made: %v %v", f.ids(), f.cloned)
			}
			if code, _ := fetchJIT(mail, "10.103.100.1:1"); code != 404 {
				t.Error("a JIT config was deposited")
			}
		})
	}
}

func TestLXCSetsNoMountOfItsOwn(t *testing.T) {
	b, f, _ := newTestLXC(t)
	if _, err := b.Create(context.Background(), jitFor("p-00000000"), "small"); err != nil {
		t.Fatal(err)
	}
	for k := range f.cts[60000].cfg {
		if strings.HasPrefix(k, "mp") || strings.HasPrefix(k, "lxc") || k == "features" {
			t.Errorf("the manager set %s: mounts, features and raw keys are the template's", k)
		}
	}
}

// What the template's ci-runner.service relies on: GET /jit from the clone's own address, a 404 until the manager
// has a config for it (the unit retries), no credentials, the config released once.
func TestJITEndpointContract(t *testing.T) {
	m := NewMailbox(time.Minute)
	if code, _ := fetchJIT(m, "10.103.100.1:5555"); code != 404 {
		t.Errorf("before the config exists: %d, want 404 so the unit retries", code)
	}
	m.Deposit("jit-body", netip.MustParseAddr("10.103.100.1"), netip.MustParseAddr("fdec:1e:ca:103:100::1"))
	req := httptest.NewRequest(http.MethodGet, "/jit", nil)
	req.RemoteAddr = "10.103.100.1:5556"
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, req) // no Authorization header: the source address is the identity
	if rec.Code != 200 || rec.Body.String() != "jit-body" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("fetch: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if code, _ := fetchJIT(m, "10.103.100.1:5557"); code != 404 {
		t.Errorf("second fetch: %d, want 404", code)
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		rq := httptest.NewRequest(method, "/jit", nil)
		rq.RemoteAddr = "10.103.100.1:1"
		rc := httptest.NewRecorder()
		m.Handler().ServeHTTP(rc, rq)
		if rc.Code == 200 {
			t.Errorf("%s /jit answered 200", method)
		}
	}
}

func TestLXCReapLeavesAReusedVMIDAlone(t *testing.T) {
	b, f, _ := newTestLXC(t)
	ctx := context.Background()
	if _, err := b.Create(ctx, jitFor("linux-large-a5a85db1"), "large"); err != nil {
		t.Fatal(err)
	}
	// The guest goes away by other means and its vmid is given to the next job.
	delete(f.cts, 60000)
	if _, err := b.Create(ctx, jitFor("linux-small-a452f2f0"), "small"); err != nil {
		t.Fatal(err)
	}
	if err := b.Reap(ctx, "60000", "linux-large-a5a85db1"); !errors.Is(err, ErrGuestReplaced) {
		t.Fatalf("Reap = %v, want ErrGuestReplaced", err)
	}
	if n := f.count("DELETE"); n != 0 {
		t.Errorf("%d destroys", n)
	}
	if f.count("POST /lxc/60000/status/stop") != 0 || f.cts[60000] == nil || f.cts[60000].status != "running" {
		t.Error("the new job's guest was touched")
	}
	// Its own runner still can.
	if err := b.Reap(ctx, "60000", "linux-small-a452f2f0"); err != nil {
		t.Fatal(err)
	}
	if len(f.ids()) != 0 {
		t.Error("the guest is still there")
	}
}

func TestLXCReapDestroyWithWarnings(t *testing.T) {
	b, f, _ := newTestLXC(t)
	ctx := context.Background()
	if _, err := b.Create(ctx, jitFor("linux-small-0a1b2c3d"), "small"); err != nil {
		t.Fatal(err)
	}
	f.destroyWarns, f.destroyKeeps = true, true
	if err := b.Reap(ctx, "60000", "linux-small-0a1b2c3d"); err == nil || !isWarnings(err) {
		t.Fatalf("warnings with the guest still there: %v", err)
	}
	f.destroyKeeps = false
	if err := b.Reap(ctx, "60000", "linux-small-0a1b2c3d"); err != nil {
		t.Fatalf("warnings with the guest gone: %v", err)
	}
	if len(f.ids()) != 0 {
		t.Error("the guest is still there")
	}
}
