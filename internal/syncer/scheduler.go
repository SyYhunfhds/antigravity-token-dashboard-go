package syncer

import (
	"context"
	"crypto/sha256"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

type schedWait time.Duration

const (
	defInterval  schedWait = schedWait(60 * time.Second)
	defMinGap    schedWait = schedWait(3 * time.Second)
	forceMinWait schedWait = schedWait(5 * time.Second)
	minReloadGap schedWait = schedWait(5 * time.Second)
	idleCutoff   schedWait = schedWait(3 * time.Minute)
)

type schedScale int64

const (
	idleScale schedScale = 2
)

type filePerm os.FileMode

const (
	dirMode  filePerm = 0o755
	fileMode filePerm = 0o644
)

type assetFile string

const (
	fileDataJS    assetFile = "data.js"
	fileTurnsJS   assetFile = "turns.js"
	fileMetaJS    assetFile = "meta.js"
	fileDataJSON  assetFile = "data.json"
	fileMetaJSON  assetFile = "meta.json"
	fileTurnsJSON assetFile = "turns.json"
	tmpSuffix     assetFile = ".tmp"
)

type digestConst int

const (
	wakeCap    digestConst = 1
	fracScale  digestConst = 1000000
	intBase    digestConst = 10
	floatPrec  digestConst = 6
	floatBits  digestConst = 64
)

// Options configures the background telemetry sync scheduler.
type Options struct {
	AntigravityDir string
	ExtraDirs      []string
	OutputDir      string
	Interval       time.Duration
	MinGap         time.Duration
	Headless       bool
}

// SyncState holds a snapshot of scheduler activity for status endpoints.
type SyncState struct {
	Syncing   bool
	Uploading bool
	Queued    bool
	Revision  int
}

// Scheduler coordinates periodic and on-demand telemetry refreshes.
type Scheduler struct {
	opts       Options
	log        *glog.Logger
	cat        *catalog.Catalog
	trajClient *rpc.TrajectoryClient
	teamClient *team.Client

	mu           sync.RWMutex
	runMu        sync.Mutex
	latest       *aggregator.ExportResult
	lastDigest   [32]byte
	hasDigest    bool
	inProgress   bool
	uploading    bool
	queued       bool
	lastStarted  time.Time
	lastFinished time.Time
	revision     int
	wakeCh       chan struct{}
	lastActive   atomic.Int64
	webOn        atomic.Bool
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
		Headless:       cfg.Headless,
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
		opts.Interval = time.Duration(defInterval)
	}
	if opts.MinGap <= 0 {
		opts.MinGap = time.Duration(defMinGap)
	}
	if trajClient == nil {
		trajClient = rpc.NewTrajectoryClient()
	}
	if log == nil {
		log = g.Log()
	}
	var (
		sched = &Scheduler{
			opts:       opts,
			log:        log,
			cat:        cat,
			trajClient: trajClient,
			teamClient: teamClient,
			wakeCh:     make(chan struct{}, int(wakeCap)),
		}
	)
	{
		sched.lastActive.Store(time.Now().Unix())
		sched.webOn.Store(!opts.Headless)
	}
	return sched
}

// TouchActive records foreground UI activity and wakes the loop if returning from an idle period.
func (s *Scheduler) TouchActive() {
	var (
		now  = time.Now()
		prev = s.lastActive.Swap(now.Unix())
	)
	if prev > 0 && now.Unix()-prev >= int64(time.Duration(idleCutoff)/time.Second) {
		s.mu.RLock()
		var (
			stale = !s.inProgress && !s.lastFinished.IsZero() && now.Sub(s.lastFinished) >= s.opts.Interval
		)
		s.mu.RUnlock()
		if stale {
			s.signalWake()
		}
	}
}

// LastActiveUnix returns the last recorded foreground activity timestamp in Unix seconds.
func (s *Scheduler) LastActiveUnix() int64 {
	return s.lastActive.Load()
}

func (s *Scheduler) effectiveInterval(now time.Time) time.Duration {
	s.mu.RLock()
	var (
		base = s.opts.Interval
	)
	s.mu.RUnlock()
	var (
		last = s.lastActive.Load()
	)
	if last > 0 && now.Unix()-last >= int64(time.Duration(idleCutoff)/time.Second) {
		return base * time.Duration(idleScale)
	}
	return base
}

