package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePVE is a Proxmox VE API for one node: the endpoints the manager uses, with their task ids, and nothing else.
type fakePVE struct {
	t      *testing.T
	mu     sync.Mutex
	cts    map[int]*fakeCT
	vms    map[int]*fakeVM // fakes_qemu_test.go
	calls  []string
	fail   map[string]bool // "METHOD /path-suffix" -> answer 500
	srv    *httptest.Server
	auth   string
	cloned []int // the template each clone came from

	destroyWarns bool // a destroy ends "WARNINGS: 1" (the guest is gone unless destroyKeeps)
	destroyKeeps bool

	// As Proxmox, a template is locked while a clone of it runs: its task reports running cloneBusy times, and another
	// clone of the template meanwhile is refused "is locked". extLocks refuses that many clones as locked by someone else.
	cloneBusy int
	extLocks  int
	locked    map[int]int // template -> status polls left
	// poolToken answers as the manager's pool-scoped token: a guest that does not exist is a 403, as is one in forbid.
	poolToken bool
	forbid    map[int]bool
	// slowStart: a start task fails "unable to get PID" and the container runs that many status reads later (< 0:
	// never). stopGone: a stop answers "not running", the container having stopped since its status was read.
	slowStart int
	stopGone  bool
}

// lockClone starts a clone of tmpl, or says why it can't.
func (f *fakePVE) lockClone(tmpl int, what string) (upid string, refused string) {
	if _, ok := f.locked[tmpl]; ok || f.extLocks > 0 {
		f.extLocks = max(f.extLocks-1, 0)
		return "", what + " is locked (disk)"
	}
	f.locked[tmpl] = f.cloneBusy
	return fmt.Sprintf("UPID:pve1:clone-%d", tmpl), ""
}

// denied answers 403 for a guest the pool's token may not see; true when it did.
func (f *fakePVE) denied(w http.ResponseWriter, id int, exists bool) bool {
	if f.forbid[id] || (f.poolToken && !exists) {
		http.Error(w, fmt.Sprintf("Permission check failed (/vms/%d, VM.Audit)", id), http.StatusForbidden)
		return true
	}
	return false
}

type fakeCT struct {
	status string
	cfg    map[string]string
	fw     map[string]string
	rules  []url.Values
	upIn   int // status reads until a slow start is running
}

