package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/actions/scaleset"
	"github.com/actions/scaleset/listener"
)

// scaleSetGitHub is the GitHub side: the official scale set client (github.com/actions/scaleset), one message
// session per pool, authenticated as the org's GitHub App. Nothing listens for GitHub: the manager only makes
// outbound long-polls, so no webhook, no public endpoint and no webhook secret (D29's ci VNet has no inbound).
type scaleSetGitHub struct {
	client *scaleset.Client
	group  string
	log    *slog.Logger
	work   sync.Map // scale set id -> the pool's work_folder
}

func NewScaleSetGitHub(c GitHubConfig, key string, log *slog.Logger) (*scaleSetGitHub, error) {
	cl, err := scaleset.NewClientWithGitHubApp(scaleset.ClientWithGitHubAppConfig{
		GitHubConfigURL: c.OrgURL,
		GitHubAppAuth:   scaleset.GitHubAppAuth{ClientID: c.AppClientID, InstallationID: c.AppInstallationID, PrivateKey: key},
		SystemInfo:      scaleset.SystemInfo{System: "ci-runner-manager", Subsystem: "listener"},
	})
	if err != nil {
		return nil, err
	}
	return &scaleSetGitHub{client: cl, group: c.RunnerGroup, log: log}, nil
}

func (g *scaleSetGitHub) GenerateJIT(ctx context.Context, scaleSetID int, runnerName string) (string, error) {
	jit, err := g.client.GenerateJitRunnerConfig(ctx, &scaleset.RunnerScaleSetJitRunnerSetting{Name: runnerName, WorkFolder: g.workFolder(scaleSetID)}, scaleSetID)
	if err != nil {
		return "", err
	}
	return jit.EncodedJITConfig, nil
}

// workFolder is the pool's work_folder ("" keeps the runner's `_work`). A Windows runner works on the Dev Drive at its
// real path: git resolves a junction when it matches `includeIf gitdir:`, so a checkout through C:\actions-runner\_work
// (a junction to D:\work) never gets its credentials.
func (g *scaleSetGitHub) workFolder(id int) string {
	v, _ := g.work.Load(id)
	s, _ := v.(string)
	if s == "" {
		return "_work"
	}
	return s
}

func (g *scaleSetGitHub) RemoveRunner(ctx context.Context, name string) error {
	r, err := g.client.GetRunnerByName(ctx, name)
	if err != nil || r == nil {
		return err
	}
	return g.client.RemoveRunner(ctx, int64(r.ID))
}

// ensureScaleSet finds or creates the pool's scale set in the runner group (which must exist: a pool never falls
// back to Default) and makes its labels the configured ones. The scale set is never deleted: a restart reuses it.
func (g *scaleSetGitHub) ensureScaleSet(ctx context.Context, p PoolConfig) (int, error) {
	grp, err := g.client.GetRunnerGroupByName(ctx, g.group)
	if err != nil {
		return 0, fmt.Errorf("runner group %q: %w", g.group, err)
	}
	labels := make([]scaleset.Label, len(p.Labels))
	for i, l := range p.Labels {
		labels[i] = scaleset.Label{Name: l, Type: "System"}
	}
	ss, err := g.client.GetRunnerScaleSet(ctx, grp.ID, p.Name)
	if err != nil {
		return 0, err
	}
	if ss == nil {
		ss, err = g.client.CreateRunnerScaleSet(ctx, &scaleset.RunnerScaleSet{
			Name: p.Name, RunnerGroupID: grp.ID, Labels: labels, RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
		})
		if err != nil {
			return 0, fmt.Errorf("create scale set %q: %w", p.Name, err)
		}
		g.log.Info("scale set created", "pool", p.Name, "id", ss.ID)
		return ss.ID, nil
	}
	have := make([]string, len(ss.Labels))
	for i, l := range ss.Labels {
		have[i] = l.Name
	}
	slices.Sort(have)
	if want := slices.Sorted(slices.Values(p.Labels)); !slices.Equal(have, want) {
		ss.Labels = labels
		if _, err := g.client.UpdateRunnerScaleSet(ctx, ss.ID, ss); err != nil {
			return 0, fmt.Errorf("update scale set %q labels: %w", p.Name, err)
		}
		g.log.Info("scale set labels updated", "pool", p.Name, "id", ss.ID)
	}
	return ss.ID, nil
}

// RunPool listens for the pool until ctx ends, starting a new session after any failure.
func (g *scaleSetGitHub) RunPool(ctx context.Context, m *Manager, p PoolConfig) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := g.listen(ctx, m, p)
		if ctx.Err() != nil {
			return
		}
		m.metrics.listenerFailed(p.Name)
		m.log.Error("listener stopped", "pool", p.Name, "error", err)
		if time.Since(started) > time.Minute {
			backoff = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 2*time.Minute)
	}
}

func (g *scaleSetGitHub) listen(ctx context.Context, m *Manager, p PoolConfig) error {
	id, err := g.ensureScaleSet(ctx, p)
	if err != nil {
		return err
	}
	m.setScaleSet(p.Name, id)
	g.work.Store(id, p.WorkFolder)
	host, err := os.Hostname()
	if err != nil {
		host = "ci-runner-manager"
	}
	sess, err := g.client.MessageSessionClient(ctx, id, host)
	if err != nil {
		return err
	}
	defer sess.Close(context.WithoutCancel(ctx))
	l, err := listener.New(sess, listener.Config{ScaleSetID: id, MaxRunners: p.MaxRunners, Logger: m.log.With("pool", p.Name)})
	if err != nil {
		return err
	}
	return l.Run(ctx, &poolScaler{m: m, pool: p.Name, sess: sess})
}

type jobAcquirer interface {
	AcquireJobs(ctx context.Context, requestIDs []int64) ([]int64, error)
}

// poolScaler turns a pool's messages into manager state: GitHub's own count of assigned jobs is the demand
// (never the number of job messages, which a backlog truncates).
type poolScaler struct {
	m    *Manager
	pool string
	sess jobAcquirer
}

func (s *poolScaler) Scale(ctx context.Context, msg *scaleset.RunnerScaleSetMessage) error {
	if msg == nil {
		return nil
	}
	if len(msg.JobAvailableMessages) > 0 {
		ids := make([]int64, 0, len(msg.JobAvailableMessages))
		for _, j := range msg.JobAvailableMessages {
			ids = append(ids, j.RunnerRequestID)
		}
		if _, err := s.sess.AcquireJobs(ctx, ids); err != nil {
			return fmt.Errorf("acquire jobs: %w", err)
		}
	}
	for _, j := range msg.JobStartedMessages {
		s.m.jobStarted(j.RunnerName)
	}
	for _, j := range msg.JobCompletedMessages {
		s.m.jobCompleted(j.RunnerName)
	}
	if msg.Statistics != nil {
		s.m.setAssigned(s.pool, msg.Statistics.TotalAssignedJobs)
	}
	return nil
}
