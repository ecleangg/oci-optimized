package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// windowsBackend runs each Windows job in a linked-clone VM of the Packer template (P8-4; infra's
// docs/runbooks/ci-windows.md, "The contract with the runner manager"). It is the API sequence of infra's
// scripts/ci-windows-vm.py, which stays the operator's tool and this backend's reference: clone, size, firewall, the
// lane's cache disk, start, then through the guest agent the network and, last, the JIT config. A lane is a persistent
// cache disk (the Dev Drive D:) that a stopped holder VM owns between jobs; a clone borrows it as scsi1 and gives it back
// before it is destroyed, so the toolcache survives.
//
// One warm spare (booted, network set, no job) waits beside the jobs: Create claims it when its size fits, and every
// List tops it up in the background. Spares are the backend's own: List never reports them, so the manager neither
// adopts nor reaps them. A spare this process did not finish (a restart, a half-made one) is replaced.
type windowsBackend struct {
	px          *Proxmox
	cfg         WindowsConfig
	sizes       map[string]SizeConfig
	log         *slog.Logger
	now         func() time.Time
	poll        time.Duration     // between guest agent pings
	spawn       func(func())      // runs the spare's top-up: a goroutine, inline in tests
	spareFailed func()            // counts a top-up that failed
	env         map[string]string // the per-job variables (jit.json env); set before the first Create

	mu        sync.Mutex
	vmids     map[int]bool // vmids being created, maybe not yet listed
	lanes     map[int]bool // lanes being taken by a clone not yet tagged
	busy      map[int]bool // spares being claimed or destroyed
	ready     map[int]bool // spares this process finished
	topping   bool
	nextTopUp time.Time
}

const (
	roleJob   = "job"
	roleSpare = "spare"
	// The guest's inbox (packer/windows-ci/guest/ci-job-start.ps1): net.json, then jit.json.
	winInbox = `C:\ProgramData\eclean-ci\inbox\`
	// After a failed top-up, the next waits this long: a broken template must not be cloned every pass.
	spareBackoff = 5 * time.Minute
)

var errNoLane = errors.New("no free lane")

func NewWindowsBackend(px *Proxmox, cfg WindowsConfig, sizes map[string]SizeConfig, log *slog.Logger, spareFailed func()) *windowsBackend {
	return &windowsBackend{px: px, cfg: cfg, sizes: sizes, log: log, now: time.Now, poll: 3 * time.Second,
		spawn: func(f func()) { go f() }, spareFailed: spareFailed,
		vmids: map[int]bool{}, lanes: map[int]bool{}, busy: map[int]bool{}, ready: map[int]bool{}}
}

// pveResource is one guest of /cluster/resources: every VM and container the token can see.
type pveResource struct {
	VMID     int    `json:"vmid"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Template int    `json:"template"`
	Tags     string `json:"tags"`
}

// winDesc is what the manager writes into a clone's description:
// "ci-runner-manager created=<unix> runner=<name> size=<label> template=<vmid> role=job|spare".
type winDesc struct {
	ok       bool
	created  time.Time
	runner   string
	size     string
	template int
	role     string
}

func (b *windowsBackend) describe(runner, size string, tmpl int, role string) string {
	return fmt.Sprintf("%s created=%d runner=%s size=%s template=%d role=%s", descPrefix, b.now().Unix(), runner, size, tmpl, role)
}

func parseWinDesc(s string) winDesc {
	f := strings.Fields(s)
	if len(f) == 0 || f[0] != descPrefix {
		return winDesc{}
	}
	d := winDesc{ok: true}
	for _, kv := range f[1:] {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "created":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				d.created = time.Unix(n, 0)
			}
		case "runner":
			d.runner = v
		case "size":
			d.size = v
		case "template":
			d.template, _ = strconv.Atoi(v)
		case "role":
			d.role = v
		}
	}
	return d
}

// winVM is a clone the manager made, with what its config says.
type winVM struct {
	pveResource
	desc winDesc
	lane int // -1 when it has none
}