func newFakePVE(t *testing.T) *fakePVE {
	f := &fakePVE{t: t, cts: map[int]*fakeCT{}, fail: map[string]bool{}, locked: map[int]int{}, forbid: map[int]bool{}}
	// Two template slots, both in the pool as the template build leaves them; 9996 is the current one.
	f.cts[9996] = &fakeCT{status: "stopped", cfg: map[string]string{"template": "1", "tags": "ci-current", "pool": "ci-jobs"}}
	f.cts[9997] = &fakeCT{status: "stopped", cfg: map[string]string{"template": "1", "tags": "", "pool": "ci-jobs"}}
	f.addWindows()
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePVE) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakePVE) reply(w http.ResponseWriter, data any) {
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (f *fakePVE) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(body))
	path := strings.TrimPrefix(r.URL.Path, "/api2/json/nodes/pve1")
	f.auth = r.Header.Get("Authorization")
	f.calls = append(f.calls, r.Method+" "+path)
	for k := range f.fail {
		m, suffix, _ := strings.Cut(k, " ")
		if m == r.Method && strings.HasSuffix(path, suffix) {
			http.Error(w, "injected failure", http.StatusInternalServerError)
			return
		}
	}
	if r.URL.Path == "/api2/json/pools/ci-jobs" {
		var members []map[string]any
		for id, c := range f.cts {
			if c.cfg["pool"] == "ci-jobs" {
				members = append(members, map[string]any{"vmid": id, "type": "lxc"})
			}
		}
		for id, v := range f.vms {
			if v.cfg["pool"] == "ci-jobs" {
				members = append(members, map[string]any{"vmid": id, "type": "qemu"})
			}
		}
		f.reply(w, map[string]any{"members": members})
		return
	}
	if r.URL.Path == "/api2/json/cluster/resources" {
		f.resourcesLocked(w)
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case len(parts) >= 2 && parts[0] == "qemu":
		f.qemuLocked(w, r, parts, form)
	case path == "/lxc" && r.Method == http.MethodGet:
		var out []map[string]any
		for id, c := range f.cts {
			tmpl, _ := strconv.Atoi(c.cfg["template"])
			out = append(out, map[string]any{"vmid": id, "name": c.cfg["hostname"], "status": c.status, "template": tmpl, "tags": c.cfg["tags"]})
		}
		f.reply(w, out)
	case len(parts) >= 3 && parts[0] == "tasks":
		exit := "OK"
		if strings.Contains(parts[1], "destroy-warn") {
			exit = "WARNINGS: 1"
		}
		if n, ok := strings.CutPrefix(parts[1], "UPID:pve1:start-nopid-"); ok {
			exit = "unable to get PID for CT " + n + " (not running?)"
		}
		if n, ok := strings.CutPrefix(parts[1], "UPID:pve1:clone-"); ok {
			tmpl, _ := strconv.Atoi(n)
			if f.locked[tmpl] > 0 {
				f.locked[tmpl]--
				f.reply(w, map[string]string{"status": "running"})
				return
			}
			delete(f.locked, tmpl)
		}
		f.reply(w, map[string]string{"status": "stopped", "exitstatus": exit})
	case len(parts) >= 2 && parts[0] == "lxc":
		id, _ := strconv.Atoi(parts[1])
		ct := f.cts[id]
		rest := strings.Join(parts[min(2, len(parts)):], "/")
		if f.denied(w, id, ct != nil) {
			return
		}
		switch {
		case rest == "clone" && r.Method == http.MethodPost:
			f.cloneLocked(w, id, form)
		case ct == nil:
			http.Error(w, fmt.Sprintf("Configuration file 'nodes/pve1/lxc/%d.conf' does not exist", id), http.StatusInternalServerError)
		case rest == "config" && r.Method == http.MethodGet:
			f.reply(w, map[string]string{"description": ct.cfg["description"], "hostname": ct.cfg["hostname"]})
		case rest == "config" && r.Method == http.MethodPut:
			for k := range form {
				ct.cfg[k] = form.Get(k)
			}
			f.reply(w, nil)
		case rest == "firewall/options":
			ct.fw = map[string]string{}
			for k := range form {
				ct.fw[k] = form.Get(k)
			}
			f.reply(w, nil)
		case rest == "firewall/rules":
			ct.rules = append(ct.rules, form)
			f.reply(w, nil)
		case rest == "status/start" && f.slowStart != 0:
			// The start task gives up on the PID; the container is running slowStart status reads later (never if < 0).
			ct.upIn = f.slowStart
			f.reply(w, fmt.Sprintf("UPID:pve1:start-nopid-%d", id))
		case rest == "status/start":
			ct.status = "running"
			f.reply(w, "UPID:pve1:start")
		case rest == "status/stop" && f.stopGone:
			ct.status = "stopped"
			http.Error(w, fmt.Sprintf("CT %d not running", id), http.StatusInternalServerError)
		case rest == "status/stop":
			ct.status = "stopped"
			f.reply(w, "UPID:pve1:stop")
		case rest == "status/current" && ct.upIn > 0:
			if ct.upIn--; ct.upIn == 0 {
				ct.status = "running"
			}
			f.reply(w, map[string]string{"status": ct.status})
		case rest == "status/current":
			f.reply(w, map[string]string{"status": ct.status})
		case rest == "" && r.Method == http.MethodDelete:
			if ct.status == "running" {
				http.Error(w, "CT is running", http.StatusInternalServerError)
				return
			}
			upid := "UPID:pve1:destroy"
			if f.destroyWarns {
				upid += "-warn"
			}
			if !f.destroyKeeps {
				delete(f.cts, id)
			}
			f.reply(w, upid)
		default:
			f.t.Errorf("fake PVE: unexpected %s %s", r.Method, path)
			http.NotFound(w, r)
		}
	default:
		f.t.Errorf("fake PVE: unexpected %s %s", r.Method, path)
		http.NotFound(w, r)
	}
}

func (f *fakePVE) cloneLocked(w http.ResponseWriter, tmpl int, form url.Values) {
	f.cloned = append(f.cloned, tmpl)
	if f.cts[tmpl] == nil || f.cts[tmpl].cfg["template"] != "1" {
		http.Error(w, "not a template", http.StatusInternalServerError)
		return
	}
	id, _ := strconv.Atoi(form.Get("newid"))
	if f.cts[id] != nil {
		http.Error(w, "CT already exists", http.StatusInternalServerError)
		return
	}
	upid, refused := f.lockClone(tmpl, "CT")
	if refused != "" {
		http.Error(w, refused, http.StatusInternalServerError)
		return
	}
	f.cts[id] = &fakeCT{status: "stopped", cfg: map[string]string{
		"hostname": form.Get("hostname"), "description": form.Get("description"), "pool": form.Get("pool"), "full": form.Get("full"),
	}}
	f.reply(w, upid)
}

