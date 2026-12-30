package team

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/internal/aggregator"
	"antigravity-token-dashboard-go/internal/catalog"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/dao"
	modeldo "antigravity-token-dashboard-go/internal/model/do"
	"antigravity-token-dashboard-go/internal/model/entity"
	"antigravity-token-dashboard-go/internal/rpc"
	"antigravity-token-dashboard-go/internal/telemetry"
	_ "github.com/gogf/gf/contrib/drivers/sqlite/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

const (
	DefaultTeamURL  = ""
	DefaultGroupID  = "default"
	HourSeconds     = 3600
	RetentionHours  = 30 * 24
	MicroUSDPerUSD  = 1_000_000
	SharedQuotaFile = "shared_quota.json"
	TeamDBFile      = "team-usage.db"
	MaxBatch        = 5000
)

var (
	reColor   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	reGroupID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
)

type profileRecord struct {
	Secret    string
	Nickname  string
	Color     string
	TeamGroup string
}

type hourBucket struct {
	hour      int64
	model     string
	tokens    int64
	calls     int64
	input     int64
	cached    int64
	output    int64
	costMicro int64
	hasCost   bool
}

type convoHourItem struct {
	hour       int64
	model      string
	tokens     int64
	calls      int64
	input      int64
	cached     int64
	output     int64
	costMicroF float64
	hasCost    bool
}

type convoBucketCache struct {
	turnCount int
	firstTS   string
	lastTS    string
	lastStep  int
	items     []convoHourItem
}

// Client handles hourly family/team usage sync over HTTPS with custom CA verification,
// sharing ~/.antigravity-token-dashboard/team-usage.db with the Python client.
type Client struct {
	mu             sync.Mutex
	log            *glog.Logger
	stateDir       string
	baseURL        string
	httpClient     *http.Client
	disabled       bool
	dbReady        bool
	profile        profileRecord
	shared         snapData
	hasSnap        bool
	revision       string
	cursor         string
	lastSync       *int64
	lastPullAt     time.Time
	nextMeta       time.Time
	status         string
	groups         []map[string]string
	supportsColors bool
	supportsGroups bool
	groupEpoch     int
	sharedQuota    *aggregator.SharedQuotaState
	peekMap        map[string]*peekEntry
	flightMap      map[string]chan struct{}
	cachedBuckets  []hourBucket
	convoBuckets   map[string]convoBucketCache
	sent           map[bucketKey]bucketVal
	sentName       string
	sentColor      string
	hasColor       bool
	sentQuota      map[string]quotaItem
	quotaTimes     map[string]int64
	lastFull       int64
	lastGen        string
	restored       bool
	catalogVer     int
	latestRel      int
	forcePost      bool
	failCount      int
	nextRetry      time.Time
}

// NewClientWithInjector creates the team usage Client via samber/do.
func NewClientWithInjector(i do.Injector) (*Client, error) {
	cfg, err := do.Invoke[*config.AppConfig](i)
	if err != nil {
		return nil, err
	}
	log, err := do.Invoke[*glog.Logger](i)
	if err != nil {
		return nil, err
	}
	return NewClient(cfg.StateDir, cfg.TeamURL, cfg.TeamCAPath, cfg.DisableTeam, log), nil
}

// Package registers the team Client into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewClientWithInjector),
)

type TeamConnCap int

const (
	TeamMaxIdle  TeamConnCap = 4
	TeamHostIdle TeamConnCap = 2
	TeamHostMax  TeamConnCap = 4
)

type TeamTimeCap time.Duration

const (
	TeamReqCap      TeamTimeCap = TeamTimeCap(10 * time.Second)
	TeamIdleTTL     TeamTimeCap = TeamTimeCap(30 * time.Second)
	TeamTLSCap      TeamTimeCap = TeamTimeCap(10 * time.Second)
	TeamExpectCap   TeamTimeCap = TeamTimeCap(1 * time.Second)
	TeamBackoffBase TeamTimeCap = TeamTimeCap(1 * time.Minute)
	TeamBackoffMax  TeamTimeCap = TeamTimeCap(15 * time.Minute)
)

type TeamShiftCap int

const (
	TeamMaxShift TeamShiftCap = 4
)

type TeamByteCap int64

const (
	TeamDrainCap TeamByteCap = 64 * 1024
)

