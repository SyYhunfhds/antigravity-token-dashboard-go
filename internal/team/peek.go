package team

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"antigravity-token-dashboard-go/internal/aggregator"
)

type PeekMode uint8

const (
	PeekOwn PeekMode = iota + 1
	PeekOther
)

type PullMode uint8

const (
	PullLocal PullMode = iota + 1
	PullStale
	PullForce
)

type WireHeader string

const (
	HeaderUsage       WireHeader = "X-Antigravity-Usage"
	HeaderHourlyOnly  WireHeader = "X-Antigravity-Hourly-Only"
	HeaderHistory     WireHeader = "X-Antigravity-History"
	HeaderMatch       WireHeader = "If-None-Match"
	HeaderETag        WireHeader = "ETag"
	HeaderColor       WireHeader = "X-Antigravity-Member-Colors"
	HeaderGroup       WireHeader = "X-Antigravity-Groups"
	HeaderCursor      WireHeader = "X-Antigravity-Cursor"
	HeaderCursorMode  WireHeader = "X-Antigravity-Cursor-Mode"
	HeaderCatalog     WireHeader = "X-Model-Catalog-Version"
	HeaderRelease     WireHeader = "X-Antigravity-Release"
	HeaderContentType WireHeader = "Content-Type"
	HeaderContentEnc  WireHeader = "Content-Encoding"
	HeaderAuth        WireHeader = "Authorization"
)

type HeaderVal string

const (
	ValTrue     HeaderVal = "1"
	ValMimeJSON HeaderVal = "application/json"
	ValGzip     HeaderVal = "gzip"
	ValBearer   HeaderVal = "Bearer "
)

type FlightKey string

const (
	FlightMetaKey FlightKey = "__meta__"
)

type SyncNote string

const (
	NoteIdle   SyncNote = "等待首次同步"
	NoteOff    SyncNote = "已禁用家庭组同步"
	NoteNoURL  SyncNote = "未配置遥测服务端地址"
	NoteSynced SyncNote = "已同步"
	NotePeeked SyncNote = "只读查看中"
	NoteBadGrp SyncNote = "所选家庭组不可用"
	NoteBadTLS SyncNote = "TLS 证书未受信任，请在「设置」页导入连接串或 CA 证书"
	NoteFail   SyncNote = "共享同步失败，稍后重试"
)

type TimeLimit time.Duration

const (
	PeekTTL     TimeLimit = TimeLimit(15 * time.Second)
	MetaTTL     TimeLimit = TimeLimit(6 * time.Hour)
	MetaFailTTL TimeLimit = TimeLimit(5 * time.Minute)
)

type ByteLimit int64

const (
	MaxPeekBytes ByteLimit = 32 * 1024 * 1024
)

type GroupInfo struct {
	ID   string
	Name string
}

type GroupView struct {
	Member       string
	Nickname     string
	Color        *string
	Group        string
	OwnGroup     string
	IsPeeking    bool
	Groups       []GroupInfo
	Status       string
	LastSync     *int64
	Revision     *string
	HasData      bool
	Members      []json.RawMessage
	Rows         []json.RawMessage
	Hourly       []json.RawMessage
	CycleSplits  []json.RawMessage
	MemberColors map[string]string
	AccountQuota json.RawMessage
}

type peekEntry struct {
	Data      snapData
	Revision  string
	Cursor    string
	HasSnap   bool
	LastSync  *int64
	FetchedAt time.Time
	Status    SyncNote
}

type historyProbe struct {
	Sent   bool
	Newest int64
	Rows   []json.RawMessage
	Digest string
}

func copyOwnColors(src map[string]string, member string, ownColor string) map[string]string {
	var (
		out = copyColors(src)
	)
	if ownColor != "" {
		out[member] = ownColor
	} else {
		delete(out, member)
	}
	return out
}

func copyColors(src map[string]string) map[string]string {
	var (
		out = make(map[string]string, len(src))
	)
	for k, v := range src {
		out[k] = v
	}
	return out
}

