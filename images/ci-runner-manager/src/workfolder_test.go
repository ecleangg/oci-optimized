package main

import "testing"

func TestWorkFolderDefaultsToWork(t *testing.T) {
	g := &scaleSetGitHub{}
	if got := g.workFolder(1); got != "_work" {
		t.Errorf("unset = %q, want _work", got)
	}
	g.work.Store(2, `D:\work`)
	g.work.Store(3, "")
	if got := g.workFolder(2); got != `D:\work` {
		t.Errorf("set = %q", got)
	}
	if got := g.workFolder(3); got != "_work" {
		t.Errorf("empty = %q, want _work", got)
	}
}

func TestPoolWorkFolderIsConfigurable(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, `{
 "github": {"org_url": "https://example.test/o", "app_client_id": "1", "app_installation_id": 2, "app_key_file": "/k"},
 "proxmox": {"url": "https://h:8006", "node": "n", "token_file": "/t"},
 "lxc": {"pool": "p", "vmid_start": 60000, "vmid_end": 60999, "bridge": "ci", "ipv4_base": "10.103.100.0", "ipv4_prefix": 16,
   "gateway4": "10.103.0.1", "ipv6_base": "fdec:1e:ca:103:100::", "ipv6_prefix": 64, "gateway6": "fdec:1e:ca:103::1"},
 "sizes": {"small": {"cores": 4, "memory_mib": 8192}},
 "backends": {"linux": {"type": "lxc", "max_total": 6}},
 "pools": [{"name": "a", "backend": "linux", "size": "small", "labels": ["x"], "max_runners": 1, "work_folder": "D:\\work"}]
}`))
	if err != nil || c.Pools[0].WorkFolder != `D:\work` {
		t.Errorf("work_folder = %q, %v", c.Pools[0].WorkFolder, err)
	}
}
