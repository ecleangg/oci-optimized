package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// Metrics are only what an alert in apps/vmalert/rootfs/etc/vmalert/rules/ci.yml reads (D35); there is no
// client library, no process or Go runtime series. The service being down is AppDown's (the scrape's `up`).
type Metrics struct {
	mu             sync.Mutex
	reapedTotal    map[string]int // by reason: idle, lifetime, orphan (not the normal end of a job)
	createFailures map[string]int // by pool
	listenerFails  map[string]int // by pool
}

func NewMetrics() *Metrics {
	return &Metrics{reapedTotal: map[string]int{}, createFailures: map[string]int{}, listenerFails: map[string]int{}}
}

func (m *Metrics) reaped(reason string)       { m.add(m.reapedTotal, reason) }
func (m *Metrics) createFailed(pool string)   { m.add(m.createFailures, pool) }
func (m *Metrics) listenerFailed(pool string) { m.add(m.listenerFails, pool) }

func (m *Metrics) add(mm map[string]int, k string) {
	m.mu.Lock()
	mm[k]++
	m.mu.Unlock()
}

func (m *Metrics) Handler(snap func() Snapshot) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		s := snap()
		series := func(name, help, label string, v map[string]int) {
			fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, map[bool]string{true: "counter", false: "gauge"}[strings.HasSuffix(name, "_total")])
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "%s{%s=%q} %d\n", name, label, k, v[k])
			}
		}
		series("ci_runner_manager_runners", "Runner guests per pool that have not finished a job.", "pool", s.Runners)
		series("ci_runner_manager_assigned_jobs", "Jobs GitHub has assigned to the pool's scale set (running and waiting).", "pool", s.Assigned)
		m.mu.Lock()
		series("ci_runner_manager_reaped_total", "Guests reaped for being stuck or orphaned, by reason.", "reason", m.reapedTotal)
		series("ci_runner_manager_create_failures_total", "Runner guests that could not be created.", "pool", m.createFailures)
		series("ci_runner_manager_listener_failures_total", "Times a pool's GitHub message session failed and was restarted.", "pool", m.listenerFails)
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = w.Write([]byte(b.String()))
	})
	return mux
}