// winVMName is a clone's name: its runner's, or ci-win-<vmid> for a spare and when the runner's name could not be read.
func winVMName(runner string, vmid int) string {
	if runner == "" {
		return "ci-win-" + strconv.Itoa(vmid)
	}
	return runner
}

func laneOf(tags string) int {
	for _, t := range strings.FieldsFunc(tags, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		if n, ok := strings.CutPrefix(t, "lane-"); ok {
			if l, err := strconv.Atoi(n); err == nil {
				return l
			}
		}
	}
	return -1
}

func winTags(role string, lane int, size string) string {
	return fmt.Sprintf("ci-windows-%s;lane-%d;size-%s", role, lane, size)
}

func (b *windowsBackend) qemu(vmid int) string {
	return "/nodes/" + b.px.node + "/qemu/" + strconv.Itoa(vmid)
}

func (b *windowsBackend) inRange(vmid int) bool {
	return vmid >= b.cfg.VMIDStart && vmid <= b.cfg.VMIDEnd
}

func (b *windowsBackend) addrs(vmid int) (v4, v6 netip.Addr, err error) {
	return vmidAddrs(b.cfg.IPv4Base, b.cfg.IPv6Base, vmid-b.cfg.VMIDStart)
}

// scan lists every guest (containers too: the vmid range is shared) and reads the config of each clone in the range.
func (b *windowsBackend) scan(ctx context.Context) (all []pveResource, ours []winVM, err error) {
	if err := b.px.do(ctx, http.MethodGet, "/cluster/resources?type=vm", nil, &all); err != nil {
		return nil, nil, err
	}
	for _, r := range all {
		if r.Type != "qemu" || r.Template == 1 || !b.inRange(r.VMID) {
			continue
		}
		var cfg struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Tags        string `json:"tags"`
		}
		if err := b.px.do(ctx, http.MethodGet, b.qemu(r.VMID)+"/config", nil, &cfg); err != nil {
			if isNotFound(err) || isForbidden(err) {
				continue // destroyed since the list (the pool's token gets a 403 for it)
			}
			return nil, nil, err
		}
		d := parseWinDesc(cfg.Description)
		if !d.ok {
			continue // not the manager's (an operator's ci-windows-vm.py clone): only its lane counts
		}
		r.Name, r.Tags = cfg.Name, cfg.Tags
		ours = append(ours, winVM{pveResource: r, desc: d, lane: laneOf(cfg.Tags)})
	}
	sort.Slice(ours, func(i, j int) bool { return ours[i].VMID < ours[j].VMID })
	return all, ours, nil
}

