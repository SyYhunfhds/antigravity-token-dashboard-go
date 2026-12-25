package syncer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/internal/aggregator"
	"antigravity-token-dashboard-go/internal/catalog"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/rpc"
	"antigravity-token-dashboard-go/internal/team"
	"antigravity-token-dashboard-go/internal/telemetry"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

// Options configures the background telemetry sync scheduler.
type Options struct {
	AntigravityDir string
	ExtraDirs      []string
	OutputDir      string
	Interval       time.Duration
	MinGap         time.Duration
}

// Scheduler coordinates periodic and on-demand telemetry refreshes.
type Scheduler struct {
	opts       Options
	log        *glog.Logger
	cat        *catalog.Catalog
	trajClient *rpc.TrajectoryClient
	teamClient *team.Client

	mu           sync.RWMutex
	latest       *aggregator.ExportResult
	inProgress   bool
	queued       bool
	lastStarted  time.Time
	lastFinished time.Time
	revision     int
	wakeCh       chan struct{}
}

// NewSchedulerWithInjector builds Scheduler using samber/do dependencies.
func NewSchedulerWithInjector(i do.Injector) (*Scheduler, error) {
	cfg, err := do.Invoke[*config.AppConfig](i)
	if err != nil {
		return nil, err
	}
	log, err := do.Invoke[*glog.Logger](i)
	if err != nil {
		return nil, err
	}
	cat, err := do.Invoke[*catalog.Catalog](i)
	if err != nil {
		return nil, err
	}
	trajClient, err := do.Invoke[*rpc.TrajectoryClient](i)
	if err != nil {
		return nil, err
	}
	teamClient, err := do.Invoke[*team.Client](i)
	if err != nil {
		return nil, err
	}
	return NewScheduler(Options{
		AntigravityDir: cfg.AntigravityDir,
		ExtraDirs:      cfg.ExtraDirs,
		OutputDir:      cfg.OutputDir,
		Interval:       cfg.Interval,
	}, cat, trajClient, teamClient, log), nil
}

// Package registers Scheduler into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewSchedulerWithInjector),
)

func NewScheduler(
	opts Options,
	cat *catalog.Catalog,
	trajClient *rpc.TrajectoryClient,
	teamClient *team.Client,
	log *glog.Logger,
) *Scheduler {
	if opts.Interval <= 0 {
		opts.Interval = 60 * time.Second
	}
	if opts.MinGap <= 0 {
		opts.MinGap = 3 * time.Second
	}
	if trajClient == nil {
		trajClient = rpc.NewTrajectoryClient()
	}
	if log == nil {
		log = g.Log()
	}
	return &Scheduler{
		opts:       opts,
		log:        log,
		cat:        cat,
		trajClient: trajClient,
		teamClient: teamClient,
		wakeCh:     make(chan struct{}, 1),
	}
}

func (s *Scheduler) Latest() *aggregator.ExportResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.latest
}

func (s *Scheduler) Status() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.statusLocked()
}

func (s *Scheduler) statusLocked() map[string]any {
	return map[string]any{
		"syncing":  s.inProgress,
		"queued":   s.queued,
		"revision": s.revision,
	}
}

func (s *Scheduler) Request(force bool) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if s.inProgress {
		if force && now.Sub(s.lastStarted) >= 5*time.Second {
			s.queued = true
			s.signalWake()
		}
		return s.statusLocked()
	}
	if !force && !s.lastFinished.IsZero() && now.Sub(s.lastFinished) < s.opts.MinGap {
		return s.statusLocked()
	}
	s.queued = true
	s.signalWake()
	return s.statusLocked()
}

func (s *Scheduler) signalWake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

// UpdateSettings hot-reloads the sync interval and Antigravity data directory.
func (s *Scheduler) UpdateSettings(interval time.Duration, antigravityDir string) {
	s.mu.Lock()
	if interval >= 5*time.Second {
		s.opts.Interval = interval
	}
	s.opts.AntigravityDir = config.EffectiveAntigravityDir(antigravityDir)
	s.mu.Unlock()
	s.signalWake()
}

