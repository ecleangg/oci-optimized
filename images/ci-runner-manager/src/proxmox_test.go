package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadsRetryABusyCommandSocketOnce(t *testing.T) {
	const busy = `{"data":null,"message":"failed to read from command socket: Connection reset by peer\n"}`
	for _, c := range []struct {
		name, method, body string
		failures, calls    int
		ok                 bool
	}{
		{"read recovers", http.MethodGet, busy, 1, 2, true},
		{"read gives up", http.MethodGet, busy, 5, 2, false},
		{"other error", http.MethodGet, `{"message":"no such node"}`, 1, 1, false},
		{"change", http.MethodPost, busy, 1, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				if calls <= c.failures {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(c.body))
					return
				}
				_, _ = w.Write([]byte(`{"data":[]}`))
			}))
			defer srv.Close()
			p := &Proxmox{base: srv.URL, hc: srv.Client()}
			var out []int
			err := p.do(context.Background(), c.method, "/x", nil, &out)
			if (err == nil) != c.ok || calls != c.calls {
				t.Fatalf("err %v after %d calls, want ok=%v after %d", err, calls, c.ok, c.calls)
			}
		})
	}
}
