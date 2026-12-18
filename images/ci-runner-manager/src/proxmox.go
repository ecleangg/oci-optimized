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

func (p *Proxmox) do(ctx context.Context, method, path string, form url.Values, out any) error {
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