func copyGroups(src []map[string]string) []GroupInfo {
	var (
		out = make([]GroupInfo, 0, len(src))
	)
	for _, m := range src {
		out = append(out, GroupInfo{
			ID:   m[string(FieldID)],
			Name: m[string(FieldName)],
		})
	}
	return out
}

func copyOptStr(s string) *string {
	if s == "" {
		return nil
	}
	var (
		cp = s
	)
	return &cp
}

func copyOptInt(v *int64) *int64 {
	if v == nil {
		return nil
	}
	var (
		cp = *v
	)
	return &cp
}

func (c *Client) peekMode(groupID string, ownGroup string) PeekMode {
	if groupID == "" || groupID == ownGroup {
		return PeekOwn
	}
	return PeekOther
}

// OwnGroup returns the persisted reporting group ID for this local client.
func (c *Client) OwnGroup(ctx context.Context) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.ensureProfile(ctx)
	return c.profile.TeamGroup
}

func (c *Client) runFlight(ctx context.Context, key string, fn func()) {
	c.mu.Lock()
	if c.flightMap == nil {
		c.flightMap = make(map[string]chan struct{})
	}
	if existing, busy := c.flightMap[key]; busy {
		c.mu.Unlock()
		select {
		case <-existing:
		case <-ctx.Done():
		}
		return
	}
	var (
		waitCh = make(chan struct{})
	)
	c.flightMap[key] = waitCh
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		if cur, ok := c.flightMap[key]; ok && cur == waitCh {
			delete(c.flightMap, key)
		}
		c.mu.Unlock()
		close(waitCh)
	}()

	fn()
}

// RefreshMeta performs a lightweight GET /v1/groups refresh (cached 6h) without pulling usage rows.
func (c *Client) RefreshMeta(ctx context.Context) {
	c.mu.Lock()
	var (
		disabled = c.disabled
		baseURL  = c.baseURL
		httpCli  = c.httpClient
		now      = time.Now()
		due      = !disabled && baseURL != "" && (c.nextMeta.IsZero() || !now.Before(c.nextMeta))
	)
	if due {
		c.nextMeta = now.Add(time.Duration(MetaFailTTL))
	}
	c.mu.Unlock()

	if !due {
		return
	}

	c.runFlight(ctx, string(FlightMetaKey), func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+string(PathGroups), nil)
		if err != nil {
			return
		}
		req.Header.Set(string(HeaderUsage), string(ValTrue))
		resp, err := httpCli.Do(req)
		if err != nil {
			return
		}
		defer drainBody(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(MaxPeekBytes)))
		if err != nil {
			return
		}
		var (
			wire []wireGroup
		)
		if err := json.Unmarshal(raw, &wire); err != nil {
			return
		}
		var (
			parsed = parseWireGroups(wire)
		)
		if len(parsed) == 0 {
			return
		}
		c.mu.Lock()
		{
			c.groups = parsed
			var (
				gen = c.applyRespMetaLocked(resp.Header)
			)
			c.acceptGenLocked(gen)
			c.nextMeta = time.Now().Add(time.Duration(MetaTTL))
		}
		c.mu.Unlock()
	})
}