// template is the one VM template carrying the tag (the weekly build alternates two slots and moves the tag).
func (b *windowsBackend) template(all []pveResource) (int, error) {
	var found []int
	for _, r := range all {
		if r.Type == "qemu" && r.Template == 1 && hasTag(r.Tags, b.cfg.TemplateTag) {
			found = append(found, r.VMID)
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("want exactly one VM template tagged %q, found %v", b.cfg.TemplateTag, found)
	}
	return found[0], nil
}

// reserve takes a free lane and the highest free vmid (the Linux backend takes the lowest).
func (b *windowsBackend) reserve(all []pveResource) (vmid, lane int, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	used, held := map[int]bool{}, map[int]bool{}
	for _, r := range all {
		used[r.VMID] = true
		if r.Type == "qemu" && r.Template != 1 && b.inRange(r.VMID) {
			if l := laneOf(r.Tags); l >= 0 {
				held[l] = true
			}
		}
	}
	lane = -1
	for l := range b.cfg.LaneHolders {
		if !held[l] && !b.lanes[l] {
			lane = l
			break
		}
	}
	if lane < 0 {
		return 0, 0, errNoLane
	}
	for id := b.cfg.VMIDEnd; id >= b.cfg.VMIDStart; id-- {
		if !used[id] && !b.vmids[id] {
			b.vmids[id], b.lanes[lane] = true, true
			return id, lane, nil
		}
	}
	return 0, 0, fmt.Errorf("no free vmid in %d-%d", b.cfg.VMIDStart, b.cfg.VMIDEnd)
}

func (b *windowsBackend) release(vmid, lane int) {
	b.mu.Lock()
	delete(b.vmids, vmid)
	delete(b.lanes, lane)
	b.mu.Unlock()
}

func (b *windowsBackend) Create(ctx context.Context, jit, sizeLabel string) (string, error) {
	if _, ok := b.sizes[sizeLabel]; !ok {
		return "", fmt.Errorf("unknown size %q", sizeLabel)
	}
	runner := runnerName(jit)
	all, ours, err := b.scan(ctx)
	if err != nil {
		return "", err
	}
	tmpl, err := b.template(all)
	if err != nil {
		return "", fmt.Errorf("template: %w", err)
	}
	defer b.topUp()
	if v := b.takeSpare(ours, tmpl, sizeLabel); v != nil {
		defer b.setBusy(v.VMID, false)
		if err := b.claim(ctx, *v, tmpl, jit, runner, sizeLabel); err != nil {
			return "", err
		}
		return strconv.Itoa(v.VMID), nil
	}
	vmid, lane, err := b.reserve(all)
	if err != nil {
		return "", err
	}
	defer b.release(vmid, lane)
	if err := b.build(ctx, tmpl, vmid, lane, sizeLabel, runner, roleJob); err != nil {
		return "", err
	}
	if err := b.deliver(ctx, vmid, jit); err != nil {
		return "", b.cleanup(ctx, vmid, winVMName(runner, vmid), fmt.Errorf("jit config: %w", err))
	}
	return strconv.Itoa(vmid), nil
}

// takeSpare marks a ready spare of the size, cloned from the current template, as being claimed.
func (b *windowsBackend) takeSpare(ours []winVM, tmpl int, size string) *winVM {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, v := range ours {
		if v.desc.role == roleSpare && v.desc.size == size && v.desc.template == tmpl && v.Status == "running" &&
			b.ready[v.VMID] && !b.busy[v.VMID] && v.lane >= 0 {
			b.busy[v.VMID] = true
			return &ours[i]
		}
	}
	return nil
}

func (b *windowsBackend) setBusy(vmid int, busy bool) {
	b.mu.Lock()
	if busy {
		b.busy[vmid] = true
	} else {
		delete(b.busy, vmid)
	}
	b.mu.Unlock()
}

// claim turns the spare into the runner's job VM (its name, description and tags in one change) and hands it the job.
func (b *windowsBackend) claim(ctx context.Context, v winVM, tmpl int, jit, runner, size string) error {
	name := winVMName(runner, v.VMID)
	if err := b.px.do(ctx, http.MethodPut, b.qemu(v.VMID)+"/config", url.Values{
		"name": {name}, "description": {b.describe(runner, size, tmpl, roleJob)}, "tags": {winTags(roleJob, v.lane, size)},
	}, nil); err != nil {
		return fmt.Errorf("claim spare %d: %w", v.VMID, err)
	}
	b.mu.Lock()
	delete(b.ready, v.VMID)
	b.mu.Unlock()
	b.log.Info("windows spare claimed", "id", v.VMID, "runner", runner)
	if err := b.deliver(ctx, v.VMID, jit); err != nil {
		return b.cleanup(ctx, v.VMID, name, fmt.Errorf("jit config: %w", err))
	}
	return nil
}

// build makes a booted clone with its network on a lane: a job's VM before its JIT config, or a spare. On error
// nothing is left behind.
func (b *windowsBackend) build(ctx context.Context, tmpl, vmid, lane int, size, runner, role string) error {
	spec := b.sizes[size]
	name := winVMName(runner, vmid)
	q, id := b.qemu(vmid), strconv.Itoa(vmid)
	v4, v6, err := b.addrs(vmid)
	if err != nil {
		return err
	}
	if err := b.px.clone(ctx, b.qemu(tmpl), url.Values{
		"newid": {id}, "name": {name}, "full": {"0"}, "pool": {b.cfg.Pool}, "description": {b.describe(runner, size, tmpl, role)},
	}); err != nil {
		return b.cleanup(ctx, vmid, name, fmt.Errorf("clone: %w", err))
	}
	// No balloon: a job's memory is its own. The tags replace the template's; ci-windows-* is what the host's KSM
	// timer looks for.
	if err := b.px.do(ctx, http.MethodPut, q+"/config", url.Values{
		"cores": {strconv.Itoa(spec.Cores)}, "memory": {strconv.Itoa(spec.MemoryMiB)}, "balloon": {"0"},
		"cpuunits": {strconv.Itoa(b.cfg.CPUUnits)}, "agent": {"enabled=1"}, "onboot": {"0"}, "tags": {winTags(role, lane, size)},
	}, nil); err != nil {
		return b.cleanup(ctx, vmid, name, fmt.Errorf("configure: %w", err))
	}
	if err := b.firewall(ctx, vmid, v4, v6); err != nil {
		return b.cleanup(ctx, vmid, name, fmt.Errorf("firewall: %w", err))
	}
	if err := b.px.task(ctx, http.MethodPost, b.qemu(b.cfg.LaneHolders[lane])+"/move_disk", url.Values{
		"disk": {"scsi0"}, "target-vmid": {id}, "target-disk": {"scsi1"},
	}); err != nil {
		return b.cleanup(ctx, vmid, name, fmt.Errorf("lane %d disk: %w", lane, err))
	}
	if err := b.px.task(ctx, http.MethodPost, q+"/status/start", url.Values{}); err != nil {
		return b.cleanup(ctx, vmid, name, fmt.Errorf("start: %w", err))
	}
	if err := b.waitAgent(ctx, vmid); err != nil {
		return b.cleanup(ctx, vmid, name, err)
	}
	// Static addresses: the ci VNet has no DHCP.
	net, _ := json.Marshal(map[string]any{
		"ip4": v4.String(), "prefix4": b.cfg.IPv4Prefix, "gw4": b.cfg.Gateway4,
		"ip6": v6.String(), "prefix6": b.cfg.IPv6Prefix, "gw6": b.cfg.Gateway6, "dns": b.cfg.DNS,
	})
	if err := b.put(ctx, vmid, "net.json", string(net)); err != nil {
		return b.cleanup(ctx, vmid, name, fmt.Errorf("network: %w", err))
	}
	return nil
}

// cleanup destroys a clone that failed half way, on its own context (the caller's may be what failed).
func (b *windowsBackend) cleanup(ctx context.Context, vmid int, name string, err error) error {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if derr := b.destroy(cctx, vmid, name, false); derr != nil && !errors.Is(derr, ErrGuestReplaced) {
		return fmt.Errorf("%w (and cleaning up %d failed: %v)", err, vmid, derr)
	}
	return err
}

// firewall replaces what the clone copied from the template's firewall (the build slot's ipset and rules, infra#240)
// with its own: both policies DROP, ipfilter on its two addresses, and the one group of the Windows job VMs.
func (b *windowsBackend) firewall(ctx context.Context, vmid int, v4, v6 netip.Addr) error {
	base := b.qemu(vmid) + "/firewall"
	var rules []struct {
		Pos int `json:"pos"`
	}
	if err := b.px.do(ctx, http.MethodGet, base+"/rules", nil, &rules); err != nil {
		return err
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].Pos > rules[j].Pos })
	for _, r := range rules {
		if err := b.px.do(ctx, http.MethodDelete, base+"/rules/"+strconv.Itoa(r.Pos), nil, nil); err != nil {
			return err
		}
	}
	var sets []struct {
		Name string `json:"name"`
	}
	if err := b.px.do(ctx, http.MethodGet, base+"/ipset", nil, &sets); err != nil {
		return err
	}
	for _, s := range sets {
		if s.Name == "ipfilter-net0" {
			if err := b.px.do(ctx, http.MethodDelete, base+"/ipset/ipfilter-net0?force=1", nil, nil); err != nil {
				return err
			}
		}
	}
	if err := b.px.do(ctx, http.MethodPut, base+"/options", url.Values{
		"enable": {"1"}, "dhcp": {"0"}, "ndp": {"1"}, "radv": {"0"}, "macfilter": {"1"}, "ipfilter": {"1"},
		"policy_in": {"DROP"}, "policy_out": {"DROP"}, "log_level_in": {"warning"}, "log_level_out": {"warning"},
	}, nil); err != nil {
		return err
	}
	if err := b.px.do(ctx, http.MethodPost, base+"/ipset", url.Values{
		"name": {"ipfilter-net0"}, "comment": {"The only source addresses net0 may send from"},
	}, nil); err != nil {
		return err
	}
	for _, a := range []netip.Addr{v4, v6} {
		if err := b.px.do(ctx, http.MethodPost, base+"/ipset/ipfilter-net0", url.Values{"cidr": {a.String()}}, nil); err != nil {
			return err
		}
	}
	return b.px.do(ctx, http.MethodPost, base+"/rules", url.Values{
		"type": {"group"}, "action": {b.cfg.FirewallGroup}, "enable": {"1"}, "comment": {"The Windows CI job VMs' rules"},
	}, nil)
}