// RunOnce executes one full telemetry scan, RPC supplement, aggregation, and optional disk write.
func (s *Scheduler) RunOnce() (*aggregator.ExportResult, error) {
	started := time.Now()
	s.mu.Lock()
	s.queued = false
	s.inProgress = true
	s.lastStarted = started
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.inProgress = false
		s.lastFinished = time.Now()
		s.revision++
		s.mu.Unlock()
	}()

	s.mu.RLock()
	agDir := s.opts.AntigravityDir
	extraDirs := s.opts.ExtraDirs
	outputDir := s.opts.OutputDir
	s.mu.RUnlock()

	// 1. Discover local SQLite conversations
	convos, discoverErr := telemetry.DiscoverAllConversations(agDir, extraDirs)
	localIDs := make(map[string]bool, len(convos))
	var sessions []aggregator.SessionInput

	if discoverErr == nil {
		for _, meta := range convos {
			turns, err := telemetry.ReadConversationTurns(meta.DBPath)
			if err != nil || len(turns) == 0 {
				continue
			}
			localIDs[strings.ToLower(meta.ConvoID)] = true
			sessions = append(sessions, aggregator.SessionInput{
				Meta:  meta,
				Turns: turns,
			})
		}
	}

	// 2. Query live Language Server RPC quota + supplement missing sessions
	liveQuota, endpoints := rpc.FetchLiveQuotaSummary(agDir, extraDirs)
	if len(endpoints) > 0 {
		supp := s.trajClient.Supplement(endpoints, localIDs, s.cat)
		for _, item := range supp {
			sessions = append(sessions, aggregator.SessionInput{
				Meta:  item.Meta,
				Turns: item.Turns,
			})
		}
	}
	rpc.CloseIdle()

	var sharedQuota *aggregator.SharedQuotaState
	if s.teamClient != nil {
		sharedQuota = s.teamClient.SharedQuota()
	}

	// 3. Aggregate into exact dashboard JS/JSON payloads
	res, err := aggregator.BuildExport(sessions, liveQuota, sharedQuota, s.cat, started)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.latest = res
	s.mu.Unlock()

	// 4. Optional disk output (for --once or side-by-side comparison)
	if outputDir != "" {
		if err := writeOutputs(outputDir, res); err != nil {
			s.log.Errorf(context.Background(), "写入导出目录失败: %v", err)
		}
	}

	// 5. Team usage sync (best-effort)
	if s.teamClient != nil {
		s.teamClient.Sync(res.TurnsByConvo, liveQuota, s.cat)
	}

	return res, nil
}

// StartLoop runs periodic and on-demand sync cycles until ctx is cancelled.
func (s *Scheduler) StartLoop(ctx context.Context) {
	for {
		res, err := s.RunOnce()
		if err != nil {
			s.log.Errorf(ctx, "同步失败，保留上次数据：%v", err)
		} else {
			s.log.Infof(ctx, "[sync] conversations=%d export=%.2fs live_quota=%v",
				res.ConvoCount, res.ExportSeconds, res.LiveQuota != nil && res.LiveQuota.Available)
		}

		s.mu.RLock()
		interval := s.opts.Interval
		s.mu.RUnlock()
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.wakeCh:
			timer.Stop()
			// Respect MinGap cooldown
			s.mu.RLock()
			elapsed := time.Since(s.lastFinished)
			s.mu.RUnlock()
			if elapsed < s.opts.MinGap {
				select {
				case <-ctx.Done():
					return
				case <-time.After(s.opts.MinGap - elapsed):
				}
			}
		}
	}
}

func writeOutputs(dir string, res *aggregator.ExportResult) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := map[string][]byte{
		"data.js":    res.DataJS,
		"turns.js":   res.TurnsJS,
		"meta.js":    res.MetaJS,
		"data.json":  res.DataJSON,
		"meta.json":  res.MetaJSON,
		"turns.json": res.TurnsJSON,
	}
	for name, data := range files {
		if err := atomicWrite(filepath.Join(dir, name), data); err != nil {
			return err
		}
	}
	return nil
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
