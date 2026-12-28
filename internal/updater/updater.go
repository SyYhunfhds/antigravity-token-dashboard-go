package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/internal/config"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

type apiPath string

const (
	latestPath apiPath = "/repos/%s/releases/latest"
)

type ghAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Body        string    `json:"body"`
	PublishedAt string    `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []ghAsset `json:"assets"`
}

// Updater manages zero-leak GitHub Releases checks, SHA-256 verification, and atomic self-replacement.
type Updater struct {
	mu             sync.RWMutex
	cfg            *config.AppConfig
	cfgMgr         *config.Manager
	log            *glog.Logger
	settings       config.UpdateSettings
	currentVersion string
	exePath        string
	goos           string
	goarch         string
	etag           string
	assetURL       string
	checksumURL    string
	status         Status
	onRestart      func(exePath string, args []string)
	reconfigCh     chan struct{}
}

// NewUpdaterWithInjector constructs Updater via samber/do.
func NewUpdaterWithInjector(i do.Injector) (*Updater, error) {
	cfg, err := do.Invoke[*config.AppConfig](i)
	if err != nil {
		return nil, err
	}
	cfgMgr, err := do.Invoke[*config.Manager](i)
	if err != nil {
		return nil, err
	}
	log, err := do.Invoke[*glog.Logger](i)
	if err != nil {
		return nil, err
	}
	return New(cfg, cfgMgr, log), nil
}

// Package registers Updater into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewUpdaterWithInjector),
)

// New creates an Updater with default runtime OS/arch and executable path.
func New(cfg *config.AppConfig, cfgMgr *config.Manager, log *glog.Logger) *Updater {
	var (
		exePath, _ = os.Executable()
		settings   = cfgMgr.Settings().Update
		curVer     = strings.TrimSpace(config.AppVersion)
	)
	if curVer == "" {
		curVer = string(config.DevVersion)
	}
	var (
		isDev = strings.EqualFold(curVer, string(config.DevVersion))
		u     = &Updater{
			cfg:            cfg,
			cfgMgr:         cfgMgr,
			log:            log,
			settings:       settings,
			currentVersion: curVer,
			exePath:        exePath,
			goos:           runtime.GOOS,
			goarch:         runtime.GOARCH,
			reconfigCh:     make(chan struct{}, 1),
			status: Status{
				CurrentVersion: curVer,
				IsDev:          isDev,
				State:          StateIdle,
				UpdateEnabled:  settings.Enabled,
				UpdateRepo:     settings.Repo,
			},
		}
	)
	u.refreshFlagsLocked()
	return u
}

// SetRestartHook registers the process restart callback (shutdown HTTP -> spawn new -> quit tray).
func (u *Updater) SetRestartHook(fn func(exePath string, args []string)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.onRestart = fn
}

// CleanupOld removes any leftover <exe>.old file from a previous update.
func (u *Updater) CleanupOld() {
	u.mu.RLock()
	var (
		exe = u.exePath
	)
	u.mu.RUnlock()
	CleanupOldBinary(exe)
}

// Reconfigure applies updated YAML update settings and wakes up the background loop.
func (u *Updater) Reconfigure(next config.UpdateSettings) {
	u.mu.Lock()
	{
		if next.Repo != u.settings.Repo || next.APIBase != u.settings.APIBase {
			u.etag = ""
		}
		u.settings = next
		u.status.UpdateEnabled = next.Enabled
		u.status.UpdateRepo = next.Repo
		u.refreshFlagsLocked()
	}
	u.mu.Unlock()

	select {
	case u.reconfigCh <- struct{}{}:
	default:
	}
}

// Status returns a sanitized snapshot of the current update state.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.refreshFlagsLocked()
	return u.status
}

func (u *Updater) refreshFlagsLocked() {
	var (
		bakedWarn = config.HasBakedPrivateConfig() && !u.cfgMgr.ConfigExists()
	)
	{
		u.status.BakedPrivateWarning = bakedWarn
		u.status.CanSelfUpdate = u.status.HasUpdate &&
			!u.status.IsDev &&
			!bakedWarn &&
			u.assetURL != "" &&
			u.checksumURL != ""
	}
}

func (u *Updater) isBusyLocked() bool {
	switch u.status.State {
	case StateChecking, StateDownloading, StateVerifying, StateApplying, StateRestarting:
		return true
	default:
		return false
	}
}

// StartLoop periodically checks for new GitHub Releases until ctx is cancelled.
func (u *Updater) StartLoop(ctx context.Context) {
	var (
		startTimer = time.NewTimer(time.Duration(StartupDelay))
	)
	defer startTimer.Stop()

	select {
	case <-ctx.Done():
		return
	case <-startTimer.C:
	}

	if u.isEnabled() {
		_ = u.Check(ctx)
	}

	for {
		var (
			interval = u.checkInterval()
			timer    = time.NewTimer(interval)
		)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-u.reconfigCh:
			timer.Stop()
		case <-timer.C:
			if u.isEnabled() {
				_ = u.Check(ctx)
			}
		}
	}
}

func (u *Updater) isEnabled() bool {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.settings.Enabled
}

func (u *Updater) checkInterval() time.Duration {
	u.mu.RLock()
	var (
		mins = u.settings.CheckIntervalMinutes
	)
	u.mu.RUnlock()
	if mins < int(config.MinUpdateIntervalMinutes) {
		mins = int(config.MinUpdateIntervalMinutes)
	}
	return time.Duration(mins) * time.Minute
}

// Check queries GitHub Releases latest endpoint using an isolated zero-leak HTTP client and ETag caching.
func (u *Updater) Check(ctx context.Context) Status {
	u.mu.Lock()
	if u.isBusyLocked() {
		u.refreshFlagsLocked()
		var (
			snap = u.status
		)
		u.mu.Unlock()
		return snap
	}
	var (
		prevState     = u.status.State
		settings      = u.settings
		etag          = u.etag
		curVer        = u.currentVersion
		goos          = u.goos
		goarch        = u.goarch
		allowLoopback = isLoopbackBase(settings.APIBase)
		userAgent     = string(UserAgentPrefix) + curVer
		endpoint      = strings.TrimRight(settings.APIBase, string(PathSlash)) + fmt.Sprintf(string(latestPath), settings.Repo)
	)
	{
		u.status.State = StateChecking
		u.status.Error = ""
		u.status.Progress = 0
	}
	u.mu.Unlock()

	var (
		client = newHTTPClient(time.Duration(CheckTimeout), allowLoopback, userAgent, settings.Proxy)
	)
	defer client.CloseIdleConnections()

	req, err := newCleanReq(ctx, endpoint, userAgent, etag, true, allowLoopback)
	if err != nil {
		return u.failCheck(string(ErrBadHost))
	}

	resp, err := client.Do(req)
	if err != nil {
		return u.failCheck(string(ErrCheckFail))
	}
	defer resp.Body.Close()

	var (
		nowISO = time.Now().UTC().Format(time.RFC3339)
	)
	if resp.StatusCode == http.StatusNotModified {
		u.mu.Lock()
		defer u.mu.Unlock()
		{
			u.status.CheckedAt = nowISO
			u.status.Error = ""
		}
		if prevState == StateAvailable || prevState == StateUpToDate {
			u.status.State = prevState
		} else if u.status.HasUpdate {
			u.status.State = StateAvailable
		} else {
			u.status.State = StateUpToDate
		}
		u.refreshFlagsLocked()
		return u.status
	}

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return u.failCheck(string(ErrRateLimit))
	}
	if resp.StatusCode == http.StatusNotFound {
		return u.failCheck(string(ErrNoRelease))
	}
	if resp.StatusCode != http.StatusOK {
		return u.failCheck(string(ErrCheckFail))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(MaxReleaseBytes)))
	if err != nil {
		return u.failCheck(string(ErrCheckFail))
	}

	var (
		rel ghRelease
	)
	if err := json.Unmarshal(body, &rel); err != nil {
		return u.failCheck(string(ErrCheckFail))
	}
	if rel.Draft || rel.Prerelease || strings.TrimSpace(rel.TagName) == "" {
		return u.failCheck(string(ErrNoRelease))
	}

	latestVer, ok := ParseSemVer(rel.TagName)
	if !ok {
		return u.failCheck(string(ErrBadVersion))
	}

	var (
		expectedAsset = expectedAssetName(rel.TagName, goos, goarch)
		assetURL      string
		assetName     string
		assetSize     int64
		checksumURL   string
	)
	for _, a := range rel.Assets {
		if a.Name == expectedAsset {
			assetName = a.Name
			assetSize = a.Size
			assetURL = a.BrowserDownloadURL
		}
		if a.Name == string(ChecksumsFile) {
			checksumURL = a.BrowserDownloadURL
		}
	}

	var (
		isDev     = strings.EqualFold(curVer, string(config.DevVersion))
		hasUpdate bool
	)
	if !isDev {
		if curParsed, ok := ParseSemVer(curVer); ok {
			hasUpdate = latestVer.Compare(curParsed) > 0
		}
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	if newETag := strings.TrimSpace(resp.Header.Get(string(HeaderETag))); newETag != "" {
		u.etag = newETag
	}
	{
		u.assetURL = assetURL
		u.checksumURL = checksumURL
		u.status.LatestVersion = rel.TagName
		u.status.HasUpdate = hasUpdate
		u.status.IsDev = isDev
		u.status.ReleaseURL = rel.HTMLURL
		u.status.ReleaseNotes = rel.Body
		u.status.PublishedAt = rel.PublishedAt
		u.status.AssetName = assetName
		u.status.AssetSize = assetSize
		u.status.CheckedAt = nowISO
		u.status.Error = ""
		u.status.Progress = 0
	}
	if hasUpdate {
		u.status.State = StateAvailable
	} else {
		u.status.State = StateUpToDate
	}
	u.refreshFlagsLocked()
	return u.status
}

func (u *Updater) failCheck(msg string) Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	{
		u.status.State = StateError
		u.status.Error = msg
		u.status.CheckedAt = time.Now().UTC().Format(time.RFC3339)
	}
	u.refreshFlagsLocked()
	return u.status
}

// Apply validates eligibility and asynchronously downloads, verifies SHA-256, replaces the binary, and restarts.
func (u *Updater) Apply(ctx context.Context) (Status, error) {
	u.mu.Lock()
	u.refreshFlagsLocked()
	if u.isBusyLocked() {
		var (
			snap = u.status
		)
		u.mu.Unlock()
		return snap, errors.New(string(ErrApplyBusy))
	}
	if !u.status.HasUpdate || !u.status.CanSelfUpdate {
		var (
			snap = u.status
		)
		u.mu.Unlock()
		return snap, errors.New(string(ErrNotReady))
	}
	if u.assetURL == "" {
		var (
			snap = u.status
		)
		u.mu.Unlock()
		return snap, errors.New(string(ErrNoAsset))
	}
	if u.checksumURL == "" {
		var (
			snap = u.status
		)
		u.mu.Unlock()
		return snap, errors.New(string(ErrNoChecksum))
	}

	var (
		assetURL      = u.assetURL
		assetName     = u.status.AssetName
		assetSize     = u.status.AssetSize
		checksumURL   = u.checksumURL
		allowLoopback = isLoopbackBase(u.settings.APIBase)
		proxy         = u.settings.Proxy
		userAgent     = string(UserAgentPrefix) + u.currentVersion
		exePath       = u.exePath
		goos          = u.goos
		onRestart     = u.onRestart
	)
	{
		u.status.State = StateDownloading
		u.status.Progress = 0
		u.status.Error = ""
	}
	var (
		snap = u.status
	)
	u.mu.Unlock()

	go u.runApply(assetURL, assetName, assetSize, checksumURL, allowLoopback, proxy, userAgent, exePath, goos, onRestart)
	return snap, nil
}

func (u *Updater) runApply(
	assetURL string,
	assetName string,
	assetSize int64,
	checksumURL string,
	allowLoopback bool,
	proxy string,
	userAgent string,
	exePath string,
	goos string,
	onRestart func(exePath string, args []string),
) {
	var (
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(DownloadTimeout))
	)
	defer cancel()

	tmpDir, err := os.MkdirTemp("", string(TmpPrefix))
	if err != nil {
		u.failApply(string(ErrDownload))
		return
	}
	defer os.RemoveAll(tmpDir)

	var (
		client = newHTTPClient(time.Duration(DownloadTimeout), allowLoopback, userAgent, proxy)
	)
	defer client.CloseIdleConnections()

	// 1. Download SHA256SUMS.txt (<= 256 KiB).
	sumBytes, err := downloadBytes(ctx, client, checksumURL, userAgent, allowLoopback, int64(MaxChecksumsBytes))
	if err != nil {
		u.failApply(string(ErrNoChecksum))
		return
	}
	expectedHash, ok := ParseSHA256Sums(sumBytes, assetName)
	if !ok {
		u.failApply(string(ErrHashFail))
		return
	}

	// 2. Download archive (<= 128 MiB) with progress reporting.
	var (
		archivePath = filepath.Join(tmpDir, filepath.Base(assetName))
	)
	if err := u.downloadArchive(ctx, client, assetURL, userAgent, allowLoopback, assetSize, archivePath); err != nil {
		u.failApply(string(ErrDownload))
		return
	}

	// 3. Verify SHA-256 before extracting a single byte.
	u.setState(StateVerifying, int(MaxProgress))
	actualHash, err := HashFile(archivePath)
	if err != nil || !strings.EqualFold(actualHash, expectedHash) {
		u.failApply(string(ErrHashFail))
		return
	}

	// 4. Extract only the expected binary with zip-slip & symlink rejection.
	var (
		isZip       = strings.HasSuffix(strings.ToLower(assetName), string(ZipExt))
		expectedBin = expectedBinaryName(goos)
		extracted   = filepath.Join(tmpDir, expectedBin)
	)
	if err := ExtractBinary(archivePath, isZip, expectedBin, extracted); err != nil {
		u.failApply(string(ErrArchiveFail))
		return
	}

	// 5. Atomic cross-platform self-replace (never touching config.yaml, certs/, or stateDir).
	u.setState(StateApplying, int(MaxProgress))
	if err := ReplaceBinary(exePath, extracted); err != nil {
		u.failApply(string(ErrReplaceFail))
		return
	}

	// 6. Mark restarting, give UI a brief moment to observe the state, then trigger restart.
	u.setState(StateRestarting, int(MaxProgress))
	time.Sleep(time.Duration(RestartDelay))

	if onRestart != nil {
		onRestart(exePath, os.Args[1:])
		return
	}
	if err := SpawnReplacement(exePath, os.Args[1:]); err != nil {
		u.failApply(string(ErrRestartFail))
		return
	}
	if u.cfg != nil && u.cfg.OnStop != nil {
		u.cfg.OnStop()
	}
}

func (u *Updater) setState(st State, progress int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	{
		u.status.State = st
		u.status.Progress = progress
	}
}

func (u *Updater) failApply(msg string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	{
		u.status.State = StateError
		u.status.Error = msg
		u.status.Progress = 0
	}
	u.refreshFlagsLocked()
}

func downloadBytes(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	userAgent string,
	allowLoopback bool,
	maxBytes int64,
) ([]byte, error) {
	req, err := newCleanReq(ctx, rawURL, userAgent, "", false, allowLoopback)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(string(ErrDownload))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return nil, errors.New(string(ErrDownload))
	}
	return data, nil
}

func (u *Updater) downloadArchive(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	userAgent string,
	allowLoopback bool,
	hintSize int64,
	dstPath string,
) error {
	req, err := newCleanReq(ctx, rawURL, userAgent, "", false, allowLoopback)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return errors.New(string(ErrDownload))
	}

	var (
		total = resp.ContentLength
	)
	if total <= 0 {
		total = hintSize
	}

	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}

	var (
		buf     = make([]byte, int(CopyBufBytes))
		written int64
		lastPct = -1
		readErr error
	)
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > int64(MaxArchiveBytes) {
				_ = out.Close()
				_ = os.Remove(dstPath)
				return errors.New(string(ErrDownload))
			}
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				_ = out.Close()
				_ = os.Remove(dstPath)
				return wErr
			}
			if total > 0 {
				var (
					pct = int((written * int64(MaxProgress)) / total)
				)
				if pct > int(MaxProgress) {
					pct = int(MaxProgress)
				}
				if pct != lastPct {
					lastPct = pct
					u.setState(StateDownloading, pct)
				}
			}
		}
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			readErr = rErr
			break
		}
	}
	closeErr := out.Close()
	if readErr != nil || closeErr != nil || written == 0 {
		_ = os.Remove(dstPath)
		return errors.New(string(ErrDownload))
	}
	return nil
}

func expectedAssetName(tag string, goos string, goarch string) string {
	var (
		ext = string(TarGzExt)
	)
	if goos == string(WinOS) {
		ext = string(ZipExt)
	}
	return string(AssetPrefix) + tag + string(PreDash) + goos + string(PreDash) + goarch + ext
}

func expectedBinaryName(goos string) string {
	if goos == string(WinOS) {
		return string(WinBin)
	}
	return string(UnixBin)
}
