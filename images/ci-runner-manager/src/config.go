package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Duration is a JSON string such as "90s" or "6h".
type Duration time.Duration

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("a duration is a string such as \"90s\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func (d Duration) D() time.Duration { return time.Duration(d) }

type Config struct {
	GitHub   GitHubConfig             `json:"github"`
	Proxmox  ProxmoxConfig            `json:"proxmox"`
	LXC      LXCConfig                `json:"lxc"`
	Windows  WindowsConfig            `json:"windows"`
	Sizes    map[string]SizeConfig    `json:"sizes"`
	Backends map[string]BackendConfig `json:"backends"`
	Pools    []PoolConfig             `json:"pools"`
	Reaper   ReaperConfig             `json:"reaper"`
	// JobEnv is handed to every job guest (the Linux container's job.env, the Windows jit.json env): the cache
	// server's URL, sccache's settings. JobEnvFiles names variables whose value is a secret file's content (the
	// sccache key). A file's value wins over the same name in JobEnv.
	JobEnv      map[string]string `json:"job_env"`
	JobEnvFiles map[string]string `json:"job_env_files"`
	Listen      ListenConfig      `json:"listen"`
}

type GitHubConfig struct {
	OrgURL            string `json:"org_url"`
	AppClientID       string `json:"app_client_id"`
	AppInstallationID int64  `json:"app_installation_id"`
	AppKeyFile        string `json:"app_key_file"`
	RunnerGroup       string `json:"runner_group"`
}

type ProxmoxConfig struct {
	URL         string   `json:"url"`
	Node        string   `json:"node"`
	TokenFile   string   `json:"token_file"`
	CAFile      string   `json:"ca_file"`
	ServerName  string   `json:"server_name"`
	TaskTimeout Duration `json:"task_timeout"`
}

// LXCConfig describes the Linux job containers (plan §3.13: ZFS clones of the ci_template, one job each).
type LXCConfig struct {
	TemplateTag   string   `json:"template_tag"` // tags the one current template in Pool (default ci-current)
	Pool          string   `json:"pool"`
	VMIDStart     int      `json:"vmid_start"`
	VMIDEnd       int      `json:"vmid_end"`
	Bridge        string   `json:"bridge"`
	IPv4Base      string   `json:"ipv4_base"`
	IPv4Prefix    int      `json:"ipv4_prefix"`
	Gateway4      string   `json:"gateway4"`
	IPv6Base      string   `json:"ipv6_base"`
	IPv6Prefix    int      `json:"ipv6_prefix"`
	Gateway6      string   `json:"gateway6"`
	CPUUnits      int      `json:"cpuunits"`
	FirewallGroup string   `json:"firewall_group"`
	MailboxTTL    Duration `json:"mailbox_ttl"`
}

// WindowsConfig describes the Windows job VMs (P8-4, infra's docs/runbooks/ci-windows.md): linked clones of the Packer
// template, one job each, a persistent cache disk per lane and one warm spare. The vmid range and the address mapping
// are the Linux containers' (the two share them: Linux takes the lowest free vmid, Windows the highest).
type WindowsConfig struct {
	TemplateTag   string   `json:"template_tag"` // tags the one current template (default ci-windows-current)
	Pool          string   `json:"pool"`
	VMIDStart     int      `json:"vmid_start"`
	VMIDEnd       int      `json:"vmid_end"`
	IPv4Base      string   `json:"ipv4_base"`
	IPv4Prefix    int      `json:"ipv4_prefix"`
	Gateway4      string   `json:"gateway4"`
	IPv6Base      string   `json:"ipv6_base"`
	IPv6Prefix    int      `json:"ipv6_prefix"`
	Gateway6      string   `json:"gateway6"`
	DNS           []string `json:"dns"`
	CPUUnits      int      `json:"cpuunits"`
	FirewallGroup string   `json:"firewall_group"`
	LaneHolders   []int    `json:"lane_holders"` // stopped VMs that own the lanes' cache disks (scsi0) between jobs
	SpareSize     string   `json:"spare_size"`   // the warm spare's size; "" keeps none
	SpareMaxAge   Duration `json:"spare_max_age"`
	AgentTimeout  Duration `json:"agent_timeout"` // a new clone's boot, until its guest agent answers
}

type SizeConfig struct {
	Cores     int `json:"cores"`
	MemoryMiB int `json:"memory_mib"`
}

type BackendConfig struct {
	Type     string `json:"type"` // lxc | windows
	MaxTotal int    `json:"max_total"`
}

type PoolConfig struct {
	Name       string   `json:"name"`
	Backend    string   `json:"backend"`
	Size       string   `json:"size"`
	Labels     []string `json:"labels"`
	MaxRunners int      `json:"max_runners"`
	WorkFolder string   `json:"work_folder"` // the runner's work folder; "" is `_work` under the runner
}

type ReaperConfig struct {
	Interval    Duration `json:"interval"`
	IdleTimeout Duration `json:"idle_timeout"`
	MaxLifetime Duration `json:"max_lifetime"`
}

type ListenConfig struct {
	Mailbox string `json:"mailbox"`
	Metrics string `json:"metrics"`
}

func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.defaults()
	return &c, c.Validate()
}