func (b *windowsBackend) waitAgent(ctx context.Context, vmid int) error {
	ctx, cancel := context.WithTimeout(ctx, b.cfg.AgentTimeout.D())
	defer cancel()
	for {
		err := b.px.do(ctx, http.MethodPost, b.qemu(vmid)+"/agent/ping", url.Values{}, nil)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the guest agent did not answer in %s: %w", b.cfg.AgentTimeout.D(), err)
		case <-time.After(b.poll):
		}
	}
}

func (b *windowsBackend) put(ctx context.Context, vmid int, file, content string) error {
	return b.px.do(ctx, http.MethodPost, b.qemu(vmid)+"/agent/file-write", url.Values{
		"file": {winInbox + file}, "content": {content},
	}, nil)
}

// deliver hands the guest its job; ci-job-run.ps1 starts the runner with it. env is the config's job_env.
func (b *windowsBackend) deliver(ctx context.Context, vmid int, jit string) error {
	env := b.env
	if env == nil {
		env = map[string]string{}
	}
	body, _ := json.Marshal(map[string]any{"jitconfig": jit, "env": env})
	return b.put(ctx, vmid, "jit.json", string(body))
}

// destroy stops a clone, gives its lane's cache disk back to the holder and destroys it, but only while it is still the
// guest called name (and, with spareOnly, still a spare): ids are reused. A clone that is gone is not an error. A disk
// that can't go back keeps the clone: destroying it would delete the lane's cache.
func (b *windowsBackend) destroy(ctx context.Context, vmid int, name string, spareOnly bool) error {
	q := b.qemu(vmid)
	var cfg struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Tags        string `json:"tags"`
		SCSI1       string `json:"scsi1"`
	}
	if gone, err := b.px.readConfig(ctx, q, b.cfg.Pool, vmid, &cfg); gone || err != nil {
		return err
	}
	if cfg.Name != name {
		return fmt.Errorf("%w: %d is %q, not %q", ErrGuestReplaced, vmid, cfg.Name, name)
	}
	if spareOnly && parseWinDesc(cfg.Description).role != roleSpare {
		return fmt.Errorf("%w: %d is no longer a spare", ErrGuestReplaced, vmid)
	}
	var st struct {
		Status string `json:"status"`
	}
	if err := b.px.do(ctx, http.MethodGet, q+"/status/current", nil, &st); err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	if st.Status != "stopped" {
		if err := b.px.task(ctx, http.MethodPost, q+"/status/stop", url.Values{}); err != nil {
			return fmt.Errorf("stop: %w", err)
		}
	}
	if cfg.SCSI1 != "" {
		lane := laneOf(cfg.Tags)
		if lane < 0 || lane >= len(b.cfg.LaneHolders) {
			return fmt.Errorf("%d holds a cache disk but no known lane tag (%q): left for an operator", vmid, cfg.Tags)
		}
		if err := b.px.task(ctx, http.MethodPost, q+"/move_disk", url.Values{
			"disk": {"scsi1"}, "target-vmid": {strconv.Itoa(b.cfg.LaneHolders[lane])}, "target-disk": {"scsi0"},
		}); err != nil {
			return fmt.Errorf("return lane %d disk: %w", lane, err)
		}
	}
	if err := b.px.task(ctx, http.MethodDelete, q+"?purge=1&destroy-unreferenced-disks=1", nil); err != nil && !isNotFound(err) {
		if isWarnings(err) {
			var c struct{}
			if gone, lerr := b.px.readConfig(ctx, q, b.cfg.Pool, vmid, &c); lerr == nil && gone {
				return nil
			}
		}
		return fmt.Errorf("destroy: %w", err)
	}
	return nil
}