// ViewGroup returns either the own group's view or a strictly read-only peeked group view.
// PullLocal never triggers GET /v1/usage (may trigger lightweight GET /v1/groups if stale > 6h).
// PullStale / PullForce fetch on demand with 15s TTL and unified singleflight deduplication.
func (c *Client) ViewGroup(ctx context.Context, groupID string, knownRev string, pull PullMode) GroupView {
	c.mu.Lock()
	_ = c.ensureProfile(ctx)
	var (
		target   = strings.TrimSpace(groupID)
		ownGroup = c.profile.TeamGroup
		mode     = c.peekMode(target, ownGroup)
		disabled = c.disabled
		baseURL  = c.baseURL
		httpCli  = c.httpClient
		epoch    = c.groupEpoch
		now      = time.Now()
		metaDue  = !disabled && baseURL != "" && (c.nextMeta.IsZero() || !now.Before(c.nextMeta))
	)
	if pull == PullLocal {
		c.mu.Unlock()
		if metaDue {
			c.RefreshMeta(ctx)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if mode == PeekOwn {
			return c.ownViewLocked(knownRev)
		}
		return c.peekViewLocked(target, knownRev)
	}

	if mode == PeekOwn {
		var (
			needPull   = !disabled && baseURL != "" && (pull == PullForce || !c.hasSnap || c.lastPullAt.IsZero() || now.Sub(c.lastPullAt) >= time.Duration(PeekTTL))
			prevETag   = c.revision
			prevCursor string
			prevHourly []json.RawMessage
		)
		if c.hasSnap {
			prevCursor = c.cursor
			prevHourly = c.shared.Hourly
		}
		c.mu.Unlock()

		if needPull {
			c.runFlight(ctx, ownGroup, func() {
				c.fetchOwn(ctx, httpCli, epoch, ownGroup, prevETag, prevCursor, prevHourly)
			})
		}

		c.mu.Lock()
		defer c.mu.Unlock()
		return c.ownViewLocked(knownRev)
	}

	var (
		entry      = c.peekMap[target]
		needPull   = !disabled && baseURL != "" && (pull == PullForce || entry == nil || now.Sub(entry.FetchedAt) >= time.Duration(PeekTTL))
		prevETag   string
		prevCursor string
		prevHourly []json.RawMessage
	)
	if entry != nil {
		prevETag = entry.Revision
		if entry.HasSnap {
			prevCursor = entry.Cursor
			prevHourly = entry.Data.Hourly
		}
	}
	c.mu.Unlock()

	if needPull {
		c.runFlight(ctx, target, func() {
			c.fetchPeek(ctx, httpCli, target, prevETag, prevCursor, prevHourly)
		})
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peekViewLocked(target, knownRev)
}

func (c *Client) ownViewLocked(knownRev string) GroupView {
	var (
		member = memberIDFromSecret(c.profile.Secret)
		view   = GroupView{
			Member:    member,
			Nickname:  c.profile.Nickname,
			Color:     copyOptStr(c.profile.Color),
			Group:     c.profile.TeamGroup,
			OwnGroup:  c.profile.TeamGroup,
			IsPeeking: false,
			Groups:    copyGroups(c.groups),
			Status:    c.status,
			LastSync:  copyOptInt(c.lastSync),
			Revision:  copyOptStr(c.revision),
		}
	)
	if knownRev == "" || knownRev != c.revision {
		view.HasData = true
		view.Members = c.shared.Members
		view.Rows = c.shared.Rows
		view.Hourly = c.shared.Hourly
		view.CycleSplits = c.shared.CycleSplits
		view.MemberColors = copyOwnColors(c.shared.MemberColors, member, c.profile.Color)
		view.AccountQuota = c.shared.AccountQuota
	}
	return view
}

func (c *Client) peekViewLocked(groupID string, knownRev string) GroupView {
	var (
		member = memberIDFromSecret(c.profile.Secret)
		entry  = c.peekMap[groupID]
		status = string(NotePeeked)
		rev    string
		syncTS *int64
		data   = emptySnap()
	)
	if c.disabled {
		status = string(NoteOff)
	} else if c.baseURL == "" {
		status = string(NoteNoURL)
	} else if entry != nil {
		status = string(entry.Status)
		rev = entry.Revision
		syncTS = entry.LastSync
		data = entry.Data
	}

	var (
		view = GroupView{
			Member:    member,
			Nickname:  c.profile.Nickname,
			Color:     copyOptStr(c.profile.Color),
			Group:     groupID,
			OwnGroup:  c.profile.TeamGroup,
			IsPeeking: true,
			Groups:    copyGroups(c.groups),
			Status:    status,
			LastSync:  copyOptInt(syncTS),
			Revision:  copyOptStr(rev),
		}
	)
	if knownRev == "" || knownRev != rev {
		view.HasData = true
		view.Members = data.Members
		view.Rows = data.Rows
		view.Hourly = data.Hourly
		view.CycleSplits = data.CycleSplits
		view.MemberColors = copyColors(data.MemberColors)
		view.AccountQuota = data.AccountQuota
	}
	return view
}

func prepareHistoryProbe(prevCursor string, prevHourly []json.RawMessage, nowUnix int64) historyProbe {
	if prevCursor != "" || len(prevHourly) == 0 {
		return historyProbe{}
	}
	newest, rows, digest := calcUsageHistory(prevHourly, nowUnix)
	if digest == "" {
		return historyProbe{}
	}
	return historyProbe{
		Sent:   true,
		Newest: newest,
		Rows:   rows,
		Digest: digest,
	}
}

func decodeUsageSnap(raw []byte, respHdr http.Header, probe historyProbe) (wireSnap, error) {
	var (
		snap wireSnap
	)
	if err := json.Unmarshal(raw, &snap); err != nil {
		return wireSnap{}, err
	}
	if respHdr.Get(string(HeaderHourlyOnly)) == string(ValTrue) {
		if snap.HistoryBefore != nil {
			if probe.Sent && *snap.HistoryBefore == probe.Newest && validNewestHourly(snap.Hourly, probe.Newest) {
				snap.Hourly = append(snap.Hourly, probe.Rows...)
			}
		}
		snap.Rows = deriveRowsFromHourly(snap.Hourly)
	}
	return snap, nil
}

func (c *Client) fetchOwn(
	ctx context.Context,
	httpCli *http.Client,
	epoch int,
	groupID string,
	prevETag string,
	prevCursor string,
	prevHourly []json.RawMessage,
) {
	var (
		now     = time.Now()
		nowUnix = now.UTC().Unix()
		probe   = prepareHistoryProbe(prevCursor, prevHourly, nowUnix)
	)
	resp, err := c.doUsageGet(ctx, httpCli, groupID, prevETag, prevCursor, probe.Digest)
	if err != nil {
		c.log.Warningf(ctx, "按需拉取家庭组 %s 失败：%v", groupID, err)
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.lastPullAt = now
			if isTLSErr(err) {
				c.status = string(NoteBadTLS)
			} else {
				c.status = string(NoteFail)
			}
		}
		c.mu.Unlock()
		return
	}
	if prevCursor != "" && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusGone) {
		drainBody(resp.Body)
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.cursor = ""
		}
		c.mu.Unlock()
		probe = historyProbe{}
		resp, err = c.doUsageGet(ctx, httpCli, groupID, "", "", "")
		if err != nil {
			c.log.Warningf(ctx, "按需回退全量拉取家庭组 %s 失败：%v", groupID, err)
			c.mu.Lock()
			if epoch == c.groupEpoch {
				c.lastPullAt = now
				if isTLSErr(err) {
					c.status = string(NoteBadTLS)
				} else {
					c.status = string(NoteFail)
				}
			}
			c.mu.Unlock()
			return
		}
	}
	defer drainBody(resp.Body)

	var (
		hdrCursor = strings.TrimSpace(resp.Header.Get(string(HeaderCursor)))
		hdrMode   = resp.Header.Get(string(HeaderCursorMode))
		hdrETag   = resp.Header.Get(string(HeaderETag))
	)
	if resp.StatusCode == http.StatusNotModified {
		c.mu.Lock()
		if epoch == c.groupEpoch {
			var (
				gen = c.applyRespMetaLocked(resp.Header)
				ts  = nowUnix
			)
			{
				c.acceptGenLocked(gen)
				if hdrCursor != "" {
					c.cursor = hdrCursor
				}
				if hdrETag != "" {
					c.revision = hdrETag
				}
				c.lastPullAt = now
				c.nextMeta = now.Add(time.Duration(MetaTTL))
				c.lastSync = &ts
				c.status = string(NoteSynced)
			}
		}
		c.mu.Unlock()
		return
	}
	if resp.StatusCode == http.StatusNotFound && groupID != DefaultGroupID {
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.lastPullAt = now
			c.status = string(NoteBadGrp)
		}
		c.mu.Unlock()
		return
	}
	if resp.StatusCode != http.StatusOK {
		c.log.Warningf(ctx, "按需拉取家庭组 %s 返回 HTTP %d", groupID, resp.StatusCode)
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.lastPullAt = now
			c.status = string(NoteFail)
		}
		c.mu.Unlock()
		return
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(MaxPeekBytes)))
	if err != nil {
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.lastPullAt = now
			c.status = string(NoteFail)
		}
		c.mu.Unlock()
		return
	}
	snap, err := decodeUsageSnap(raw, resp.Header, probe)
	if err != nil {
		c.mu.Lock()
		if epoch == c.groupEpoch {
			c.lastPullAt = now
			c.status = string(NoteFail)
		}
		c.mu.Unlock()
		return
	}

	var (
		nextGrps = parseWireGroups(snap.Groups)
		oldest, _ = hourBounds(nowUnix)
	)
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.groupEpoch {
		return
	}
	var (
		gen = c.applyRespMetaLocked(resp.Header)
	)
	c.acceptGenLocked(gen)
	var (
		delta  = isDeltaResp(hdrMode, snap, c.hasSnap)
		parsed = applySnap(c.shared, snap, delta)
		ts     = nowUnix
	)
	{
		if len(nextGrps) > 0 {
			c.groups = nextGrps
		}
		c.shared = parsed
		c.hasSnap = true
		c.cursor = hdrCursor
		c.lastPullAt = now
		c.nextMeta = now.Add(time.Duration(MetaTTL))
		c.lastSync = &ts
		c.status = string(NoteSynced)
	}
	if hdrETag != "" {
		c.revision = hdrETag
	} else {
		c.revision = fmt.Sprintf("rev-%d", nowUnix)
	}

	if len(snap.AccountQuota) > 0 && NullToken(strings.TrimSpace(string(snap.AccountQuota))) != NullLiteral {
		var (
			sq aggregator.SharedQuotaState
		)
		if json.Unmarshal(snap.AccountQuota, &sq) == nil && len(sq.Buckets) > 0 && sq.UpdatedAt >= oldest {
			c.sharedQuota = &sq
			_ = os.MkdirAll(c.stateDir, os.FileMode(SharedDirPerm))
			_ = os.WriteFile(filepath.Join(c.stateDir, SharedQuotaFile), snap.AccountQuota, os.FileMode(SharedPerm))
		}
	}
}

