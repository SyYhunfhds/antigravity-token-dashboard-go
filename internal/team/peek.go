package team

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type PeekMode uint8

const (
	PeekOwn PeekMode = iota + 1
	PeekOther
)

type WireHeader string

const (
	HeaderUsage WireHeader = "X-Antigravity-Usage"
	HeaderMatch WireHeader = "If-None-Match"
	HeaderETag  WireHeader = "ETag"
	HeaderColor WireHeader = "X-Antigravity-Member-Colors"
	HeaderGroup WireHeader = "X-Antigravity-Groups"
)

type HeaderVal string

const (
	ValTrue HeaderVal = "1"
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
	PeekTTL TimeLimit = TimeLimit(15 * time.Second)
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
}

type peekData struct {
	Members      []json.RawMessage
	Rows         []json.RawMessage
	Hourly       []json.RawMessage
	CycleSplits  []json.RawMessage
	MemberColors map[string]string
}

type peekEntry struct {
	Data      peekData
	Revision  string
	LastSync  *int64
	FetchedAt time.Time
	Status    SyncNote
}

type wireGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wireSnap struct {
	Members      []json.RawMessage `json:"members"`
	Rows         []json.RawMessage `json:"rows"`
	Hourly       []json.RawMessage `json:"hourly"`
	CycleSplits  []json.RawMessage `json:"cycle_splits"`
	MemberColors map[string]string `json:"member_colors"`
	Groups       []wireGroup       `json:"groups"`
}

func emptyPeekData() peekData {
	return peekData{
		Members:      make([]json.RawMessage, 0),
		Rows:         make([]json.RawMessage, 0),
		Hourly:       make([]json.RawMessage, 0),
		CycleSplits:  make([]json.RawMessage, 0),
		MemberColors: make(map[string]string),
	}
}

func toRaw(items []any) []json.RawMessage {
	var (
		out = make([]json.RawMessage, 0, len(items))
	)
	for _, item := range items {
		raw, err := json.Marshal(item)
		if err != nil {
			continue
		}
		out = append(out, raw)
	}
	return out
}