func (b *windowsBackend) Reap(ctx context.Context, id, name string) error {
	vmid, err := strconv.Atoi(id)
	if err != nil || !b.inRange(vmid) {
		return fmt.Errorf("%q is not one of the job VMs", id)
	}
	return b.destroy(ctx, vmid, winVMName(name, vmid), false)
}

// List reports the job VMs (not the spare) and starts a spare top-up.
func (b *windowsBackend) List(ctx context.Context) ([]Instance, error) {
	_, ours, err := b.scan(ctx)
	if err != nil {
		return nil, err
	}
	b.topUp()
	out := make([]Instance, 0, len(ours))
	for _, v := range ours {
		if v.desc.role == roleSpare {
			continue
		}
		out = append(out, Instance{ID: strconv.Itoa(v.VMID), Name: v.desc.runner, Created: v.desc.created})
	}
	return out, nil
}

// topUp keeps the warm spare in the background: one top-up at a time, and none for a while after one failed.
func (b *windowsBackend) topUp() {
	b.mu.Lock()
	if b.topping || b.now().Before(b.nextTopUp) {
		b.mu.Unlock()
		return
	}
	b.topping = true
	b.mu.Unlock()
	b.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		err := b.spare(ctx)
		b.mu.Lock()
		b.topping = false
		if err != nil {
			b.nextTopUp = b.now().Add(spareBackoff)
		}
		b.mu.Unlock()
		if err != nil {
			b.log.Error("windows spare failed", "error", err)
			b.spareFailed()
		}
	})
}

