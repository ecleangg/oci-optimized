package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fetchEnv(mail *Mailbox, from string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, "/env", nil)
	req.RemoteAddr = from
	rec := httptest.NewRecorder()
	mail.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestMailboxServesEnvBeforeTheConfigIsTaken(t *testing.T) {
	m := NewMailbox(1 << 40)
	m.SetEnv(map[string]string{"B": `x"y\z`, "A": "1"})
	a := netip.MustParseAddr("10.103.100.1")
	if code, _ := fetchEnv(m, "10.103.100.1:4000"); code != http.StatusNotFound {
		t.Errorf("env without a deposit = %d, want 404", code)
	}
	m.Deposit("jit", a)
	code, body := fetchEnv(m, "10.103.100.1:4000")
	if want := "A=\"1\"\nB=\"x\\\"y\\\\z\"\n"; code != http.StatusOK || body != want {
		t.Errorf("env = %d %q, want %q", code, body, want)
	}
	if code, _ := fetchEnv(m, "10.103.100.2:4000"); code != http.StatusNotFound {
		t.Errorf("another address got the env: %d", code)
	}
	if code, _ := fetchJIT(m, "10.103.100.1:4000"); code != http.StatusOK {
		t.Fatalf("jit = %d", code)
	}
	if code, _ := fetchEnv(m, "10.103.100.1:4000"); code != http.StatusNotFound {
		t.Errorf("env after the config was taken = %d, want 404", code)
	}
}

func TestMailboxWithoutEnvAnswers404(t *testing.T) {
	m := NewMailbox(1 << 40)
	m.Deposit("jit", netip.MustParseAddr("10.103.100.1"))
	if code, _ := fetchEnv(m, "10.103.100.1:1"); code != http.StatusNotFound {
		t.Errorf("env = %d, want 404", code)
	}
}

func TestJobEnvValuesReadsSecretFiles(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Config{JobEnv: map[string]string{"SCCACHE_BUCKET": "sccache", "AWS_SECRET_ACCESS_KEY": "old"},
		JobEnvFiles: map[string]string{"AWS_SECRET_ACCESS_KEY": key}}
	env, err := c.JobEnvValues()
	if err != nil || env["AWS_SECRET_ACCESS_KEY"] != "secret" || env["SCCACHE_BUCKET"] != "sccache" {
		t.Errorf("env = %v, %v", env, err)
	}
	c.JobEnvFiles["AWS_ACCESS_KEY_ID"] = filepath.Join(dir, "missing")
	_, err = c.JobEnvValues()
	if err == nil || !strings.Contains(err.Error(), "AWS_ACCESS_KEY_ID") {
		t.Fatalf("a missing file: %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("the error leaks a value: %v", err)
	}
}

func TestJobEnvValidation(t *testing.T) {
	for name, tc := range map[string]struct{ to, want string }{
		"name":    {`"max_runners": 6}], "job_env": {"A B": "x"}`, "job_env.A B"},
		"newline": {`"max_runners": 6}], "job_env": {"A": "x\ny"}`, "job_env.A"},
		"file":    {`"max_runners": 6}], "job_env_files": {"1A": "/x"}`, "job_env_files.1A"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := LoadConfig(writeConfig(t, strings.Replace(goodConfig, `"max_runners": 6}]`, tc.to, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want one with %q", err, tc.want)
			}
		})
	}
	good := `"max_runners": 6}], "job_env": {"SCCACHE_BUCKET": "sccache"}, "job_env_files": {"AWS_ACCESS_KEY_ID": "/run/secrets/k"}`
	if _, err := LoadConfig(writeConfig(t, strings.Replace(goodConfig, `"max_runners": 6}]`, good, 1))); err != nil {
		t.Errorf("a good job_env: %v", err)
	}
}

func TestWindowsDeliversTheJobEnv(t *testing.T) {
	f := newFakePVE(t)
	b, _ := newTestWindows(t, f, "")
	b.env = map[string]string{"SCCACHE_BUCKET": "sccache", "AWS_ACCESS_KEY_ID": "GKtest"}
	if _, err := b.Create(context.Background(), jitFor("windows-small-0a1b2c3d"), "small"); err != nil {
		t.Fatal(err)
	}
	var claim struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(f.vm(60999).files[inbox+"jit.json"]), &claim); err != nil ||
		claim.Env["SCCACHE_BUCKET"] != "sccache" || claim.Env["AWS_ACCESS_KEY_ID"] != "GKtest" {
		t.Errorf("jit.json env = %v, %v", claim.Env, err)
	}
}