func newTeamCli(tlsCfg *tls.Config) *http.Client {
	return &http.Client{
		Timeout: time.Duration(TeamReqCap),
		Transport: &http.Transport{
			TLSClientConfig:       tlsCfg,
			DisableCompression:    false,
			MaxIdleConns:          int(TeamMaxIdle),
			MaxIdleConnsPerHost:   int(TeamHostIdle),
			MaxConnsPerHost:       int(TeamHostMax),
			IdleConnTimeout:       time.Duration(TeamIdleTTL),
			TLSHandshakeTimeout:   time.Duration(TeamTLSCap),
			ExpectContinueTimeout: time.Duration(TeamExpectCap),
		},
	}
}

func drainBody(body io.ReadCloser) {
	if body == nil {
		return
	}
	{
		_, _ = io.Copy(io.Discard, io.LimitReader(body, int64(TeamDrainCap)))
		_ = body.Close()
	}
}

func resolveCAPEM(caPath string) []byte {
	var (
		trimmed = strings.TrimSpace(caPath)
	)
	if trimmed != "" {
		if raw, err := os.ReadFile(trimmed); err == nil && len(raw) > 0 {
			return raw
		}
	}
	if built, ok := config.BuiltCAPEM(); ok {
		return built
	}
	return nil
}

func isTLSErr(err error) bool {
	if err == nil {
		return false
	}
	var (
		unk x509.UnknownAuthorityError
		inv x509.CertificateInvalidError
		hst x509.HostnameError
	)
	return errors.As(err, &unk) || errors.As(err, &inv) || errors.As(err, &hst)
}