// spare replaces a spare that is stopped, too old, of another size or template, or not this process's, and makes one
// when none is left and a lane is free.
func (b *windowsBackend) spare(ctx context.Context) error {
	all, ours, err := b.scan(ctx)
	if err != nil {
		return err
	}
	tmpl, terr := b.template(all)
	have, reaped := false, false
	for _, v := range ours {
		if v.desc.role != roleSpare {
			continue
		}
		stale := v.Status != "running" || v.desc.size != b.cfg.SpareSize || (terr == nil && v.desc.template != tmpl) ||
			b.now().Sub(v.desc.created) > b.cfg.SpareMaxAge.D()
		b.mu.Lock()
		busy := b.busy[v.VMID]
		stale = stale || !b.ready[v.VMID]
		if !busy && stale {
			b.busy[v.VMID] = true
		}
		b.mu.Unlock()
		if busy {
			continue // being claimed
		}
		if !stale {
			have = true
			continue
		}
		err := b.destroy(ctx, v.VMID, winVMName("", v.VMID), true)
		b.mu.Lock()
		delete(b.busy, v.VMID)
		delete(b.ready, v.VMID)
		b.mu.Unlock()
		if err != nil && !errors.Is(err, ErrGuestReplaced) {
			return fmt.Errorf("replace spare %d: %w", v.VMID, err)
		}
		b.log.Info("windows spare replaced", "id", v.VMID)
		reaped = true
	}
	if have || b.cfg.SpareSize == "" {
		return nil
	}
	if terr != nil {
		return fmt.Errorf("template: %w", terr)
	}
	if reaped {
		if all, _, err = b.scan(ctx); err != nil {
			return err
		}
	}
	vmid, lane, err := b.reserve(all)
	if errors.Is(err, errNoLane) {
		return nil // every lane is in a job: the next reap frees one
	}
	if err != nil {
		return err
	}
	defer b.release(vmid, lane)
	if err := b.build(ctx, tmpl, vmid, lane, b.cfg.SpareSize, "", roleSpare); err != nil {
		return fmt.Errorf("spare: %w", err)
	}
	b.mu.Lock()
	b.ready[vmid] = true
	b.mu.Unlock()
	b.log.Info("windows spare ready", "id", vmid, "lane", lane)
	return nil
}
