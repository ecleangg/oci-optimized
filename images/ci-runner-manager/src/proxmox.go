package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Proxmox is the small part of the Proxmox VE API the manager uses, with an API token (privilege separated, a
// role on the job pool only: docs/runbooks/ci-runner-manager.md). Every change is a task: call waits for it.
type Proxmox struct {
	base        string
	node        string
	auth        string
	hc          *http.Client
	taskTimeout time.Duration
	poll        time.Duration
	clones      sync.Map // template path -> *sync.Mutex: one clone of a template at a time
}

type apiError struct {
	Status int
	Msg    string
}

func (e *apiError) Error() string { return fmt.Sprintf("proxmox: %d %s", e.Status, e.Msg) }

// taskError is a task that ended with an exit status other than OK.
type taskError struct{ ExitStatus string }

func (e *taskError) Error() string { return "proxmox task failed: " + e.ExitStatus }

// isWarnings is a task that did its work but logged warnings ("WARNINGS: 1").
func isWarnings(err error) bool {
	var te *taskError
	return errors.As(err, &te) && strings.HasPrefix(te.ExitStatus, "WARNINGS")
}

func isNotFound(err error) bool {
	var ae *apiError
	if !errors.As(err, &ae) {
		return false
	}
	// A missing guest is a 500 "Configuration file ... does not exist" (or a 404 from a proxy).
	return ae.Status == http.StatusNotFound || strings.Contains(ae.Msg, "does not exist")
}

// isForbidden is a 403: the token's role does not reach the path. The token is limited to the job pool, so a guest
// outside it (one that does not exist included) answers 403, not "does not exist".
func isForbidden(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Status == http.StatusForbidden
}

// isLocked is a change Proxmox refused because the guest holds a lock ("CT is locked (disk)", "VM is locked (clone)").
func isLocked(err error) bool {
	var ae *apiError
	var te *taskError
	switch {
	case errors.As(err, &ae):
		return strings.Contains(ae.Msg, "is locked")
	case errors.As(err, &te):
		return strings.Contains(te.ExitStatus, "is locked")
	}
	return false
}

// NewProxmox verifies the server against the cluster's CA (the PVE certificate's SANs carry the host's names,
// not its private address, hence serverName).
func NewProxmox(c ProxmoxConfig, token string) (*Proxmox, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: c.ServerName}
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s: no certificate", c.CAFile)
		}
		tc.RootCAs = pool
	}
	return &Proxmox{
		base:        strings.TrimRight(c.URL, "/") + "/api2/json",
		node:        c.Node,
		auth:        "PVEAPIToken=" + strings.TrimSpace(token),
		hc:          &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{TLSClientConfig: tc}},
		taskTimeout: c.TaskTimeout.D(),
		poll:        time.Second,
	}, nil
}

// readRetryWait is the pause before a read Proxmox could not answer is tried once more.
var readRetryWait = time.Second

// isBusySocket is a read that raced a guest starting or stopping: Proxmox asks each guest's command socket for its
// state, and answers 500 when one goes away meanwhile.
func isBusySocket(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Status == http.StatusInternalServerError && strings.Contains(ae.Msg, "command socket")
}

// do calls the API. A read that hit a busy command socket is repeated once; a change never is, it may have been made.
func (p *Proxmox) do(ctx context.Context, method, path string, form url.Values, out any) error {
	err := p.once(ctx, method, path, form, out)
	if method != http.MethodGet || !isBusySocket(err) {
		return err
	}
	select {
	case <-ctx.Done():
		return err
	case <-time.After(readRetryWait):
	}
	return p.once(ctx, method, path, form, out)
}

func (p *Proxmox) once(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", p.auth)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := p.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		msg := resp.Status
		if m := strings.TrimSpace(resp.Header.Get("X-Pve-Message")); m != "" {
			msg = m
		} else if len(b) > 0 {
			msg = strings.TrimSpace(string(b[:min(len(b), 300)]))
		}
		return &apiError{Status: resp.StatusCode, Msg: msg}
	}
	if out == nil {
		return nil
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return fmt.Errorf("proxmox: bad response: %w", err)
	}
	return json.Unmarshal(env.Data, out)
}

// task starts a change that returns a task id and waits for it to finish.
func (p *Proxmox) task(ctx context.Context, method, path string, form url.Values) error {
	var upid string
	if err := p.do(ctx, method, path, form, &upid); err != nil {
		return err
	}
	return p.wait(ctx, upid)
}

func (p *Proxmox) wait(ctx context.Context, upid string) error {
	ctx, cancel := context.WithTimeout(ctx, p.taskTimeout)
	defer cancel()
	for {
		var st struct {
			Status     string `json:"status"`
			ExitStatus string `json:"exitstatus"`
		}
		if err := p.do(ctx, http.MethodGet, "/nodes/"+p.node+"/tasks/"+url.PathEscape(upid)+"/status", nil, &st); err != nil {
			return err
		}
		if st.Status == "stopped" {
			if st.ExitStatus != "OK" {
				return &taskError{ExitStatus: st.ExitStatus}
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("proxmox task %s: %w", upid, ctx.Err())
		case <-time.After(p.poll):
		}
	}
}

// clone makes a linked clone of the template at tmpl (/nodes/<node>/lxc/<vmid> or .../qemu/<vmid>) and waits for it.
// Proxmox locks the template while it clones it, so a second clone of it at that moment fails "CT is locked (disk)":
// clones of one template take turns (about a second each), and one that still finds it locked (an operator's clone, a
// backup) tries once more after a moment. Clones of different templates don't wait for each other.
func (p *Proxmox) clone(ctx context.Context, tmpl string, form url.Values) error {
	v, _ := p.clones.LoadOrStore(tmpl, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	err := p.task(ctx, http.MethodPost, tmpl+"/clone", form)
	if !isLocked(err) {
		return err
	}
	select {
	case <-ctx.Done():
		return err
	case <-time.After(3 * p.poll):
	}
	return p.task(ctx, http.MethodPost, tmpl+"/clone", form)
}

// inPool says whether a guest is a member of the pool.
func (p *Proxmox) inPool(ctx context.Context, pool string, vmid int) (bool, error) {
	var out struct {
		Members []struct {
			VMID int `json:"vmid"`
		} `json:"members"`
	}
	if err := p.do(ctx, http.MethodGet, "/pools/"+url.PathEscape(pool), nil, &out); err != nil {
		return false, err
	}
	for _, m := range out.Members {
		if m.VMID == vmid {
			return true, nil
		}
	}
	return false, nil
}

// readConfig reads the config of the guest at path (/nodes/<node>/lxc/<vmid> or .../qemu/<vmid>) into out. gone is a
// guest that does not exist, or one outside the pool whose config the token may not read (a 403): a clone that failed
// before it was made leaves nothing, and a guest outside the pool is not the manager's to destroy.
func (p *Proxmox) readConfig(ctx context.Context, path, pool string, vmid int, out any) (gone bool, err error) {
	err = p.do(ctx, http.MethodGet, path+"/config", nil, out)
	switch {
	case err == nil:
		return false, nil
	case isNotFound(err):
		return true, nil
	case isForbidden(err):
		in, perr := p.inPool(ctx, pool, vmid)
		if perr != nil {
			return false, fmt.Errorf("%w (and reading pool %s failed: %v)", err, pool, perr)
		}
		if !in {
			return true, nil
		}
	}
	return false, err
}
