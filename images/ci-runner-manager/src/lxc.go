package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// lxcBackend runs each job in a ZFS linked clone of the ci_template (plan §3.13, D21): unprivileged like the
// template (nesting and keyctl for the in-guest Docker are the template's, P8-2; the clone inherits them and
// the manager sets none), a hard memory cap per size, no swap, low cpuunits. The toolcache bind mount is the template's raw lxc.mount.entry,
// which a clone copies: the manager sets no mp0 or mount of its own. The clone lives in the Proxmox
// pool the manager's token is limited to, so the token can touch nothing else.
type lxcBackend struct {
	px    *Proxmox
	cfg   LXCConfig
	sizes map[string]SizeConfig
	mail  *Mailbox
	now   func() time.Time

	mu       sync.Mutex
	reserved map[int]bool // vmids being created, not yet visible in the list

	starts     chan struct{} // slots for starts at once
	startGrace time.Duration // how long a start that lost track of its container waits to see it running
	startPoll  time.Duration
}

// lxcStarts is how many containers start at once: a burst of starts on a loaded host is what makes a start task lose
// track of its container (below).
const lxcStarts = 3

func NewLXCBackend(px *Proxmox, cfg LXCConfig, sizes map[string]SizeConfig, mail *Mailbox) Backend {
	return &lxcBackend{px: px, cfg: cfg, sizes: sizes, mail: mail, now: time.Now, reserved: map[int]bool{},
		starts: make(chan struct{}, lxcStarts), startGrace: 30 * time.Second, startPoll: time.Second}
}

// start starts the container. On a loaded host the start task can look for the container's PID before lxc-start has
// made it and fail "unable to get PID for CT <id> (not running?)" while the container comes up a moment later: that
// one counts as started once status/current says running within startGrace.
func (b *lxcBackend) start(ctx context.Context, id string) error {
	select {
	case b.starts <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-b.starts }()
	path := "/nodes/" + b.px.node + "/lxc/" + id + "/status/"
	err := b.px.task(ctx, http.MethodPost, path+"start", url.Values{})
	var te *taskError
	if !errors.As(err, &te) || !strings.Contains(te.ExitStatus, "unable to get PID") {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, b.startGrace)
	defer cancel()
	for {
		var st struct {
			Status string `json:"status"`
		}
		if b.px.do(wctx, http.MethodGet, path+"current", nil, &st) == nil && st.Status == "running" {
			return nil
		}
		select {
		case <-wctx.Done():
			return fmt.Errorf("%w (and not running %s later)", err, b.startGrace)
		case <-time.After(b.startPoll):
		}
	}
}

