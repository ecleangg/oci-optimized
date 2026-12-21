// Command ci-runner-manager runs the CI's ephemeral runners (plan §3.13, D21, P8-3): it listens to GitHub's runner
// scale sets, one per pool, and for every assigned job clones a fresh guest from a golden template, hands it a
// one-job JIT runner config and destroys it afterwards. docs/runbooks/ci-runner-manager.md.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	path := flag.String("config", "/etc/ci-runner-manager/config.json", "configuration file")
	check := flag.Bool("check", false, "validate the configuration and exit")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := LoadConfig(*path)
	if err != nil {
		log.Error("configuration", "error", err)
		os.Exit(1)
	}
	if *check {
		return
	}
	if err := run(cfg, log); err != nil {
		log.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func readSecret(path string) (string, error) {
	b, err := os.ReadFile(path)
	return strings.TrimSpace(string(b)), err
}

func run(cfg *Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	key, err := readSecret(cfg.GitHub.AppKeyFile)
	if err != nil {
		return err
	}
	token, err := readSecret(cfg.Proxmox.TokenFile)
	if err != nil {
		return err
	}
	gh, err := NewScaleSetGitHub(cfg.GitHub, key, log)
	if err != nil {
		return err
	}
	px, err := NewProxmox(cfg.Proxmox, token)
	if err != nil {
		return err
	}
	jobEnv, err := cfg.JobEnvValues()
	if err != nil {
		return err
	}
	mail := NewMailbox(cfg.LXC.MailboxTTL.D())
	mail.SetEnv(jobEnv)
	metrics := NewMetrics()
	backends := map[string]Backend{}
	for name, b := range cfg.Backends {
		switch b.Type {
		case "lxc":
			backends[name] = NewLXCBackend(px, cfg.LXC, cfg.Sizes, mail)
		case "windows":
			// A spare that can't be made counts as a create failure of the pseudo-pool <backend>-spare.
			wb := NewWindowsBackend(px, cfg.Windows, cfg.Sizes, log.With("backend", name),
				func() { metrics.createFailed(name + "-spare") })
			wb.env = jobEnv
			backends[name] = wb
		}
	}
	m := NewManager(cfg, gh, backends, metrics, log)

	var servers []*http.Server
	var wg sync.WaitGroup
	serve := func(addr string, h http.Handler) {
		s := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
		servers = append(servers, s)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Error("listener", "addr", addr, "error", err)
				stop()
			}
		}()
	}
	if cfg.hasBackend("lxc") {
		serve(cfg.Listen.Mailbox, mail.Handler())
	}
	serve(cfg.Listen.Metrics, metrics.Handler(m.Snapshot))

	for _, p := range cfg.Pools {
		wg.Add(1)
		go func() { defer wg.Done(); gh.RunPool(ctx, m, p) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); m.Run(ctx) }()

	<-ctx.Done()
	for _, s := range servers {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.Shutdown(sctx)
		cancel()
	}
	wg.Wait()
	return nil
}