// JobEnvValues returns JobEnv with the secret files read in. A variable that can't be read, or is empty, is an error:
// a job that silently misses its cache key would build slowly and say nothing.
func (c *Config) JobEnvValues() (map[string]string, error) {
	env := map[string]string{}
	for k, v := range c.JobEnv {
		env[k] = v
	}
	var errs []error
	for k, path := range c.JobEnvFiles {
		v, err := readSecret(path)
		if err != nil || v == "" {
			errs = append(errs, fmt.Errorf("job_env_files.%s: %s is unreadable or empty", k, path))
			continue
		}
		env[k] = v
	}
	return env, errors.Join(errs...)
}

func (c *Config) defaults() {
	if c.GitHub.RunnerGroup == "" {
		c.GitHub.RunnerGroup = "ci"
	}
	if c.Proxmox.TaskTimeout == 0 {
		c.Proxmox.TaskTimeout = Duration(5 * time.Minute)
	}
	if c.LXC.TemplateTag == "" {
		c.LXC.TemplateTag = "ci-current"
	}
	if c.Windows.TemplateTag == "" {
		c.Windows.TemplateTag = "ci-windows-current"
	}
	if c.Windows.SpareMaxAge == 0 {
		c.Windows.SpareMaxAge = Duration(8 * time.Hour)
	}
	if c.Windows.AgentTimeout == 0 {
		c.Windows.AgentTimeout = Duration(7 * time.Minute)
	}
	if c.LXC.MailboxTTL == 0 {
		c.LXC.MailboxTTL = Duration(5 * time.Minute)
	}
	if c.Reaper.Interval == 0 {
		c.Reaper.Interval = Duration(30 * time.Second)
	}
	if c.Reaper.IdleTimeout == 0 {
		c.Reaper.IdleTimeout = Duration(10 * time.Minute)
	}
	if c.Reaper.MaxLifetime == 0 {
		c.Reaper.MaxLifetime = Duration(6 * time.Hour)
	}
	if c.Listen.Mailbox == "" {
		c.Listen.Mailbox = ":8080"
	}
	if c.Listen.Metrics == "" {
		c.Listen.Metrics = ":9190"
	}
}