type lxcListed struct {
	VMID     int    `json:"vmid"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Template int    `json:"template"`
	Tags     string `json:"tags"`
}

// listAll is every container the token can see: the job pool's, and nothing else.
func (b *lxcBackend) listAll(ctx context.Context) ([]lxcListed, error) {
	var all []lxcListed
	if err := b.px.do(ctx, http.MethodGet, "/nodes/"+b.px.node+"/lxc", nil, &all); err != nil {
		return nil, err
	}
	return all, nil
}

func hasTag(tags, want string) bool {
	for _, t := range strings.FieldsFunc(tags, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		if t == want {
			return true
		}
	}
	return false
}

// resolveTemplate finds the current golden template: exactly one container of the job pool that is a template and
// carries the tag (the template build alternates two slots and moves the tag to the new one, because a template
// with linked clones cannot be rebuilt in place). Anything else is an error, so a half-finished rebuild or a stray
// tag makes no clone.
func (b *lxcBackend) resolveTemplate(ctx context.Context) (int, error) {
	all, err := b.listAll(ctx)
	if err != nil {
		return 0, err
	}
	var found []int
	for _, c := range all {
		if c.Template == 1 && hasTag(c.Tags, b.cfg.TemplateTag) {
			found = append(found, c.VMID)
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("want exactly one template tagged %q in pool %s, found %v", b.cfg.TemplateTag, b.cfg.Pool, found)
	}
	var pool struct {
		Members []struct {
			VMID int `json:"vmid"`
		} `json:"members"`
	}
	if err := b.px.do(ctx, http.MethodGet, "/pools/"+url.PathEscape(b.cfg.Pool), nil, &pool); err != nil {
		return 0, err
	}
	for _, m := range pool.Members {
		if m.VMID == found[0] {
			return found[0], nil
		}
	}
	return 0, fmt.Errorf("template %d (tagged %q) is not in pool %s", found[0], b.cfg.TemplateTag, b.cfg.Pool)
}

func (b *lxcBackend) list(ctx context.Context) ([]lxcListed, error) {
	all, err := b.listAll(ctx)
	if err != nil {
		return nil, err
	}
	var ours []lxcListed
	for _, c := range all {
		if c.VMID >= b.cfg.VMIDStart && c.VMID <= b.cfg.VMIDEnd {
			ours = append(ours, c)
		}
	}
	return ours, nil
}

// allocate reserves the lowest free vmid of the range.
func (b *lxcBackend) allocate(ctx context.Context) (int, error) {
	used, err := b.list(ctx)
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	taken := map[int]bool{}
	for _, c := range used {
		taken[c.VMID] = true
	}
	for id := b.cfg.VMIDStart; id <= b.cfg.VMIDEnd; id++ {
		if !taken[id] && !b.reserved[id] {
			b.reserved[id] = true
			return id, nil
		}
	}
	return 0, fmt.Errorf("no free vmid in %d-%d", b.cfg.VMIDStart, b.cfg.VMIDEnd)
}

func (b *lxcBackend) release(id int) {
	b.mu.Lock()
	delete(b.reserved, id)
	b.mu.Unlock()
}

// addrs derives the clone's addresses from its vmid: index n = vmid - start, host number n+1 in both ranges
// (10.103.100.0/22 and fdec:1e:ca:103:100::/80 for vmids 60000-60999, plan §3.3).
func (b *lxcBackend) addrs(vmid int) (v4, v6 netip.Addr, err error) {
	return vmidAddrs(b.cfg.IPv4Base, b.cfg.IPv6Base, vmid-b.cfg.VMIDStart)
}

// vmidAddrs is the mapping both backends share: index i (vmid - start) is host number i+1 after each base.
func vmidAddrs(ipv4Base, ipv6Base string, i int) (v4, v6 netip.Addr, err error) {
	n := uint64(i) + 1
	base4, err := netip.ParseAddr(ipv4Base)
	if err != nil {
		return
	}
	base6, err := netip.ParseAddr(ipv6Base)
	if err != nil {
		return
	}
	a4 := base4.As4()
	sum := (uint64(a4[2])<<8 | uint64(a4[3])) + n
	a4[2], a4[3] = byte(sum>>8), byte(sum)
	a6 := base6.As16()
	low := uint64(0)
	for _, x := range a6[8:] {
		low = low<<8 | uint64(x)
	}
	low += n
	for i := 15; i >= 8; i-- {
		a6[i] = byte(low)
		low >>= 8
	}
	return netip.AddrFrom4(a4), netip.AddrFrom16(a6), nil
}

var runnerNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// runnerName reads the runner's name out of a JIT config (base64 of a JSON object whose ".runner" member is
// base64 of the runner's settings, with "agentName"), to name the clone after its runner and find it again after a
// restart. "" when the format is not what is expected: the clone is then named by its vmid.
func runnerName(jit string) string {
	var outer map[string]string
	raw, err := base64.StdEncoding.DecodeString(jit)
	if err != nil || json.Unmarshal(raw, &outer) != nil {
		return ""
	}
	inner, err := base64.StdEncoding.DecodeString(outer[".runner"])
	if err != nil {
		return ""
	}
	var r struct {
		AgentName string `json:"agentName"`
	}
	if json.Unmarshal([]byte(strings.TrimPrefix(string(inner), "\xef\xbb\xbf")), &r) != nil {
		return ""
	}
	if n := strings.ToLower(r.AgentName); runnerNameRE.MatchString(n) {
		return n
	}
	return ""
}

const descPrefix = "ci-runner-manager"

func (b *lxcBackend) Create(ctx context.Context, jit, sizeLabel string) (string, error) {
	size, ok := b.sizes[sizeLabel]
	if !ok {
		return "", fmt.Errorf("unknown size %q", sizeLabel)
	}
	tmpl, err := b.resolveTemplate(ctx)
	if err != nil {
		return "", fmt.Errorf("template: %w", err)
	}
	vmid, err := b.allocate(ctx)
	if err != nil {
		return "", err
	}
	defer b.release(vmid)
	v4, v6, err := b.addrs(vmid)
	if err != nil {
		return "", err
	}
	name := runnerName(jit)
	node := "/nodes/" + b.px.node + "/lxc/"
	id := strconv.Itoa(vmid)

	fail := func(err error) (string, error) {
		// The caller's context may be what failed: clean up on our own.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		b.mail.Forget(v4, v6)
		if derr := b.Reap(cctx, id, name); derr != nil && !errors.Is(derr, ErrGuestReplaced) {
			err = fmt.Errorf("%w (and cleaning up %s failed: %v)", err, id, derr)
		}
		return "", err
	}

	desc := fmt.Sprintf("%s created=%d runner=%s size=%s", descPrefix, b.now().Unix(), name, sizeLabel)
	if err := b.px.clone(ctx, node+strconv.Itoa(tmpl), url.Values{
		"newid": {id}, "hostname": {cloneHostname(name, vmid)}, "pool": {b.cfg.Pool}, "full": {"0"}, "description": {desc},
	}); err != nil {
		return fail(fmt.Errorf("clone: %w", err))
	}
	net0 := fmt.Sprintf("name=eth0,bridge=%s,firewall=1,ip=%s/%d,gw=%s,ip6=%s/%d,gw6=%s",
		b.cfg.Bridge, v4, b.cfg.IPv4Prefix, b.cfg.Gateway4, v6, b.cfg.IPv6Prefix, b.cfg.Gateway6)
	if err := b.px.do(ctx, http.MethodPut, node+id+"/config", url.Values{
		"cores": {strconv.Itoa(size.Cores)}, "memory": {strconv.Itoa(size.MemoryMiB)}, "swap": {"0"},
		"cpuunits": {strconv.Itoa(b.cfg.CPUUnits)}, "net0": {net0}, "tags": {"ci;" + sizeLabel},
		"onboot": {"0"}, "protection": {"0"},
	}, nil); err != nil {
		return fail(fmt.Errorf("configure: %w", err))
	}
	if g := b.cfg.FirewallGroup; g != "" {
		if err := b.px.do(ctx, http.MethodPut, node+id+"/firewall/options", url.Values{
			"enable": {"1"}, "policy_in": {"DROP"}, "policy_out": {"DROP"}, "ipfilter": {"1"}, "macfilter": {"1"},
		}, nil); err != nil {
			return fail(fmt.Errorf("firewall options: %w", err))
		}
		if err := b.px.do(ctx, http.MethodPost, node+id+"/firewall/rules", url.Values{
			"type": {"group"}, "action": {g}, "enable": {"1"},
		}, nil); err != nil {
			return fail(fmt.Errorf("firewall group: %w", err))
		}
	}
	b.mail.Deposit(jit, v4, v6)
	if err := b.start(ctx, id); err != nil {
		return fail(fmt.Errorf("start: %w", err))
	}
	return id, nil
}

// cloneHostname is what a clone is named: its runner, or ci-<vmid> when the runner's name could not be read.
func cloneHostname(name string, vmid int) string {
	if name == "" {
		return "ci-" + strconv.Itoa(vmid)
	}
	return name
}

// lookup reads a guest's hostname, or says it no longer exists (or never did: a clone that failed is outside the pool).
func (b *lxcBackend) lookup(ctx context.Context, vmid int) (host string, gone bool, err error) {
	var cfg struct {
		Hostname string `json:"hostname"`
	}
	gone, err = b.px.readConfig(ctx, "/nodes/"+b.px.node+"/lxc/"+strconv.Itoa(vmid), b.cfg.Pool, vmid, &cfg)
	return cfg.Hostname, gone, err
}

func (b *lxcBackend) Reap(ctx context.Context, id, name string) error {
	vmid, err := strconv.Atoi(id)
	if err != nil || vmid < b.cfg.VMIDStart || vmid > b.cfg.VMIDEnd {
		return fmt.Errorf("%q is not one of the job containers", id)
	}
	if v4, v6, err := b.addrs(vmid); err == nil {
		b.mail.Forget(v4, v6)
	}
	// Before every destroy, retries included: a vmid freed by an earlier attempt may be a new job's by now.
	host, gone, err := b.lookup(ctx, vmid)
	if err != nil {
		return err
	}
	if gone {
		return nil
	}
	if want := cloneHostname(name, vmid); host != want {
		return fmt.Errorf("%w: %s is %q, not %q", ErrGuestReplaced, id, host, want)
	}
	node := "/nodes/" + b.px.node + "/lxc/" + id
	var st struct {
		Status string `json:"status"`
	}
	if err := b.px.do(ctx, http.MethodGet, node+"/status/current", nil, &st); err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	if st.Status == "running" {
		// One that stopped since the status read is stopped all the same.
		var ae *apiError
		if err := b.px.task(ctx, http.MethodPost, node+"/status/stop", url.Values{}); err != nil &&
			!(errors.As(err, &ae) && strings.Contains(ae.Msg, "not running")) {
			return fmt.Errorf("stop: %w", err)
		}
	}
	if err := b.px.task(ctx, http.MethodDelete, node+"?purge=1&destroy-unreferenced-disks=1", nil); err != nil && !isNotFound(err) {
		// Destroyed, with warnings: the guest being gone is what counts.
		if isWarnings(err) {
			if _, gone, lerr := b.lookup(ctx, vmid); lerr == nil && gone {
				return nil
			}
		}
		return fmt.Errorf("destroy: %w", err)
	}
	return nil
}

var descRE = regexp.MustCompile(`^` + descPrefix + ` created=(\d+) runner=(\S*)`)

func (b *lxcBackend) List(ctx context.Context) ([]Instance, error) {
	ours, err := b.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Instance, 0, len(ours))
	for _, c := range ours {
		in := Instance{ID: strconv.Itoa(c.VMID)}
		var cfg struct {
			Description string `json:"description"`
		}
		if err := b.px.do(ctx, http.MethodGet, "/nodes/"+b.px.node+"/lxc/"+in.ID+"/config", nil, &cfg); err != nil {
			if isNotFound(err) || isForbidden(err) {
				continue // destroyed since the list (the pool's token gets a 403 for it)
			}
			return nil, err
		}
		if m := descRE.FindStringSubmatch(cfg.Description); m != nil {
			if s, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				in.Created = time.Unix(s, 0)
			}
			in.Name = m[2]
		}
		out = append(out, in)
	}
	return out, nil
}