func (s *Scheduler) Latest() *aggregator.ExportResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.latest
}

// WebOn reports whether full Web payload export is enabled.
func (s *Scheduler) WebOn() bool {
	return s.webOn.Load()
}

// SetWebOn switches between full Web payload mode and telemetry-only headless mode.
func (s *Scheduler) SetWebOn(on bool) {
	if !on {
		s.webOn.Store(false)
		s.mu.Lock()
		{
			s.latest = nil
			s.hasDigest = false
		}
		s.mu.Unlock()
		{
			aggregator.ClearCache()
			debug.FreeOSMemory()
		}
		return
	}
	s.webOn.Store(true)
	s.mu.Lock()
	s.hasDigest = false
	s.mu.Unlock()
}

// EnsureReady guarantees that a Web export snapshot exists before opening the UI.
func (s *Scheduler) EnsureReady() error {
	if s.Latest() != nil {
		return nil
	}
	_, err := s.RunOnce()
	return err
}

func (s *Scheduler) Status() SyncState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.statusLocked()
}

func (s *Scheduler) statusLocked() SyncState {
	return SyncState{
		Syncing:   s.inProgress,
		Uploading: s.uploading,
		Queued:    s.queued,
		Revision:  s.revision,
	}
}

func (s *Scheduler) runTeamSync(turns map[string][]telemetry.Turn, liveQuota *rpc.LiveQuotaSummary) {
	if s.teamClient == nil {
		return
	}
	s.mu.Lock()
	s.uploading = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.uploading = false
		s.mu.Unlock()
	}()
	s.teamClient.Sync(turns, liveQuota, s.cat)
}