// Validate rejects what must never run: a `deploy` label on a CI pool (D29: the deploy runner owns it, the
// manager never emits or accepts it), duplicate pools, unknown backends or sizes, and caps that are not positive.
func (c *Config) Validate() error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if c.GitHub.OrgURL == "" || c.GitHub.AppClientID == "" || c.GitHub.AppInstallationID == 0 || c.GitHub.AppKeyFile == "" {
		bad("github: org_url, app_client_id, app_installation_id and app_key_file are required")
	}
	if c.Proxmox.URL == "" || c.Proxmox.Node == "" || c.Proxmox.TokenFile == "" {
		bad("proxmox: url, node and token_file are required")
	}
	for k, v := range c.JobEnv {
		if !validEnvName(k) || strings.ContainsAny(v, "\r\n\x00") {
			bad("job_env.%s: a name of letters, digits and _, and a one-line value", k)
		}
	}
	for k := range c.JobEnvFiles {
		if !validEnvName(k) {
			bad("job_env_files.%s: a name of letters, digits and _", k)
		}
	}
	for name, s := range c.Sizes {
		if s.Cores < 1 || s.MemoryMiB < 256 {
			bad("sizes.%s: cores >= 1 and memory_mib >= 256", name)
		}
	}
	for name, b := range c.Backends {
		if b.Type != "lxc" && b.Type != "windows" {
			bad("backends.%s: type must be lxc or windows", name)
		}
		if b.MaxTotal < 1 {
			bad("backends.%s: max_total must be at least 1", name)
		}
	}
	if len(c.Pools) == 0 {
		bad("pools: at least one")
	}
	seen := map[string]bool{}
	for _, p := range c.Pools {
		if p.Name == "" || seen[p.Name] {
			bad("pools: %q is empty or duplicated", p.Name)
		}
		seen[p.Name] = true
		if _, ok := c.Backends[p.Backend]; !ok {
			bad("pools.%s: unknown backend %q", p.Name, p.Backend)
		}
		if _, ok := c.Sizes[p.Size]; !ok {
			bad("pools.%s: unknown size %q", p.Name, p.Size)
		}
		if p.MaxRunners < 1 {
			bad("pools.%s: max_runners must be at least 1", p.Name)
		}
		if len(p.Labels) == 0 {
			bad("pools.%s: labels are required", p.Name)
		}
		for _, l := range append([]string{p.Name}, p.Labels...) {
			if strings.EqualFold(l, "deploy") {
				bad("pools.%s: the deploy label belongs to the deploy runner (D29), never to CI", p.Name)
			}
		}
	}
	if c.hasBackend("lxc") {
		l := c.LXC
		if l.Pool == "" || l.VMIDStart == 0 || l.VMIDEnd < l.VMIDStart || l.Bridge == "" ||
			l.IPv4Base == "" || l.Gateway4 == "" || l.IPv6Base == "" || l.Gateway6 == "" ||
			l.IPv4Prefix == 0 || l.IPv6Prefix == 0 {
			bad("lxc: pool, vmid_start/end, bridge, both address ranges, prefixes and gateways are required")
		}
	}
	if c.hasBackend("windows") {
		w := c.Windows
		if w.Pool == "" || w.VMIDStart == 0 || w.VMIDEnd < w.VMIDStart || w.IPv4Base == "" || w.Gateway4 == "" ||
			w.IPv6Base == "" || w.Gateway6 == "" || w.IPv4Prefix == 0 || w.IPv6Prefix == 0 || len(w.DNS) == 0 {
			bad("windows: pool, vmid_start/end, both address ranges, prefixes, gateways and dns are required")
		}
		// Every clone gets its own firewall: a clone copies the template's, which admits the deploy runner's SSH.
		if w.FirewallGroup == "" {
			bad("windows: firewall_group is required")
		}
		if _, ok := c.Sizes[w.SpareSize]; w.SpareSize != "" && !ok {
			bad("windows: unknown spare_size %q", w.SpareSize)
		}
		// A lane for every job the backend may run at once, and one for the spare. Two backends would share the lanes.
		need, n := 0, 0
		for _, b := range c.Backends {
			if b.Type == "windows" {
				need += b.MaxTotal
				n++
			}
		}
		if n > 1 {
			bad("backends: at most one of type windows")
		}
		if w.SpareSize != "" {
			need++
		}
		if len(w.LaneHolders) < need {
			bad("windows: %d lane_holders for %d jobs and spares", len(w.LaneHolders), need)
		}
	}
	return errors.Join(errs...)
}

func (c *Config) hasBackend(typ string) bool {
	for _, b := range c.Backends {
		if b.Type == typ {
			return true
		}
	}
	return false
}

func validEnvName(k string) bool {
	if k == "" || k[0] >= '0' && k[0] <= '9' {
		return false
	}
	for _, r := range k {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