func (c *Client) fetchPeek(
	ctx context.Context,
	httpCli *http.Client,
	groupID string,
	prevETag string,
	prevCursor string,
	prevHourly []json.RawMessage,
) {
	var (
		now     = time.Now()
		nowUnix = now.UTC().Unix()
		probe   = prepareHistoryProbe(prevCursor, prevHourly, nowUnix)
	)
	resp, err := c.doUsageGet(ctx, httpCli, groupID, prevETag, prevCursor, probe.Digest)
	if err != nil {
		c.log.Warningf(ctx, "只读拉取家庭组 %s 失败：%v", groupID, err)
		if isTLSErr(err) {
			c.setPeekNote(groupID, NoteBadTLS)
		} else {
			c.setPeekNote(groupID, NoteFail)
		}
		return
	}
	if prevCursor != "" && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusGone) {
		drainBody(resp.Body)
		c.clearPeekCursor(groupID)
		probe = historyProbe{}
		resp, err = c.doUsageGet(ctx, httpCli, groupID, "", "", "")
		if err != nil {
			c.log.Warningf(ctx, "只读拉取家庭组 %s 回退全量失败：%v", groupID, err)
			if isTLSErr(err) {
				c.setPeekNote(groupID, NoteBadTLS)
			} else {
				c.setPeekNote(groupID, NoteFail)
			}
			return
		}
	}
	defer drainBody(resp.Body)

	var (
		hdrCursor = strings.TrimSpace(resp.Header.Get(string(HeaderCursor)))
		hdrETag   = resp.Header.Get(string(HeaderETag))
	)
	if resp.StatusCode == http.StatusNotModified {
		c.mu.Lock()
		if old, ok := c.peekMap[groupID]; ok && old != nil {
			{
				old.FetchedAt = now
				old.LastSync = &nowUnix
				old.Status = NotePeeked
			}
			if hdrCursor != "" {
				old.Cursor = hdrCursor
			}
			if hdrETag != "" {
				old.Revision = hdrETag
			}
		}
		c.mu.Unlock()
		return
	}
	if resp.StatusCode == http.StatusNotFound {
		c.setPeekNote(groupID, NoteBadGrp)
		return
	}
	if resp.StatusCode != http.StatusOK {
		c.log.Warningf(ctx, "只读拉取家庭组 %s 返回 HTTP %d", groupID, resp.StatusCode)
		c.setPeekNote(groupID, NoteFail)
		return
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(MaxPeekBytes)))
	if err != nil {
		c.setPeekNote(groupID, NoteFail)
		return
	}

	snap, err := decodeUsageSnap(raw, resp.Header, probe)
	if err != nil {
		c.setPeekNote(groupID, NoteFail)
		return
	}

	var (
		rev      = hdrETag
		modeHdr  = resp.Header.Get(string(HeaderCursorMode))
		nextGrps = parseWireGroups(snap.Groups)
	)
	if rev == "" {
		rev = fmt.Sprintf("peek-%d", nowUnix)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peekMap == nil {
		c.peekMap = make(map[string]*peekEntry)
	}
	var (
		old     = c.peekMap[groupID]
		hasBase = old != nil && old.HasSnap
		base    snapData
	)
	if hasBase {
		base = old.Data
	}
	var (
		delta  = isDeltaResp(modeHdr, snap, hasBase)
		parsed = applySnap(base, snap, delta)
	)
	{
		_ = c.applyRespMetaLocked(resp.Header)
		c.peekMap[groupID] = &peekEntry{
			Data:      parsed,
			Revision:  rev,
			Cursor:    hdrCursor,
			HasSnap:   true,
			LastSync:  &nowUnix,
			FetchedAt: now,
			Status:    NotePeeked,
		}
	}
	if len(nextGrps) > 0 {
		c.groups = nextGrps
	}
}