func (f *fakePVE) ids() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int
	for id := range f.cts {
		if id >= 60000 {
			out = append(out, id)
		}
	}
	sort.Ints(out)
	return out
}

func testPX(f *fakePVE) *Proxmox {
	return &Proxmox{base: f.srv.URL + "/api2/json", node: "pve1", auth: "PVEAPIToken=ci@pve!t=secret",
		hc: f.srv.Client(), taskTimeout: 5 * time.Second, poll: time.Millisecond}
}

func testLXCConfig() LXCConfig {
	return LXCConfig{
		TemplateTag: "ci-current", Pool: "ci-jobs", VMIDStart: 60000, VMIDEnd: 60999, Bridge: "ci",
		IPv4Base: "10.103.100.0", IPv4Prefix: 16, Gateway4: "10.103.0.1",
		IPv6Base: "fdec:1e:ca:103:100::", IPv6Prefix: 64, Gateway6: "fdec:1e:ca:103::1",
		CPUUnits: 50, MailboxTTL: Duration(time.Minute),
	}
}

var testSizes = map[string]SizeConfig{"small": {Cores: 4, MemoryMiB: 8192}, "large": {Cores: 8, MemoryMiB: 24576}}

// jitFor builds a JIT config the way the runner documents it: base64 of {".runner": base64(settings), ...}.
func jitFor(name string) string {
	inner, _ := json.Marshal(map[string]string{"agentName": name})
	outer, _ := json.Marshal(map[string]string{".runner": base64.StdEncoding.EncodeToString(inner), ".credentials": "e30="})
	return base64.StdEncoding.EncodeToString(outer)
}

// fakeGitHub records the JIT configs it hands out and the registrations it is asked to remove.
type fakeGitHub struct {
	mu      sync.Mutex
	jitFail error
	jits    []string
	removed []string
	busy    map[string]bool // runners with a job: GitHub refuses to remove them
}

func (g *fakeGitHub) GenerateJIT(_ context.Context, ssid int, name string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.jitFail != nil {
		return "", g.jitFail
	}
	g.jits = append(g.jits, name)
	return jitFor(name), nil
}

func (g *fakeGitHub) RemoveRunner(_ context.Context, name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy[name] {
		return fmt.Errorf("bad request: job still running: Runner %s is currently running a job and cannot be deleted.", name)
	}
	g.removed = append(g.removed, name)
	return nil
}

func (g *fakeGitHub) removedNames() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.removed...)
}

// memBackend is a Backend in memory, for the manager's tests.
type memBackend struct {
	mu           sync.Mutex
	next         int
	items        map[string]Instance
	createErr    error
	listErr      error
	listFailures int // lists that fail before they succeed
	reapErr      error
	reaped       []string
	clock        func() time.Time
	listed       func() // runs after a list was taken and before it is returned
}

func newMemBackend(clock func() time.Time) *memBackend {
	return &memBackend{items: map[string]Instance{}, clock: clock, next: 1}
}

func (b *memBackend) Create(_ context.Context, jit, size string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.createErr != nil {
		return "", b.createErr
	}
	id := strconv.Itoa(b.next)
	b.next++
	b.items[id] = Instance{ID: id, Name: runnerName(jit), Created: b.clock()}
	return id, nil
}

func (b *memBackend) Reap(_ context.Context, id, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reapErr != nil {
		return b.reapErr
	}
	delete(b.items, id)
	b.reaped = append(b.reaped, id)
	return nil
}

func (b *memBackend) List(context.Context) ([]Instance, error) {
	if b.listed != nil {
		defer b.listed()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listFailures > 0 {
		b.listFailures--
		return nil, fmt.Errorf("proxmox: 500")
	}
	if b.listErr != nil {
		return nil, b.listErr
	}
	var out []Instance
	for _, in := range b.items {
		out = append(out, in)
	}
	return out, nil
}

func (b *memBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.items)
}

func quietLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

func init() { listRetryWait, readRetryWait = 0, 0 }
