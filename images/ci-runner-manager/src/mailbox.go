package main

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Mailbox hands a job container its JIT runner config. Proxmox's API cannot write a file into a container, and the
// manager must not hold SSH to the host, so the container asks for it: the template's first-boot unit does
//
//	curl -fsS --retry 30 --retry-all-errors http://<manager>:8080/jit
//
// The config is released once, only to the address the manager gave that container (the ci-jobs firewall set admits
// the port; the source address is the check), and expires after the TTL. A JIT config registers one ephemeral
// runner for one job and nothing else, so it is a low-value credential, but it is still never logged.
type Mailbox struct {
	mu  sync.Mutex
	m   map[netip.Addr]mailEntry
	ttl time.Duration
	now func() time.Time
}

type mailEntry struct {
	jit     string
	expires time.Time
}

func NewMailbox(ttl time.Duration) *Mailbox {
	return &Mailbox{m: map[netip.Addr]mailEntry{}, ttl: ttl, now: time.Now}
}

func (b *Mailbox) Deposit(jit string, addrs ...netip.Addr) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range addrs {
		b.m[a.Unmap()] = mailEntry{jit: jit, expires: b.now().Add(b.ttl)}
	}
}

func (b *Mailbox) Forget(addrs ...netip.Addr) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range addrs {
		delete(b.m, a.Unmap())
	}
}

// take returns the config for addr and removes it, with every other address that held the same config.
func (b *Mailbox) take(addr netip.Addr) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	for a, e := range b.m {
		if now.After(e.expires) {
			delete(b.m, a)
		}
	}
	e, ok := b.m[addr.Unmap()]
	if !ok {
		return "", false
	}
	for a, o := range b.m {
		if o.jit == e.jit {
			delete(b.m, a)
		}
	}
	return e.jit, true
}

func (b *Mailbox) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /jit", func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		addr, err := netip.ParseAddr(host)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		jit, ok := b.take(addr)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(jit))
	})
	return mux
}
