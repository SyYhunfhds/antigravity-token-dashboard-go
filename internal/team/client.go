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
	"strconv"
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
	status         string
	groups         []map[string]string
	supportsColors bool
	supportsGroups bool
	groupEpoch     int
	sharedQuota    *aggregator.SharedQuotaState
	peekMap        map[string]*peekEntry
	peekFlight     map[string]chan struct{}
	cachedBuckets  []hourBucket
	convoBuckets   map[string]convoBucketCache
	lastPostHash   string
	lastPostAt     time.Time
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
	TeamReqCap       TeamTimeCap = TeamTimeCap(10 * time.Second)
	TeamIdleTTL      TeamTimeCap = TeamTimeCap(10 * time.Second)
	TeamTLSCap       TeamTimeCap = TeamTimeCap(10 * time.Second)
	TeamExpectCap    TeamTimeCap = TeamTimeCap(1 * time.Second)
	TeamHeartbeatGap TeamTimeCap = TeamTimeCap(12 * time.Minute)
	TeamBackoffBase  TeamTimeCap = TeamTimeCap(1 * time.Minute)
	TeamBackoffMax   TeamTimeCap = TeamTimeCap(15 * time.Minute)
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
		log:        log,
		stateDir:   stateDir,
		baseURL:    baseURL,
		disabled:   disabled,
		httpClient: newTeamCli(tlsCfg),
		shared:     emptySnap(),
		status: initStatus,
		groups: []map[string]string{
			{"id": "default", "name": "家庭组 1"},
			{"id": "group2", "name": "家庭组 2"},
		},
		peekMap:      make(map[string]*peekEntry),
		peekFlight:   make(map[string]chan struct{}),
		convoBuckets: make(map[string]convoBucketCache),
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
		c.peekMap = make(map[string]*peekEntry)
		c.peekFlight = make(map[string]chan struct{})
		c.httpClient = newTeamCli(tlsCfg)
		c.forcePost = true
		c.lastPostHash = ""
		c.failCount = 0
		c.nextRetry = time.Time{}
	}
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
		c.forcePost = true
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
		c.status = "正在切换家庭组…"
		c.sharedQuota = nil
		c.peekMap = make(map[string]*peekEntry)
		c.forcePost = true
		c.lastPostHash = ""
		c.lastPostAt = time.Time{}
		c.failCount = 0
		c.nextRetry = time.Time{}
	}
	_ = os.Remove(filepath.Join(c.stateDir, SharedQuotaFile))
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