func toColors(src map[string]any, member string, ownColor string, includeOwn bool) map[string]string {
	var (
		out = make(map[string]string, len(src)+1)
	)
	for k, v := range src {
		if s, ok := v.(string); ok && s != "" {
			out[k] = s
		}
	}
	if includeOwn {
		if ownColor != "" {
			out[member] = ownColor
		} else {
			delete(out, member)
		}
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
			ID:   m["id"],
			Name: m["name"],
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

// ViewGroup returns either the own group's view or a strictly read-only peeked group view.
// Peeking never modifies team-usage.db, never POSTs local usage, and never touches shared_quota.json.
func (c *Client) ViewGroup(ctx context.Context, groupID string, knownRev string) GroupView {
	c.mu.Lock()
	_ = c.ensureProfile(ctx)
	var (
		target   = strings.TrimSpace(groupID)
		ownGroup = c.profile.TeamGroup
		mode     = c.peekMode(target, ownGroup)
	)
	if mode == PeekOwn {
		var (
			view = c.ownViewLocked(knownRev)
		)
		c.mu.Unlock()
		return view
	}

	var (
		disabled = c.disabled
		baseURL  = c.baseURL
		httpCli  = c.httpClient
		entry    = c.peekMap[target]
		now      = time.Now()
		needPull = !disabled && baseURL != "" && (entry == nil || now.Sub(entry.FetchedAt) >= time.Duration(PeekTTL))
		prevETag string
		waitCh   chan struct{}
		ownRun   bool
	)
	if entry != nil {
		prevETag = entry.Revision
	}
	if needPull {
		if c.peekFlight == nil {
			c.peekFlight = make(map[string]chan struct{})
		}
		if existing, busy := c.peekFlight[target]; busy {
			waitCh = existing
		} else {
			waitCh = make(chan struct{})
			c.peekFlight[target] = waitCh
			ownRun = true
		}
	}
	c.mu.Unlock()

	if needPull {
		if ownRun {
			c.fetchPeek(ctx, httpCli, target, prevETag)
			c.mu.Lock()
			if cur, ok := c.peekFlight[target]; ok && cur == waitCh {
				delete(c.peekFlight, target)
			}
			c.mu.Unlock()
			close(waitCh)
		} else if waitCh != nil {
			select {
			case <-waitCh:
			case <-ctx.Done():
			}
		}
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
		view.Members = toRaw(c.shared.Members)
		view.Rows = toRaw(c.shared.Rows)
		view.Hourly = toRaw(c.shared.Hourly)
		view.CycleSplits = toRaw(c.shared.CycleSplits)
		view.MemberColors = toColors(c.shared.MemberColors, member, c.profile.Color, true)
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
		data   = emptyPeekData()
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
	}
	return view
}

func (c *Client) fetchPeek(ctx context.Context, httpCli *http.Client, groupID string, prevETag string) {
	defer httpCli.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.usageURL(groupID), nil)
	if err != nil {
		c.setPeekNote(groupID, NoteFail)
		return
	}
	{
		req.Header.Set(string(HeaderUsage), string(ValTrue))
		if prevETag != "" {
			req.Header.Set(string(HeaderMatch), prevETag)
		}
	}

	resp, err := httpCli.Do(req)
	if err != nil {
		c.log.Warningf(ctx, "只读拉取家庭组 %s 失败：%v", groupID, err)
		if isTLSErr(err) {
			c.setPeekNote(groupID, NoteBadTLS)
		} else {
			c.setPeekNote(groupID, NoteFail)
		}
		return
	}
	defer drainBody(resp.Body)

	var (
		now     = time.Now()
		nowUnix = now.UTC().Unix()
	)
	if resp.StatusCode == http.StatusNotModified {
		c.mu.Lock()
		if old, ok := c.peekMap[groupID]; ok && old != nil {
			old.FetchedAt = now
			old.LastSync = &nowUnix
			old.Status = NotePeeked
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

	var (
		snap wireSnap
	)
	if err := json.Unmarshal(raw, &snap); err != nil {
		c.setPeekNote(groupID, NoteFail)
		return
	}

	var (
		parsed = emptyPeekData()
		rev    = resp.Header.Get(string(HeaderETag))
	)
	if snap.Members != nil {
		parsed.Members = snap.Members
	}
	if snap.Rows != nil {
		parsed.Rows = snap.Rows
	}
	if snap.Hourly != nil {
		parsed.Hourly = snap.Hourly
	}
	if snap.CycleSplits != nil {
		parsed.CycleSplits = snap.CycleSplits
	}
	if snap.MemberColors != nil {
		parsed.MemberColors = snap.MemberColors
	}
	if rev == "" {
		rev = fmt.Sprintf("peek-%d", nowUnix)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peekMap == nil {
		c.peekMap = make(map[string]*peekEntry)
	}
	{
		if resp.Header.Get(string(HeaderColor)) == string(ValTrue) {
			c.supportsColors = true
		}
		if resp.Header.Get(string(HeaderGroup)) == string(ValTrue) {
			c.supportsGroups = true
		}
		c.peekMap[groupID] = &peekEntry{
			Data:      parsed,
			Revision:  rev,
			LastSync:  &nowUnix,
			FetchedAt: now,
			Status:    NotePeeked,
		}
	}
	if len(snap.Groups) > 0 {
		var (
			nextGroups = make([]map[string]string, 0, len(snap.Groups))
		)
		for _, gItem := range snap.Groups {
			if ValidGroupID(gItem.ID) && gItem.Name != "" {
				nextGroups = append(nextGroups, map[string]string{"id": gItem.ID, "name": gItem.Name})
			}
		}
		if len(nextGroups) > 0 {
			c.groups = nextGroups
		}
	}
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
		entry = &peekEntry{Data: emptyPeekData()}
		c.peekMap[groupID] = entry
	}
	{
		entry.FetchedAt = time.Now()
		entry.Status = note
	}
}