func (c *Client) doUsageGet(
	ctx context.Context,
	httpCli *http.Client,
	groupID string,
	prevETag string,
	prevCursor string,
	historyDigest string,
) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.usageURL(groupID, prevCursor), nil)
	if err != nil {
		return nil, err
	}
	{
		req.Header.Set(string(HeaderUsage), string(ValTrue))
		req.Header.Set(string(HeaderHourlyOnly), string(ValTrue))
		if prevETag != "" {
			req.Header.Set(string(HeaderMatch), prevETag)
		}
		if prevCursor == "" && historyDigest != "" {
			req.Header.Set(string(HeaderHistory), historyDigest)
		}
	}
	return httpCli.Do(req)
}

func (c *Client) clearPeekCursor(groupID string) {
	c.mu.Lock()
	if old, ok := c.peekMap[groupID]; ok && old != nil {
		old.Cursor = ""
	}
	c.mu.Unlock()
}

func (c *Client) setPeekNote(groupID string, note SyncNote) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peekMap == nil {
		c.peekMap = make(map[string]*peekEntry)
	}
	var (
		entry = c.peekMap[groupID]
	)
	if entry == nil {
		entry = &peekEntry{Data: emptySnap()}
		c.peekMap[groupID] = entry
	}
	{
		entry.FetchedAt = time.Now()
		entry.Status = note
	}
}