func calcUploadDigest(
	profile profileRecord,
	sendColors bool,
	buckets []hourBucket,
	quotaBuckets map[string]map[string]any,
) string {
	var (
		h   = sha256.New()
		sep = []byte{'|'}
	)
	{
		_, _ = h.Write([]byte(profile.TeamGroup))
		_, _ = h.Write(sep)
		_, _ = h.Write([]byte(profile.Nickname))
		_, _ = h.Write(sep)
		if sendColors {
			_, _ = h.Write([]byte(profile.Color))
		}
		_, _ = h.Write(sep)
	}
	for _, b := range buckets {
		var (
			line = strconv.FormatInt(b.hour, 10) + "," + b.model + "," +
				strconv.FormatInt(b.tokens, 10) + "," +
				strconv.FormatInt(b.calls, 10) + "," +
				strconv.FormatInt(b.input, 10) + "," +
				strconv.FormatInt(b.cached, 10) + "," +
				strconv.FormatInt(b.output, 10) + "," +
				strconv.FormatInt(b.costMicro, 10) + "," +
				strconv.FormatBool(b.hasCost) + ";"
		)
		_, _ = h.Write([]byte(line))
	}
	if len(quotaBuckets) > 0 {
		var (
			keys = make([]string, 0, len(quotaBuckets))
		)
		for k := range quotaBuckets {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			var (
				qb = quotaBuckets[k]
			)
			raw, _ := json.Marshal(qb)
			{
				_, _ = h.Write([]byte(k))
				_, _ = h.Write(sep)
				_, _ = h.Write(raw)
				_, _ = h.Write(sep)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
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

// Sync uploads recent hourly totals & live quota (with Bearer secret) only when changed or heartbeat is due,
// and pulls the latest team snapshot via conditional GET with If-None-Match.
func (c *Client) Sync(turnsByConvo map[string][]telemetry.Turn, liveQuota *rpc.LiveQuotaSummary, cat *catalog.Catalog) {
	var (
		ctx     = context.Background()
		nowTime = time.Now()
	)
	c.mu.Lock()
	if c.disabled {
		c.status = "已禁用家庭组同步"
		c.mu.Unlock()
		return
	}
	if c.baseURL == "" {
		c.status = "未配置遥测服务端地址"
		c.mu.Unlock()
		return
	}
	if !c.nextRetry.IsZero() && nowTime.Before(c.nextRetry) {
		c.mu.Unlock()
		return
	}
	_ = c.ensureProfile(ctx)
	var (
		profile      = c.profile
		prevRev      = c.revision
		prevCursor   string
		epoch        = c.groupEpoch
		sendColors   = c.supportsColors
		httpCli      = c.httpClient
		lastPostHash = c.lastPostHash
		lastPostAt   = c.lastPostAt
		forcePost    = c.forcePost
		prevBuckets  = c.cachedBuckets
	)
	if c.hasSnap {
		prevCursor = c.cursor
	}
	c.mu.Unlock()

	defer httpCli.CloseIdleConnections()

	var (
		now    = nowTime.UTC().Unix()
		oldest = (now/HourSeconds)*HourSeconds - (RetentionHours-1)*HourSeconds
		buckets []hourBucket
	)
	if turnsByConvo != nil {
		c.mu.Lock()
		if c.convoBuckets == nil {
			c.convoBuckets = make(map[string]convoBucketCache, len(turnsByConvo))
		}
		buckets = aggregateBucketsIncremental(turnsByConvo, c.convoBuckets, oldest, now)
		c.cachedBuckets = buckets
		c.mu.Unlock()
	} else {
		buckets = pruneBuckets(prevBuckets, oldest, now)
	}

	var (
		quotaBuckets map[string]map[string]any
	)
	if liveQuota != nil && liveQuota.Available {
		quotaBuckets = make(map[string]map[string]any, 4)
		var (
			addB = func(key string, b *rpc.QuotaBucket) {
				if b == nil {
					return
				}
				var (
					reset = b.ResetTime
				)
				if b.RemainingFraction >= 1 {
					if !strings.HasSuffix(key, "_5h") {
						return
					}
					reset = ""
				}
				quotaBuckets[key] = map[string]any{
					"remaining_fraction": math.Round(b.RemainingFraction*1e6) / 1e6,
					"reset_time":         reset,
				}
			}
		)
		{
			addB("gemini_weekly", liveQuota.GeminiWeekly)
			addB("gemini_5h", liveQuota.Gemini5h)
			addB("claude_weekly", liveQuota.ClaudeWeekly)
			addB("claude_5h", liveQuota.Claude5h)
		}
	}

	var (
		digest   = calcUploadDigest(profile, sendColors, buckets, quotaBuckets)
		needPost = forcePost || lastPostAt.IsZero() || digest != lastPostHash || nowTime.Sub(lastPostAt) >= time.Duration(TeamHeartbeatGap)
	)

	// 1. Dirty-only delta / heartbeat POST /v1/usage with Bearer secret
	if needPost {
		var (
			rows   = make([]any, 0, len(buckets))
			hourly = make([]any, 0, len(buckets))
		)
		for _, b := range buckets {
			rows = append(rows, []any{b.hour, b.model, b.tokens})
			var (
				costAny any
			)
			if b.hasCost {
				costAny = b.costMicro
			}
			// Wire format: [hour, model, calls, input_tokens, cache_read_tokens, output_tokens, cost_micro_usd]
			hourly = append(hourly, []any{b.hour, b.model, b.calls, b.input, b.cached, b.output, costAny})
		}

		var (
			upload = map[string]any{
				"nickname": profile.Nickname,
				"rows":     rows,
				"hourly":   hourly,
			}
		)
		if sendColors {
			upload["color"] = profile.Color
		}
		if len(quotaBuckets) > 0 {
			upload["account_quota"] = map[string]any{
				"observed_at": now,
				"buckets":     quotaBuckets,
			}
		}

		bodyBytes, _ := json.Marshal(upload)
		postReq, err := http.NewRequest(http.MethodPost, c.usageURL(profile.TeamGroup, ""), bytes.NewReader(bodyBytes))
		if err == nil {
			{
				postReq.Header.Set("Content-Type", "application/json")
				postReq.Header.Set("X-Antigravity-Usage", "1")
				postReq.Header.Set("Authorization", "Bearer "+profile.Secret)
			}
			resp, postErr := httpCli.Do(postReq)
			if postErr != nil {
				c.log.Warningf(ctx, "家庭组上报失败：%v", postErr)
				if isTLSErr(postErr) {
					c.recordFailure(epoch, string(NoteBadTLS), nowTime)
				} else {
					c.recordFailure(epoch, "共享同步失败，下轮自动重试", nowTime)
				}
				return
			}
			drainBody(resp.Body)
			if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK {
				c.mu.Lock()
				if epoch == c.groupEpoch {
					c.lastPostHash = digest
					c.lastPostAt = nowTime
					c.forcePost = false
				}
				c.mu.Unlock()
			} else if resp.StatusCode >= http.StatusInternalServerError {
				c.log.Warningf(ctx, "家庭组上报返回 HTTP %d", resp.StatusCode)
				c.recordFailure(epoch, "共享同步失败，下轮自动重试", nowTime)
				return
			} else {
				c.log.Warningf(ctx, "家庭组上报返回 HTTP %d", resp.StatusCode)
			}
		}
	}

	// 2. Conditional GET /v1/usage (with header-negotiated incremental cursor)
	resp, err := c.doUsageGet(ctx, httpCli, profile.TeamGroup, prevRev, prevCursor)
	if err != nil {
		c.log.Warningf(ctx, "家庭组拉取失败：%v", err)
		if isTLSErr(err) {
			c.recordFailure(epoch, string(NoteBadTLS), nowTime)
		} else {
			c.recordFailure(epoch, string(NoteFail), nowTime)
		}
		return
	}
	if prevCursor != "" && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusGone) {
		drainBody(resp.Body)
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.cursor = ""
		}
		c.mu.Unlock()
		resp, err = c.doUsageGet(ctx, httpCli, profile.TeamGroup, "", "")
		if err != nil {
			c.log.Warningf(ctx, "家庭组回退全量拉取失败：%v", err)
			if isTLSErr(err) {
				c.recordFailure(epoch, string(NoteBadTLS), nowTime)
			} else {
				c.recordFailure(epoch, string(NoteFail), nowTime)
			}
			return
		}
	}
	defer drainBody(resp.Body)

	var (
		hdrCursor = strings.TrimSpace(resp.Header.Get(string(HeaderCursor)))
		hdrMode   = resp.Header.Get(string(HeaderCursorMode))
		hdrETag   = resp.Header.Get(string(HeaderETag))
		hdrColor  = resp.Header.Get(string(HeaderColor))
		hdrGroup  = resp.Header.Get(string(HeaderGroup))
	)
	if resp.StatusCode == http.StatusNotModified {
		c.mu.Lock()
		defer c.mu.Unlock()
		if epoch != c.groupEpoch {
			return
		}
		var (
			ts = now
		)
		{
			if hdrColor == string(ValTrue) {
				c.supportsColors = true
			}
			if hdrGroup == string(ValTrue) {
				c.supportsGroups = true
			}
			if hdrCursor != "" {
				c.cursor = hdrCursor
			}
			if hdrETag != "" {
				c.revision = hdrETag
			}
			c.lastSync = &ts
			c.status = string(NoteSynced)
			c.failCount = 0
			c.nextRetry = time.Time{}
		}
		return
	}
	if resp.StatusCode == http.StatusNotFound && profile.TeamGroup != DefaultGroupID {
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.status = string(NoteBadGrp)
		}
		c.mu.Unlock()
		return
	}
	if resp.StatusCode != http.StatusOK {
		c.log.Warningf(ctx, "家庭组拉取返回 HTTP %d", resp.StatusCode)
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.status = string(NoteFail)
			if resp.StatusCode >= http.StatusInternalServerError {
				c.failCount++
				c.nextRetry = nowTime.Add(backoffDelay(c.failCount))
			}
		}
		c.mu.Unlock()
		return
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(MaxPeekBytes)))
	if err != nil {
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.status = string(NoteFail)
		}
		c.mu.Unlock()
		return
	}
	var (
		snap wireSnap
	)
	if err := json.Unmarshal(raw, &snap); err != nil {
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.status = string(NoteFail)
		}
		c.mu.Unlock()
		return
	}

	var (
		nextGrps = parseWireGroups(snap.Groups)
	)
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.groupEpoch {
		return
	}
	var (
		delta  = isDeltaResp(hdrMode, snap, c.hasSnap)
		parsed = applySnap(c.shared, snap, delta)
		ts     = now
	)
	{
		if hdrColor == string(ValTrue) {
			c.supportsColors = true
		}
		if hdrGroup == string(ValTrue) {
			c.supportsGroups = true
		}
		if len(nextGrps) > 0 {
			c.groups = nextGrps
		}
		c.shared = parsed
		c.hasSnap = true
		c.cursor = hdrCursor
		c.failCount = 0
		c.nextRetry = time.Time{}
		c.lastSync = &ts
		c.status = string(NoteSynced)
	}
	if hdrETag != "" {
		c.revision = hdrETag
	} else {
		c.revision = fmt.Sprintf("rev-%d", now)
	}

	if len(snap.AccountQuota) > 0 {
		var (
			sq aggregator.SharedQuotaState
		)
		if json.Unmarshal(snap.AccountQuota, &sq) == nil && len(sq.Buckets) > 0 {
			c.sharedQuota = &sq
			_ = os.MkdirAll(c.stateDir, 0o755)
			_ = os.WriteFile(filepath.Join(c.stateDir, SharedQuotaFile), snap.AccountQuota, 0o644)
		}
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