func (s *Scheduler) Request(force bool) SyncState {
	if force && s.teamClient != nil {
		s.teamClient.ResetBackoff()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var (
		now = time.Now()
	)
	if s.inProgress {
		if force && now.Sub(s.lastStarted) >= time.Duration(forceMinWait) {
			s.queued = true
			s.signalWake()
		}
		return s.statusLocked()
	}
	if !force && !s.lastFinished.IsZero() && now.Sub(s.lastFinished) < s.opts.MinGap {
		return s.statusLocked()
	}
	{
		s.queued = true
		s.signalWake()
	}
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
	if interval >= time.Duration(minReloadGap) {
		s.opts.Interval = interval
	}
	{
		s.opts.AntigravityDir = config.EffectiveAntigravityDir(antigravityDir)
		s.hasDigest = false
	}
	s.mu.Unlock()
	s.signalWake()
}

func writeQuotaDigest(w func(string), key string, b *rpc.QuotaBucket) {
	if b == nil {
		w(key + ":nil;")
		return
	}
	var (
		frac = int64(math.Round(b.RemainingFraction * float64(fracScale)))
	)
	w(key + ":" + strconv.FormatInt(frac, int(intBase)) + ":" + b.ResetTime + ";")
}

func calcSyncDigest(
	loaded []telemetry.LoadedConvo,
	supp []rpc.SupplementedSession,
	liveQuota *rpc.LiveQuotaSummary,
	sharedQuota *aggregator.SharedQuotaState,
) [32]byte {
	var (
		h     = sha256.New()
		write = func(s string) {
			_, _ = h.Write([]byte(s))
		}
	)

	for _, item := range loaded {
		write(item.Meta.ConvoID)
		write("|")
		write(item.Meta.DBPath)
		write("|")
		write(strconv.FormatFloat(item.Meta.LastModified, 'f', int(floatPrec), int(floatBits)))
		write("|")
		write(strconv.FormatInt(item.Meta.SizeBytes, int(intBase)))
		write("|")
		write(item.Meta.Title)
		write("|")
		write(item.Meta.WorkspaceName)
		write("|")
		write(strconv.Itoa(len(item.Turns)))
		write("\n")
	}

	write("---supp---\n")
	for _, item := range supp {
		var (
			lastTS string
		)
		if len(item.Turns) > 0 {
			lastTS = item.Turns[len(item.Turns)-1].Timestamp
		}
		write(item.Meta.ConvoID)
		write("|")
		write(strconv.Itoa(len(item.Turns)))
		write("|")
		write(lastTS)
		write("\n")
	}

	write("---live---\n")
	if liveQuota != nil && liveQuota.Available {
		write("1|")
		writeQuotaDigest(write, "gw", liveQuota.GeminiWeekly)
		writeQuotaDigest(write, "g5", liveQuota.Gemini5h)
		writeQuotaDigest(write, "cw", liveQuota.ClaudeWeekly)
		writeQuotaDigest(write, "c5", liveQuota.Claude5h)
	} else {
		write("0\n")
	}

	write("---shared---\n")
	if sharedQuota != nil && len(sharedQuota.Buckets) > 0 {
		write(strconv.FormatInt(sharedQuota.UpdatedAt, int(intBase)))
		write("|")
		var (
			keys = make([]string, 0, len(sharedQuota.Buckets))
		)
		for k := range sharedQuota.Buckets {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			var (
				b    = sharedQuota.Buckets[k]
				frac = int64(math.Round(b.RemainingFraction * float64(fracScale)))
			)
			write(k + ":" + strconv.FormatInt(frac, int(intBase)) + ":" + b.ResetTime + ";")
		}
	}

	var (
		sum [32]byte
	)
	copy(sum[:], h.Sum(nil))
	return sum
}

// RunOnce executes one telemetry scan, RPC supplement, change-detected aggregation, and optional disk write.
func (s *Scheduler) RunOnce() (*aggregator.ExportResult, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()

	var (
		started = time.Now()
		changed = false
	)
	s.mu.Lock()
	{
		s.queued = false
		s.inProgress = true
		s.lastStarted = started
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		{
			s.inProgress = false
			s.lastFinished = time.Now()
			if changed {
				s.revision++
			}
		}
		s.mu.Unlock()
	}()

	s.mu.RLock()
	var (
		agDir     = s.opts.AntigravityDir
		extraDirs = s.opts.ExtraDirs
		outputDir = s.opts.OutputDir
		prevRes   = s.latest
		prevHash  = s.lastDigest
		hasHash   = s.hasDigest
	)
	s.mu.RUnlock()

	// 1. Discover & load local SQLite conversations using (path, mtime, size) cache + streaming SQLite
	loaded, parsedCount, discoverErr := telemetry.LoadAllConversations(agDir, extraDirs)
	var (
		localIDs = make(map[string]bool, len(loaded))
	)
	if discoverErr == nil {
		for _, item := range loaded {
			if len(item.Turns) == 0 {
				continue
			}
			localIDs[strings.ToLower(item.Meta.ConvoID)] = true
		}
	}

	// 2. Query live Language Server RPC quota + supplement missing sessions
	liveQuota, endpoints := rpc.FetchLiveQuotaSummary(agDir, extraDirs)
	var (
		supp []rpc.SupplementedSession
	)
	if len(endpoints) > 0 {
		supp = s.trajClient.Supplement(endpoints, localIDs, s.cat)
	}
	rpc.CloseIdle()

	var (
		sharedQuota *aggregator.SharedQuotaState
	)
	if s.teamClient != nil {
		sharedQuota = s.teamClient.SharedQuota()
	}

	// 3. Change-detection short-circuit & headless telemetry-only fast path
	var (
		digest = calcSyncDigest(loaded, supp, liveQuota, sharedQuota)
		webOn  = s.webOn.Load()
	)
	if !webOn && outputDir == "" {
		if hasHash && digest == prevHash {
			s.runTeamSync(nil, liveQuota)
			return &aggregator.ExportResult{
				LiveQuota:     liveQuota,
				ConvoCount:    len(loaded) + len(supp),
				ExportSeconds: time.Since(started).Seconds(),
			}, nil
		}
		var (
			sessions = collectSessions(loaded, supp, discoverErr)
			turns    = aggregator.BuildTurns(sessions, s.cat)
		)
		changed = true
		s.mu.Lock()
		{
			s.latest = nil
			s.lastDigest = digest
			s.hasDigest = true
		}
		s.mu.Unlock()

		s.runTeamSync(turns, liveQuota)
		var (
			convoCount = len(turns)
		)
		{
			turns = nil
			sessions = nil
			loaded = nil
			supp = nil
		}
		if parsedCount > 0 {
			debug.FreeOSMemory()
		}
		return &aggregator.ExportResult{
			LiveQuota:     liveQuota,
			ConvoCount:    convoCount,
			ExportSeconds: time.Since(started).Seconds(),
		}, nil
	}

	if prevRes != nil && hasHash && digest == prevHash && outputDir == "" {
		s.runTeamSync(nil, liveQuota)
		return prevRes, nil
	}

	var (
		sessions = collectSessions(loaded, supp, discoverErr)
	)

	// 4. Aggregate into deduplicated dashboard JS/JSON payloads
	res, turnsByConvo, err := aggregator.BuildExport(sessions, liveQuota, sharedQuota, s.cat, started)
	if err != nil {
		return nil, err
	}
	changed = true

	s.mu.Lock()
	{
		s.latest = res
		s.lastDigest = digest
		s.hasDigest = true
	}
	s.mu.Unlock()

	// 5. Optional disk output (for --once or side-by-side comparison)
	if outputDir != "" {
		if err := writeOutputs(outputDir, res); err != nil {
			s.log.Errorf(context.Background(), "写入导出目录失败: %v", err)
		}
	}

	// 6. Team usage sync (best-effort) — consume turnsByConvo then release immediately
	s.runTeamSync(turnsByConvo, liveQuota)
	{
		turnsByConvo = nil
		sessions = nil
		loaded = nil
		supp = nil
	}

	// 7. Return cold-start / heavy-parse scratch buffers to the OS only when DBs were parsed
	if parsedCount > 0 {
		debug.FreeOSMemory()
	}

	return res, nil
}

// StartLoop runs periodic and on-demand sync cycles until ctx is cancelled.
func (s *Scheduler) StartLoop(ctx context.Context) {
	for {
		res, err := s.RunOnce()
		if err != nil {
			s.log.Errorf(ctx, "同步失败，保留上次数据：%v", err)
		} else if res != nil {
			s.log.Infof(ctx, "[sync] conversations=%d export=%.2fs live_quota=%v web=%v",
				res.ConvoCount, res.ExportSeconds, res.LiveQuota != nil && res.LiveQuota.Available, s.webOn.Load())
		}

		var (
			interval = s.effectiveInterval(time.Now())
			timer    = time.NewTimer(interval)
		)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.wakeCh:
			timer.Stop()
			s.mu.RLock()
			var (
				elapsed = time.Since(s.lastFinished)
			)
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

func collectSessions(
	loaded []telemetry.LoadedConvo,
	supp []rpc.SupplementedSession,
	discoverErr error,
) []aggregator.SessionInput {
	var (
		sessions = make([]aggregator.SessionInput, 0, len(loaded)+len(supp))
	)
	if discoverErr == nil {
		for _, item := range loaded {
			if len(item.Turns) == 0 {
				continue
			}
			sessions = append(sessions, aggregator.SessionInput{
				Meta:  item.Meta,
				Turns: item.Turns,
			})
		}
	}
	for _, item := range supp {
		sessions = append(sessions, aggregator.SessionInput{
			Meta:  item.Meta,
			Turns: item.Turns,
		})
	}
	return sessions
}

func writeOutputs(dir string, res *aggregator.ExportResult) error {
	if err := os.MkdirAll(dir, os.FileMode(dirMode)); err != nil {
		return err
	}
	dataJSON, err := res.DataJSON()
	if err != nil {
		return err
	}
	turnsJSON, err := res.TurnsJSON()
	if err != nil {
		return err
	}
	metaJSON, err := res.MetaJSON()
	if err != nil {
		return err
	}
	dataJS, err := res.DataJSBytes()
	if err != nil {
		return err
	}
	turnsJS, err := res.TurnsJSBytes()
	if err != nil {
		return err
	}
	metaJS, err := res.MetaJSBytes()
	if err != nil {
		return err
	}
	var (
		files = map[assetFile][]byte{
			fileDataJS:    dataJS,
			fileTurnsJS:   turnsJS,
			fileMetaJS:    metaJS,
			fileDataJSON:  dataJSON,
			fileMetaJSON:  metaJSON,
			fileTurnsJSON: turnsJSON,
		}
	)
	for name, data := range files {
		if err := atomicWrite(filepath.Join(dir, string(name)), data); err != nil {
			return err
		}
	}
	return nil
}

func atomicWrite(path string, data []byte) error {
	var (
		tmp = path + string(tmpSuffix)
	)
	if err := os.WriteFile(tmp, data, os.FileMode(fileMode)); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
