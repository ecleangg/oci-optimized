package main

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// fakeVM is a QEMU guest of the fake Proxmox: what the Windows backend reads and changes.
type fakeVM struct {
	status    string
	cfg       map[string]string // name, description, tags, template, pool, scsi0, scsi1, cores, ...
	fw        map[string]string
	ipsets    map[string][]string
	rules     []url.Values
	files     map[string]string // written through the guest agent
	agentWait int               // pings that fail after a start before the agent answers
}

// addWindows adds the Windows template slots (9990 current, 9991 the other) with the build slot's firewall that a
// clone copies, and the three lane holders with their cache disks.
func (f *fakePVE) addWindows() {
	f.vms = map[int]*fakeVM{}
	slot := func(id int, tags string) *fakeVM {
		return &fakeVM{status: "stopped",
			cfg: map[string]string{"name": fmt.Sprintf("windows-ci-%d", id), "template": "1", "tags": tags, "pool": "ci-templates",
				"scsi0": fmt.Sprintf("local-zfs:base-%d-disk-1,size=80G", id)},
			fw:     map[string]string{"enable": "1"},
			ipsets: map[string][]string{"ipfilter-net0": {"10.103.99.90", "fdec:1e:ca:103::9990"}},
			rules: []url.Values{
				{"type": {"in"}, "action": {"ACCEPT"}, "dport": {"22"}, "source": {"+dc/app_deploy-runner"}},
				{"type": {"group"}, "action": {"ci_windows_job"}},
				{"type": {"in"}, "action": {"DROP"}},
				{"type": {"out"}, "action": {"DROP"}},
			}}
	}
	f.vms[9990] = slot(9990, "ci-windows;ci-windows-current;ci-windows-template")
	f.vms[9991] = slot(9991, "ci-windows;ci-windows-template")
	for l := range 3 {
		id := 9980 + l
		f.vms[id] = &fakeVM{status: "stopped", cfg: map[string]string{"name": fmt.Sprintf("ci-win-lane-%d", l),
			"tags": fmt.Sprintf("ci-windows-lane;lane-%d", l), "pool": "ci-jobs", "scsi0": fmt.Sprintf("local-zfs:vm-%d-disk-0,size=120G", id)}}
	}
}

func (f *fakePVE) resourcesLocked(w http.ResponseWriter) {
	out := []map[string]any{}
	for id, c := range f.cts {
		tmpl, _ := strconv.Atoi(c.cfg["template"])
		out = append(out, map[string]any{"vmid": id, "type": "lxc", "name": c.cfg["hostname"], "status": c.status, "template": tmpl, "tags": c.cfg["tags"]})
	}
	for id, v := range f.vms {
		tmpl, _ := strconv.Atoi(v.cfg["template"])
		out = append(out, map[string]any{"vmid": id, "type": "qemu", "name": v.cfg["name"], "status": v.status, "template": tmpl, "tags": v.cfg["tags"]})
	}
	f.reply(w, out)
}

// vmWith finds the guest holding a disk volume (to tell a lane's cache disk apart from a clone's own).
func (f *fakePVE) vmWith(volume string) (int, string) {
	for id, v := range f.vms {
		for _, d := range []string{"scsi0", "scsi1"} {
			if strings.HasPrefix(v.cfg[d], volume+",") {
				return id, d
			}
		}
	}
	return 0, ""
}