func NewClient(stateDir, baseURL, caPath string, disabled bool, log *glog.Logger) *Client {
	if log == nil {
		log = g.Log()
	}
	if baseURL == "" {
		baseURL = DefaultTeamURL
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")

	var (
		caPEM  = resolveCAPEM(caPath)
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	)
	if len(caPEM) > 0 {
		var (
			pool = x509.NewCertPool()
		)
		if pool.AppendCertsFromPEM(caPEM) {
			tlsCfg.RootCAs = pool
		}
	}

	initStatus := "等待首次同步"
	if disabled {
		initStatus = "已禁用家庭组同步"
	} else if baseURL == "" {
		initStatus = "未配置遥测服务端地址"
	}

	c := &Client{
		log:            log,
		stateDir:       stateDir,
		baseURL:        baseURL,
		disabled:       disabled,
		httpClient:     newTeamCli(tlsCfg),
		shared:         emptySnap(),
		status:         initStatus,
		supportsColors: true,
		groups: []map[string]string{
			{"id": "default", "name": "家庭组 1"},
			{"id": "group2", "name": "家庭组 2"},
		},
		peekMap:      make(map[string]*peekEntry),
		flightMap:    make(map[string]chan struct{}),
		convoBuckets: make(map[string]convoBucketCache),
		sent:         make(map[bucketKey]bucketVal),
		sentQuota:    make(map[string]quotaItem),
		quotaTimes:   make(map[string]int64),
		forcePost:    true,
	}
	_ = c.ensureProfile(context.Background())
	c.loadSharedQuota()
	return c
}

func (c *Client) dbPath() string {
	return filepath.Join(c.stateDir, TeamDBFile)
}

// Reconfigure hot-reloads team sync enablement, server URL, and optional custom CA certificate.
func (c *Client) Reconfigure(teamEnabled bool, baseURL, caPath string) {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultTeamURL
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")

	var (
		caPEM  = resolveCAPEM(caPath)
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	)
	if len(caPEM) > 0 {
		var (
			pool = x509.NewCertPool()
		)
		if pool.AppendCertsFromPEM(caPEM) {
			tlsCfg.RootCAs = pool
		}
	}

	c.mu.Lock()
	var (
		prev = c.httpClient
	)
	{
		c.disabled = !teamEnabled
		c.baseURL = baseURL
		c.shared = emptySnap()
		c.hasSnap = false
		c.revision = ""
		c.cursor = ""
		c.lastPullAt = time.Time{}
		c.nextMeta = time.Time{}
		c.peekMap = make(map[string]*peekEntry)
		c.flightMap = make(map[string]chan struct{})
		c.httpClient = newTeamCli(tlsCfg)
		c.sent = make(map[bucketKey]bucketVal)
		c.sentName = ""
		c.sentColor = ""
		c.hasColor = false
		c.supportsColors = true
		c.sentQuota = make(map[string]quotaItem)
		c.quotaTimes = make(map[string]int64)
		c.lastFull = 0
		c.lastGen = ""
		c.restored = false
		c.forcePost = true
		c.failCount = 0
		c.nextRetry = time.Time{}
	}
	c.removeCheckpoint()
	if c.disabled {
		c.status = "已禁用家庭组同步"
	} else if c.baseURL == "" {
		c.status = "未配置遥测服务端地址"
	} else {
		c.status = "等待同步"
	}
	c.mu.Unlock()

	if prev != nil {
		prev.CloseIdleConnections()
	}
}

func (c *Client) ensureGDB(ctx context.Context) error {
	if c.dbReady {
		return nil
	}
	if err := os.MkdirAll(c.stateDir, 0o700); err != nil {
		return err
	}
	p := filepath.ToSlash(c.dbPath())
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "_pragma=busy_timeout(5000)"}
	gdb.SetConfigGroup("default", gdb.ConfigGroup{
		gdb.ConfigNode{
			Type: "sqlite",
			Name: u.String(),
		},
	})
	db := dao.Profile.DB()
	_, err := db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS profile (
			slot INTEGER PRIMARY KEY CHECK(slot = 1),
			secret TEXT NOT NULL,
			nickname TEXT NOT NULL,
			color TEXT,
			team_group TEXT
		);
	`)
	if err != nil {
		return err
	}
	ensureColumn(ctx, db, dao.Profile.Table(), dao.Profile.Columns().Color, "TEXT")
	ensureColumn(ctx, db, dao.Profile.Table(), dao.Profile.Columns().TeamGroup, "TEXT")
	c.dbReady = true
	return nil
}

func ensureColumn(ctx context.Context, db gdb.DB, table, col, typ string) {
	records, err := db.GetAll(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return
	}
	for _, r := range records {
		if r["name"].String() == col {
			return
		}
	}
	_, _ = db.Exec(ctx, "ALTER TABLE "+table+" ADD COLUMN "+col+" "+typ)
}

func (c *Client) ensureProfile(ctx context.Context) error {
	if err := c.ensureGDB(ctx); err != nil {
		return err
	}

	cols := dao.Profile.Columns()
	var row *entity.Profile
	if err := dao.Profile.Ctx(ctx).Where(cols.Slot, 1).Scan(&row); err != nil {
		return err
	}
	if row == nil {
		var (
			buf      = make([]byte, 32)
			initGrp  = DefaultGroupID
			builtGrp = strings.TrimSpace(config.BuiltTeamGroup)
		)
		if builtGrp != "" && ValidGroupID(builtGrp) {
			initGrp = builtGrp
		}
		_, _ = rand.Read(buf)
		var (
			secret   = hex.EncodeToString(buf)
			sum      = sha256.Sum256(buf)
			nickname = "成员 " + hex.EncodeToString(sum[:])[:8]
		)
		_, err := dao.Profile.Ctx(ctx).Data(modeldo.Profile{
			Slot:      1,
			Secret:    secret,
			Nickname:  nickname,
			TeamGroup: initGrp,
		}).InsertIgnore()
		if err != nil {
			return err
		}
		if err := dao.Profile.Ctx(ctx).Where(cols.Slot, 1).Scan(&row); err != nil {
			return err
		}
	}
	if row == nil {
		return fmt.Errorf("profile row missing after insert")
	}

	grp := DefaultGroupID
	if ValidGroupID(row.TeamGroup) {
		grp = row.TeamGroup
	}
	c.profile = profileRecord{
		Secret:    row.Secret,
		Nickname:  row.Nickname,
		Color:     row.Color,
		TeamGroup: grp,
	}
	return nil
}

func memberIDFromSecret(secretHex string) string {
	raw, err := hex.DecodeString(secretHex)
	if err != nil || len(raw) == 0 {
		sum := sha256.Sum256([]byte(secretHex))
		return hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (c *Client) loadSharedQuota() {
	raw, err := os.ReadFile(filepath.Join(c.stateDir, SharedQuotaFile))
	if err != nil {
		return
	}
	var sq aggregator.SharedQuotaState
	if json.Unmarshal(raw, &sq) == nil && len(sq.Buckets) > 0 {
		c.sharedQuota = &sq
	}
}

func (c *Client) SharedQuota() *aggregator.SharedQuotaState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sharedQuota
}

func ValidColor(v string) bool {
	return v == "" || reColor.MatchString(v)
}

func ValidGroupID(v string) bool {
	return reGroupID.MatchString(v)
}

func ValidNickname(v string) bool {
	return len(v) > 0 && len([]rune(v)) <= 32 && strings.TrimSpace(v) == v
}

// Rename updates nickname and optional color in team-usage.db via GoFrame dao.Profile.
func (c *Client) Rename(nickname string, color *string) string {
	c.mu.Lock()
	defer c.mu.Unlock()

	ctx := context.Background()
	if err := c.ensureGDB(ctx); err == nil {
		cols := dao.Profile.Columns()
		if color == nil {
			_, _ = dao.Profile.Ctx(ctx).Data(modeldo.Profile{Nickname: nickname}).Where(cols.Slot, 1).Update()
		} else {
			col := strings.ToLower(*color)
			var arg any
			if col != "" {
				arg = col
			}
			_, _ = dao.Profile.Ctx(ctx).Data(g.Map{
				cols.Nickname: nickname,
				cols.Color:    arg,
			}).Where(cols.Slot, 1).Update()
			c.profile.Color = col
		}
	} else if color != nil {
		c.profile.Color = strings.ToLower(*color)
	}
	{
		c.profile.Nickname = nickname
		c.failCount = 0
		c.nextRetry = time.Time{}
	}
	return c.profile.Color
}

// ResetBackoff clears consecutive failure backoff so the next sync attempts immediately.
func (c *Client) ResetBackoff() {
	c.mu.Lock()
	{
		c.failCount = 0
		c.nextRetry = time.Time{}
	}
	c.mu.Unlock()
}

// SetGroup switches the active family group in team-usage.db via GoFrame dao.Profile.
func (c *Client) SetGroup(groupID string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.profile.TeamGroup == groupID {
		return groupID, false
	}
	ctx := context.Background()
	if err := c.ensureGDB(ctx); err == nil {
		cols := dao.Profile.Columns()
		_, _ = dao.Profile.Ctx(ctx).Data(modeldo.Profile{TeamGroup: groupID}).Where(cols.Slot, 1).Update()
	}
	{
		c.profile.TeamGroup = groupID
		c.groupEpoch++
		c.shared = emptySnap()
		c.hasSnap = false
		c.revision = ""
		c.cursor = ""
		c.lastSync = nil
		c.lastPullAt = time.Time{}
		c.status = "正在切换家庭组…"
		c.sharedQuota = nil
		c.peekMap = make(map[string]*peekEntry)
		c.sent = make(map[bucketKey]bucketVal)
		c.sentName = ""
		c.sentColor = ""
		c.hasColor = false
		c.sentQuota = make(map[string]quotaItem)
		c.quotaTimes = make(map[string]int64)
		c.lastFull = 0
		c.lastGen = ""
		c.restored = true
		c.forcePost = true
		c.failCount = 0
		c.nextRetry = time.Time{}
	}
	{
		c.removeCheckpoint()
		_ = os.Remove(filepath.Join(c.stateDir, SharedQuotaFile))
	}
	return groupID, true
}

// View returns the exact JSON payload expected by dashboard/js/team-usage.js.
func (c *Client) View(knownRevision string) map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()

	_ = c.ensureProfile(context.Background())
	member := memberIDFromSecret(c.profile.Secret)
	var colorVal any
	if c.profile.Color != "" {
		colorVal = c.profile.Color
	}
	var revVal any
	if c.revision != "" {
		revVal = c.revision
	}
	var lastSyncVal any
	if c.lastSync != nil {
		lastSyncVal = *c.lastSync
	}

	view := map[string]any{
		"member":   member,
		"nickname": c.profile.Nickname,
		"color":    colorVal,
		"group":    c.profile.TeamGroup,
		"groups":   c.groups,
		"status":   c.status,
		"lastSync": lastSyncVal,
		"revision": revVal,
	}

	if knownRevision == "" || knownRevision != c.revision {
		view["members"] = c.shared.Members
		view["rows"] = c.shared.Rows
		view["hourly"] = c.shared.Hourly
		view["cycle_splits"] = c.shared.CycleSplits
		view["member_colors"] = copyOwnColors(c.shared.MemberColors, member, c.profile.Color)
	}
	return view
}

func (c *Client) usageURL(groupID string, cursor string) string {
	return buildUsageURL(c.baseURL, groupID, cursor)
}

func buildConvoHours(turns []telemetry.Turn) []convoHourItem {
	type bucketKey struct {
		hour  int64
		model string
	}
	var (
		agg = make(map[bucketKey]*convoHourItem)
	)
	for i := range turns {
		var (
			t   = &turns[i]
			sec int64
		)
		if !t.ParsedAt.IsZero() {
			sec = t.ParsedAt.UTC().Unix()
		} else {
			ts, err := time.Parse(time.RFC3339Nano, t.Timestamp)
			if err != nil {
				continue
			}
			sec = ts.UTC().Unix()
		}
		var (
			hr = (sec / HourSeconds) * HourSeconds
			k  = bucketKey{hour: hr, model: t.ModelID}
		)
		v, ok := agg[k]
		if !ok {
			v = &convoHourItem{hour: hr, model: t.ModelID, hasCost: true}
			agg[k] = v
		}
		{
			v.tokens += t.PromptTokensUncached + t.CachedTokens + t.OutputTokensTotal
			v.calls++
			v.input += t.PromptTokensUncached
			v.cached += t.CachedTokens
			v.output += t.OutputTokensTotal
		}
		if t.EstimatedCostUSD != nil && v.hasCost {
			v.costMicroF += *t.EstimatedCostUSD * MicroUSDPerUSD
		} else {
			v.hasCost = false
		}
	}
	var (
		out = make([]convoHourItem, 0, len(agg))
	)
	for _, v := range agg {
		out = append(out, *v)
	}
	return out
}

func aggregateBucketsIncremental(
	turnsByConvo map[string][]telemetry.Turn,
	cache map[string]convoBucketCache,
	oldest, now int64,
) []hourBucket {
	type bucketKey struct {
		hour  int64
		model string
	}
	type bucketVal struct {
		tokens, calls, input, cached, output int64
		costMicro                            float64
		hasCost                              bool
	}
	var (
		agg = make(map[bucketKey]*bucketVal)
	)
	for cid, turns := range turnsByConvo {
		var (
			n = len(turns)
		)
		if n == 0 {
			delete(cache, cid)
			continue
		}
		var (
			firstTS  = turns[0].Timestamp
			lastTS   = turns[n-1].Timestamp
			lastStep = turns[n-1].StepIdx
			entry, ok = cache[cid]
		)
		if !ok || entry.turnCount != n || entry.firstTS != firstTS || entry.lastTS != lastTS || entry.lastStep != lastStep {
			entry = convoBucketCache{
				turnCount: n,
				firstTS:   firstTS,
				lastTS:    lastTS,
				lastStep:  lastStep,
				items:     buildConvoHours(turns),
			}
			cache[cid] = entry
		}
		for i := range entry.items {
			var (
				it = &entry.items[i]
			)
			if it.hour < oldest || it.hour > now {
				continue
			}
			var (
				k = bucketKey{hour: it.hour, model: it.model}
			)
			v, exists := agg[k]
			if !exists {
				v = &bucketVal{hasCost: true}
				agg[k] = v
			}
			{
				v.tokens += it.tokens
				v.calls += it.calls
				v.input += it.input
				v.cached += it.cached
				v.output += it.output
			}
			if it.hasCost && v.hasCost {
				v.costMicro += it.costMicroF
			} else {
				v.hasCost = false
			}
		}
	}
	for cid := range cache {
		if _, alive := turnsByConvo[cid]; !alive {
			delete(cache, cid)
		}
	}

	var (
		out = make([]hourBucket, 0, len(agg))
	)
	for k, v := range agg {
		var (
			cm int64
		)
		if v.hasCost {
			cm = int64(math.Round(v.costMicro))
		}
		out = append(out, hourBucket{
			hour:      k.hour,
			model:     k.model,
			tokens:    v.tokens,
			calls:     v.calls,
			input:     v.input,
			cached:    v.cached,
			output:    v.output,
			costMicro: cm,
			hasCost:   v.hasCost,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].hour != out[j].hour {
			return out[i].hour < out[j].hour
		}
		return out[i].model < out[j].model
	})
	if len(out) > MaxBatch {
		out = out[len(out)-MaxBatch:]
	}
	return out
}

func pruneBuckets(src []hourBucket, oldest, now int64) []hourBucket {
	var (
		out = make([]hourBucket, 0, len(src))
	)
	for _, b := range src {
		if b.hour >= oldest && b.hour <= now {
			out = append(out, b)
		}
	}
	return out
}

func (c *Client) acceptGenLocked(gen string) {
	if gen != "" && c.lastGen != "" && gen != c.lastGen {
		{
			c.sentQuota = make(map[string]quotaItem)
			c.quotaTimes = make(map[string]int64)
			c.shared = emptySnap()
			c.hasSnap = false
			c.revision = ""
			c.cursor = ""
			c.lastPullAt = time.Time{}
			c.peekMap = make(map[string]*peekEntry)
			c.sharedQuota = nil
			c.lastFull = 0
			c.forcePost = true
		}
		{
			c.removeCheckpoint()
			_ = os.Remove(filepath.Join(c.stateDir, SharedQuotaFile))
		}
	}
	if gen != "" {
		c.lastGen = gen
	}
}

func (c *Client) applyRespMetaLocked(hdr http.Header) string {
	var (
		hdrColor   = hdr.Get(string(HeaderColor))
		hdrGroup   = hdr.Get(string(HeaderGroup))
		hdrCatalog = hdr.Get(string(HeaderCatalog))
		hdrRelease = hdr.Get(string(HeaderRelease))
		hdrETag    = hdr.Get(string(HeaderETag))
	)
	if hdrColor != "" {
		c.supportsColors = hdrColor == string(ValTrue)
		if !c.supportsColors {
			c.hasColor = false
		}
	}
	if hdrGroup != "" {
		c.supportsGroups = hdrGroup == string(ValTrue)
	}
	if ver, ok := parseIntHeader(hdrCatalog); ok && ver > c.catalogVer {
		c.catalogVer = ver
	}
	if rel, ok := parseIntHeader(hdrRelease); ok {
		c.latestRel = rel
	}
	return parseGen(hdrETag)
}

func (c *Client) doUsagePost(
	ctx context.Context,
	httpCli *http.Client,
	groupID string,
	secret string,
	plainJSON []byte,
) (*http.Response, error) {
	var (
		bodyBytes, zipped = compressPostBody(plainJSON)
		targetURL         = c.usageURL(groupID, "")
	)
	send := func(payload []byte, isGzip bool) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		{
			req.Header.Set(string(HeaderContentType), string(ValMimeJSON))
			req.Header.Set(string(HeaderUsage), string(ValTrue))
			req.Header.Set(string(HeaderAuth), string(ValBearer)+secret)
		}
		if isGzip {
			req.Header.Set(string(HeaderContentEnc), string(ValGzip))
		}
		return httpCli.Do(req)
	}

	resp, err := send(bodyBytes, zipped)
	if err != nil {
		return nil, err
	}
	if zipped && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnsupportedMediaType) {
		drainBody(resp.Body)
		return send(plainJSON, false)
	}
	return resp, nil
}

func buildUploadJSON(
	nickname string,
	batch []hourBucket,
	sendColor bool,
	color string,
	quota map[string]quotaItem,
	now int64,
) ([]byte, error) {
	var (
		rows   = make([]any, 0, len(batch))
		hourly = make([]any, 0, len(batch))
	)
	for _, b := range batch {
		rows = append(rows, []any{b.hour, b.model, b.tokens})
		var (
			costAny any
		)
		if b.hasCost {
			costAny = b.costMicro
		}
		hourly = append(hourly, []any{b.hour, b.model, b.calls, b.input, b.cached, b.output, costAny})
	}
	var (
		upload = map[string]any{
			"nickname": nickname,
			"rows":     rows,
			"hourly":   hourly,
		}
	)
	if sendColor {
		upload["color"] = color
	}
	if len(quota) > 0 {
		upload["account_quota"] = map[string]any{
			"observed_at": now,
			"buckets":     quota,
		}
	}
	return encodeCompactNoEscape(upload)
}

func backoffDelay(failCount int) time.Duration {
	var (
		shift = failCount - 1
	)
	if shift < 0 {
		shift = 0
	}
	if shift > int(TeamMaxShift) {
		shift = int(TeamMaxShift)
	}
	var (
		d = time.Duration(TeamBackoffBase) << shift
	)
	if d > time.Duration(TeamBackoffMax) {
		return time.Duration(TeamBackoffMax)
	}
	return d
}

// Sync performs background upload-only synchronization (0 GET /v1/usage).
// It diffs local hourly buckets, profile, and live quota against persisted checkpoint state,
// uploads only dirty changes with gzip compression (>=768 B) and plain-JSON fallback on 400/415,
// and detects server rebuilds via 204 ETag generation.
func (c *Client) Sync(turnsByConvo map[string][]telemetry.Turn, liveQuota *rpc.LiveQuotaSummary, cat *catalog.Catalog) {
	var (
		ctx            = context.Background()
		nowTime        = time.Now()
		now            = nowTime.UTC().Unix()
		oldest, newest = hourBounds(now)
	)
	c.mu.Lock()
	if c.disabled {
		c.status = string(NoteOff)
		c.mu.Unlock()
		return
	}
	if c.baseURL == "" {
		c.status = string(NoteNoURL)
		c.mu.Unlock()
		return
	}
	if !c.nextRetry.IsZero() && nowTime.Before(c.nextRetry) {
		c.mu.Unlock()
		return
	}
	_ = c.ensureProfile(ctx)
	var (
		profile     = c.profile
		member      = memberIDFromSecret(profile.Secret)
		epoch       = c.groupEpoch
		httpCli     = c.httpClient
		prevBuckets = c.cachedBuckets
	)
	if !c.restored {
		c.restoreCheckpointLocked(member, profile.TeamGroup, oldest)
		c.restored = true
	}
	if c.sharedQuota != nil && c.sharedQuota.UpdatedAt < oldest {
		c.sharedQuota = nil
		_ = os.Remove(filepath.Join(c.stateDir, SharedQuotaFile))
	}
	c.mu.Unlock()

	var (
		buckets []hourBucket
	)
	if turnsByConvo != nil {
		c.mu.Lock()
		if c.convoBuckets == nil {
			c.convoBuckets = make(map[string]convoBucketCache, len(turnsByConvo))
		}
		buckets = aggregateBucketsIncremental(turnsByConvo, c.convoBuckets, oldest, newest)
		c.cachedBuckets = buckets
		c.mu.Unlock()
	} else {
		buckets = pruneBuckets(prevBuckets, oldest, newest)
	}

	var (
		observed = make(map[bucketKey]bucketVal, len(buckets))
	)
	for _, b := range buckets {
		observed[bucketKey{Hour: b.hour, Model: b.model}] = bucketVal{
			Tokens:    b.tokens,
			Calls:     b.calls,
			Input:     b.input,
			Cached:    b.cached,
			Output:    b.output,
			CostMicro: b.costMicro,
			HasCost:   b.hasCost,
		}
	}

	var (
		reportedQuota = collectLiveQuota(liveQuota)
	)

	c.mu.Lock()
	if epoch != c.groupEpoch {
		c.mu.Unlock()
		return
	}
	var (
		expired = false
	)
	for k := range c.sent {
		if k.Hour < oldest {
			delete(c.sent, k)
			expired = true
		}
	}
	for k, ts := range c.quotaTimes {
		if ts < oldest {
			{
				delete(c.quotaTimes, k)
				delete(c.sentQuota, k)
				expired = true
			}
		}
	}
	var (
		full    = c.lastFull == 0 || c.forcePost
		changes = make([]hourBucket, 0, len(buckets))
	)
	for _, b := range buckets {
		var (
			k = bucketKey{Hour: b.hour, Model: b.model}
			v = observed[k]
		)
		if full {
			changes = append(changes, b)
			continue
		}
		if prev, ok := c.sent[k]; !ok || prev != v {
			changes = append(changes, b)
		}
	}
	var (
		quotaChanges = diffQuotaChanges(reportedQuota, c.sentQuota, c.quotaTimes, c.sharedQuota, now, full)
		nameChanged  = profile.Nickname != c.sentName
		sendColor    = c.supportsColors && (full || !c.hasColor || c.sentColor != profile.Color)
		shouldUpload = full || len(changes) > 0 || nameChanged || len(quotaChanges) > 0 || sendColor
		needSaveOnly = !shouldUpload && expired && c.lastFull > 0
		cpOnly       uploadCheckpoint
	)
	if needSaveOnly {
		cpOnly = c.buildCheckpointLocked(member, profile.TeamGroup)
	}
	c.mu.Unlock()

	if !shouldUpload {
		if needSaveOnly {
			c.saveCheckpoint(cpOnly)
		}
		_ = cat
		return
	}

	var (
		batchCount = 1
	)
	if len(changes) > MaxBatch {
		batchCount = (len(changes) + MaxBatch - 1) / MaxBatch
	}
	var (
		postGen   string
		colorSent = false
	)
	for idx := 0; idx < batchCount; idx++ {
		c.mu.Lock()
		if epoch != c.groupEpoch {
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()

		var (
			start = idx * MaxBatch
			end   = start + MaxBatch
		)
		if end > len(changes) {
			end = len(changes)
		}
		var (
			batch         = changes[start:end]
			batchQuota    map[string]quotaItem
			batchColor    = idx == 0 && sendColor
		)
		if idx == 0 {
			batchQuota = quotaChanges
		}
		bodyBytes, err := buildUploadJSON(profile.Nickname, batch, batchColor, profile.Color, batchQuota, now)
		if err != nil {
			c.recordFailure(epoch, string(NoteFail), nowTime)
			return
		}

		resp, postErr := c.doUsagePost(ctx, httpCli, profile.TeamGroup, profile.Secret, bodyBytes)
		if postErr != nil {
			c.log.Warningf(ctx, "家庭组上报失败：%v", postErr)
			if isTLSErr(postErr) {
				c.recordFailure(epoch, string(NoteBadTLS), nowTime)
			} else {
				c.recordFailure(epoch, string(NoteFail), nowTime)
			}
			return
		}
		if resp.StatusCode == http.StatusBadRequest && batchColor {
			drainBody(resp.Body)
			fallbackBytes, fbErr := buildUploadJSON(profile.Nickname, batch, false, "", batchQuota, now)
			if fbErr != nil {
				c.recordFailure(epoch, string(NoteFail), nowTime)
				return
			}
			resp, postErr = c.doUsagePost(ctx, httpCli, profile.TeamGroup, profile.Secret, fallbackBytes)
			if postErr != nil {
				c.log.Warningf(ctx, "家庭组上报回退失败：%v", postErr)
				if isTLSErr(postErr) {
					c.recordFailure(epoch, string(NoteBadTLS), nowTime)
				} else {
					c.recordFailure(epoch, string(NoteFail), nowTime)
				}
				return
			}
			batchColor = false
		}
		drainBody(resp.Body)

		if resp.StatusCode == http.StatusNotFound && profile.TeamGroup != DefaultGroupID {
			c.mu.Lock()
			if epoch == c.groupEpoch {
				c.lastFull = 0
				c.status = string(NoteBadGrp)
			}
			c.mu.Unlock()
			return
		}
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
			c.log.Warningf(ctx, "家庭组上报返回 HTTP %d", resp.StatusCode)
			if resp.StatusCode >= http.StatusInternalServerError {
				c.recordFailure(epoch, string(NoteFail), nowTime)
			} else {
				c.mu.Lock()
				if epoch == c.groupEpoch {
					c.status = string(NoteFail)
				}
				c.mu.Unlock()
			}
			return
		}

		c.mu.Lock()
		if epoch != c.groupEpoch {
			c.mu.Unlock()
			return
		}
		if g := c.applyRespMetaLocked(resp.Header); g != "" {
			postGen = g
		}
		if batchColor && c.supportsColors {
			colorSent = true
		}
		if len(batchQuota) > 0 {
			for k, v := range batchQuota {
				c.sentQuota[k] = v
				c.quotaTimes[k] = now
			}
		}
		c.mu.Unlock()
	}

	var (
		saveCP bool
		cp     uploadCheckpoint
	)
	c.mu.Lock()
	if epoch != c.groupEpoch {
		c.mu.Unlock()
		return
	}
	var (
		ts = now
	)
	{
		c.sent = observed
		c.sentName = profile.Nickname
		if colorSent {
			c.sentColor = profile.Color
			c.hasColor = true
		}
		c.lastSync = &ts
		c.status = string(NoteSynced)
		c.failCount = 0
		c.nextRetry = time.Time{}
		c.forcePost = false
		if full {
			c.lastFull = now
		}
		c.acceptGenLocked(postGen)
	}
	if c.lastFull > 0 {
		saveCP = true
		cp = c.buildCheckpointLocked(member, profile.TeamGroup)
	}
	c.mu.Unlock()

	if saveCP {
		c.saveCheckpoint(cp)
	}
	_ = cat
}

func (c *Client) recordFailure(epoch int, msg string, now time.Time) {
	c.mu.Lock()
	if epoch == c.groupEpoch {
		c.status = msg
		c.failCount++
		c.nextRetry = now.Add(backoffDelay(c.failCount))
	}
	c.mu.Unlock()
}