func (f *fakePVE) qemuLocked(w http.ResponseWriter, r *http.Request, parts []string, form url.Values) {
	id, _ := strconv.Atoi(parts[1])
	vm := f.vms[id]
	rest := strings.Join(parts[2:], "/")
	bad := func(format string, a ...any) {
		http.Error(w, fmt.Sprintf(format, a...), http.StatusInternalServerError)
	}
	if f.denied(w, id, vm != nil) {
		return
	}
	switch {
	case rest == "clone" && r.Method == http.MethodPost:
		f.cloned = append(f.cloned, id)
		newid, _ := strconv.Atoi(form.Get("newid"))
		if vm == nil || vm.cfg["template"] != "1" {
			bad("not a template")
			return
		}
		if f.vms[newid] != nil || f.cts[newid] != nil {
			bad("unable to create VM %d: config file already exists", newid)
			return
		}
		upid, refused := f.lockClone(id, "VM")
		if refused != "" {
			bad("%s", refused)
			return
		}
		c := &fakeVM{status: "stopped", cfg: map[string]string{
			"name": form.Get("name"), "description": form.Get("description"), "pool": form.Get("pool"), "full": form.Get("full"),
			"tags": vm.cfg["tags"], "scsi0": fmt.Sprintf("local-zfs:base-%d-disk-1/vm-%d-disk-0,size=80G", id, newid),
		}, fw: map[string]string{}, ipsets: map[string][]string{}, files: map[string]string{}, agentWait: 2}
		// Proxmox copies <template>.fw to the clone (infra#240).
		for k, v := range vm.fw {
			c.fw[k] = v
		}
		for k, v := range vm.ipsets {
			c.ipsets[k] = append([]string(nil), v...)
		}
		c.rules = append([]url.Values(nil), vm.rules...)
		f.vms[newid] = c
		f.reply(w, upid)
	case vm == nil:
		bad("Configuration file 'nodes/pve1/qemu-server/%d.conf' does not exist", id)
	case rest == "config" && r.Method == http.MethodGet:
		f.reply(w, vm.cfg)
	case rest == "config" && r.Method == http.MethodPut:
		for k := range form {
			vm.cfg[k] = form.Get(k)
		}
		f.reply(w, nil)
	case rest == "firewall/options" && r.Method == http.MethodPut:
		vm.fw = map[string]string{}
		for k := range form {
			vm.fw[k] = form.Get(k)
		}
		f.reply(w, nil)
	case rest == "firewall/rules" && r.Method == http.MethodGet:
		out := []map[string]any{}
		for i, ru := range vm.rules {
			out = append(out, map[string]any{"pos": i, "type": ru.Get("type"), "action": ru.Get("action")})
		}
		f.reply(w, out)
	case rest == "firewall/rules" && r.Method == http.MethodPost:
		vm.rules = append([]url.Values{form}, vm.rules...) // a new rule goes on top
		f.reply(w, nil)
	case strings.HasPrefix(rest, "firewall/rules/") && r.Method == http.MethodDelete:
		pos, err := strconv.Atoi(parts[4])
		if err != nil || pos >= len(vm.rules) {
			bad("no rule at %s", parts[4])
			return
		}
		vm.rules = append(vm.rules[:pos], vm.rules[pos+1:]...)
		f.reply(w, nil)
	case rest == "firewall/ipset" && r.Method == http.MethodGet:
		out := []map[string]any{}
		for n := range vm.ipsets {
			out = append(out, map[string]any{"name": n})
		}
		f.reply(w, out)
	case rest == "firewall/ipset" && r.Method == http.MethodPost:
		if _, ok := vm.ipsets[form.Get("name")]; ok {
			bad("IPSet '%s' already exists", form.Get("name"))
			return
		}
		vm.ipsets[form.Get("name")] = []string{}
		f.reply(w, nil)
	case strings.HasPrefix(rest, "firewall/ipset/") && r.Method == http.MethodPost:
		vm.ipsets[parts[4]] = append(vm.ipsets[parts[4]], form.Get("cidr"))
		f.reply(w, nil)
	case strings.HasPrefix(rest, "firewall/ipset/") && r.Method == http.MethodDelete:
		if len(vm.ipsets[parts[4]]) > 0 && r.URL.Query().Get("force") != "1" {
			bad("IPSet '%s' is not empty", parts[4])
			return
		}
		delete(vm.ipsets, parts[4])
		f.reply(w, nil)
	case rest == "move_disk" && r.Method == http.MethodPost:
		to, _ := strconv.Atoi(form.Get("target-vmid"))
		disk, tdisk := form.Get("disk"), form.Get("target-disk")
		target := f.vms[to]
		switch {
		case vm.cfg[disk] == "":
			bad("disk '%s' does not exist", disk)
		case target == nil || target.cfg[tdisk] != "":
			bad("target %d %s is missing or in use", to, tdisk)
		case vm.status != "stopped" || target.status != "stopped":
			bad("a disk moves between stopped guests only")
		default:
			target.cfg[tdisk] = vm.cfg[disk]
			delete(vm.cfg, disk)
			f.reply(w, "UPID:pve1:qmmove")
		}
	case rest == "status/start":
		vm.status = "running"
		f.reply(w, "UPID:pve1:qmstart")
	case rest == "status/stop":
		vm.status = "stopped"
		f.reply(w, "UPID:pve1:qmstop")
	case rest == "status/current":
		f.reply(w, map[string]string{"status": vm.status})
	case rest == "agent/ping":
		if vm.status != "running" || vm.agentWait > 0 {
			vm.agentWait--
			bad("QEMU guest agent is not running")
			return
		}
		f.reply(w, map[string]any{})
	case rest == "agent/file-write":
		if vm.status != "running" {
			bad("VM %d is not running", id)
			return
		}
		vm.files[form.Get("file")] = form.Get("content")
		f.reply(w, nil)
	case rest == "" && r.Method == http.MethodDelete:
		if vm.status == "running" {
			bad("VM %d is running - destroy failed", id)
			return
		}
		for _, d := range []string{"scsi0", "scsi1"} {
			if strings.Contains(vm.cfg[d], "vm-998") {
				f.t.Errorf("fake PVE: destroying %d deletes a lane's cache disk %s", id, vm.cfg[d])
			}
		}
		delete(f.vms, id)
		f.reply(w, "UPID:pve1:qmdestroy")
	default:
		f.t.Errorf("fake PVE: unexpected %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}
}

// clones lists the Windows clones' vmids (60000 and up).
func (f *fakePVE) clones() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int
	for id := range f.vms {
		if id >= 60000 {
			out = append(out, id)
		}
	}
	sort.Ints(out)
	return out
}

func (f *fakePVE) vm(id int) *fakeVM {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.vms[id]
}
