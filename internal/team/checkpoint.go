package team

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/internal/aggregator"
	"antigravity-token-dashboard-go/internal/rpc"
)

type StateFile string

const (
	CheckpointFile StateFile = "upload_checkpoint.json.gz"
	TempSuffix     StateFile = ".tmp"
)

type PermMode os.FileMode

const (
	StateDirPerm  PermMode = 0o700
	SecretPerm    PermMode = 0o600
	SharedDirPerm PermMode = 0o755
	SharedPerm    PermMode = 0o644
)

type GzipParam int

const (
	GzipMinBytes GzipParam = 768
	GzipPostLvl  GzipParam = 5
	GzipDiskLvl  GzipParam = gzip.BestSpeed
)

type QuotaLimit int64

const (
	QuotaScale    QuotaLimit = 1_000_000
	QuotaDelaySec QuotaLimit = 90
)

type QuotaKey string

const (
	KeyGeminiWeek QuotaKey = "gemini_weekly"
	KeyGemini5h   QuotaKey = "gemini_5h"
	KeyClaudeWeek QuotaKey = "claude_weekly"
	KeyClaude5h   QuotaKey = "claude_5h"
	Suffix5h      QuotaKey = "_5h"
)

type bucketKey struct {
	Hour  int64
	Model string
}

type bucketVal struct {
	Tokens    int64
	Calls     int64
	Input     int64
	Cached    int64
	Output    int64
	CostMicro int64
	HasCost   bool
}

type quotaItem struct {
	RemainingFraction float64 `json:"remaining_fraction"`
	ResetTime         string  `json:"reset_time"`
}

type checkpointProfile struct {
	Nickname string `json:"nickname"`
	Color    string `json:"color"`
	HasColor bool   `json:"has_color"`
}

type checkpointSupport struct {
	Colors bool `json:"colors"`
	Groups bool `json:"groups"`
}

type checkpointHour struct {
	Hour      int64  `json:"h"`
	Model     string `json:"m"`
	Tokens    int64  `json:"t"`
	Calls     int64  `json:"c"`
	Input     int64  `json:"i"`
	Cached    int64  `json:"r"`
	Output    int64  `json:"o"`
	CostMicro int64  `json:"u"`
	HasCost   bool   `json:"k"`
}

type uploadCheckpoint struct {
	Owner      [3]string            `json:"owner"`
	Generation string               `json:"generation"`
	Time       int64                `json:"time"`
	Profile    checkpointProfile    `json:"profile"`
	Supports   checkpointSupport    `json:"supports"`
	Quota      map[string]quotaItem `json:"quota,omitempty"`
	QuotaTimes map[string]int64     `json:"quota_times,omitempty"`
	Hours      []checkpointHour     `json:"hours"`
}

var postGzipPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, int(GzipPostLvl))
		return w
	},
}

func compressPostBody(raw []byte) ([]byte, bool) {
	if len(raw) < int(GzipMinBytes) {
		return raw, false
	}
	var (
		buf bytes.Buffer
		w   = postGzipPool.Get().(*gzip.Writer)
	)
	w.Reset(&buf)
	if _, err := w.Write(raw); err != nil {
		postGzipPool.Put(w)
		return raw, false
	}
	if err := w.Close(); err != nil {
		postGzipPool.Put(w)
		return raw, false
	}
	postGzipPool.Put(w)
	return buf.Bytes(), true
}

func (c *Client) checkpointPath() string {
	return filepath.Join(c.stateDir, string(CheckpointFile))
}

func (c *Client) removeCheckpoint() {
	_ = os.Remove(c.checkpointPath())
}

func (c *Client) saveCheckpoint(cp uploadCheckpoint) {
	raw, err := json.Marshal(cp)
	if err != nil {
		return
	}
	var (
		buf bytes.Buffer
	)
	w, err := gzip.NewWriterLevel(&buf, int(GzipDiskLvl))
	if err != nil {
		return
	}
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return
	}
	if err := w.Close(); err != nil {
		return
	}
	if err := os.MkdirAll(c.stateDir, os.FileMode(StateDirPerm)); err != nil {
		return
	}
	var (
		dst = c.checkpointPath()
		tmp = dst + string(TempSuffix)
	)
	if err := os.WriteFile(tmp, buf.Bytes(), os.FileMode(SecretPerm)); err != nil {
		return
	}
	_ = os.Rename(tmp, dst)
}

func (c *Client) restoreCheckpointLocked(member string, groupID string, oldest int64) {
	raw, err := os.ReadFile(c.checkpointPath())
	if err != nil {
		return
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		c.removeCheckpoint()
		return
	}
	plain, err := io.ReadAll(io.LimitReader(gz, int64(MaxPeekBytes)))
	_ = gz.Close()
	if err != nil {
		c.removeCheckpoint()
		return
	}
	var (
		cp uploadCheckpoint
	)
	if err := json.Unmarshal(plain, &cp); err != nil {
		c.removeCheckpoint()
		return
	}
	var (
		wantOwner = [3]string{c.baseURL, member, groupID}
	)
	if cp.Owner != wantOwner || cp.Time < oldest || (c.lastGen != "" && cp.Generation != c.lastGen) {
		c.removeCheckpoint()
		return
	}

	var (
		sent       = make(map[bucketKey]bucketVal, len(cp.Hours))
		sentQuota  = make(map[string]quotaItem, len(cp.Quota))
		quotaTimes = make(map[string]int64, len(cp.QuotaTimes))
	)
	for _, h := range cp.Hours {
		if h.Hour < oldest {
			continue
		}
		sent[bucketKey{Hour: h.Hour, Model: h.Model}] = bucketVal{
			Tokens:    h.Tokens,
			Calls:     h.Calls,
			Input:     h.Input,
			Cached:    h.Cached,
			Output:    h.Output,
			CostMicro: h.CostMicro,
			HasCost:   h.HasCost,
		}
	}
	for k, v := range cp.Quota {
		sentQuota[k] = v
	}
	for k, ts := range cp.QuotaTimes {
		quotaTimes[k] = ts
	}
	var (
		ts = cp.Time
	)
	{
		c.sent = sent
		c.sentName = cp.Profile.Nickname
		c.sentColor = cp.Profile.Color
		c.hasColor = cp.Profile.HasColor
		c.supportsColors = cp.Supports.Colors
		c.supportsGroups = cp.Supports.Groups
		c.sentQuota = sentQuota
		c.quotaTimes = quotaTimes
		c.lastGen = cp.Generation
		c.lastFull = cp.Time
		c.forcePost = false
		c.status = string(NoteSynced)
	}
	if c.lastSync == nil || *c.lastSync < ts {
		c.lastSync = &ts
	}
}

func (c *Client) buildCheckpointLocked(member string, groupID string) uploadCheckpoint {
	var (
		hours = make([]checkpointHour, 0, len(c.sent))
	)
	for k, v := range c.sent {
		hours = append(hours, checkpointHour{
			Hour:      k.Hour,
			Model:     k.Model,
			Tokens:    v.Tokens,
			Calls:     v.Calls,
			Input:     v.Input,
			Cached:    v.Cached,
			Output:    v.Output,
			CostMicro: v.CostMicro,
			HasCost:   v.HasCost,
		})
	}
	var (
		qCopy = make(map[string]quotaItem, len(c.sentQuota))
		tCopy = make(map[string]int64, len(c.quotaTimes))
	)
	for k, v := range c.sentQuota {
		qCopy[k] = v
	}
	for k, ts := range c.quotaTimes {
		tCopy[k] = ts
	}
	var (
		syncTime = c.lastFull
	)
	if c.lastSync != nil && *c.lastSync > syncTime {
		syncTime = *c.lastSync
	}
	return uploadCheckpoint{
		Owner:      [3]string{c.baseURL, member, groupID},
		Generation: c.lastGen,
		Time:       syncTime,
		Profile: checkpointProfile{
			Nickname: c.sentName,
			Color:    c.sentColor,
			HasColor: c.hasColor,
		},
		Supports: checkpointSupport{
			Colors: c.supportsColors,
			Groups: c.supportsGroups,
		},
		Quota:      qCopy,
		QuotaTimes: tCopy,
		Hours:      hours,
	}
}

func parseResetUnix(reset string) (float64, bool) {
	if reset == "" {
		return 0, false
	}
	ts, err := time.Parse(time.RFC3339Nano, reset)
	if err != nil {
		return 0, false
	}
	return float64(ts.UnixNano()) / float64(time.Second), true
}

func quotaSupersedes(cur quotaItem, prev quotaItem, now float64) bool {
	if prev.ResetTime == "" {
		return cur.ResetTime != ""
	}
	oldCycle, ok := parseResetUnix(prev.ResetTime)
	if !ok || oldCycle <= now {
		return true
	}
	if prev.RemainingFraction < 1 && cur.RemainingFraction >= 1 {
		return false
	}
	if cur.ResetTime == "" {
		return false
	}
	cycle, ok := parseResetUnix(cur.ResetTime)
	if !ok {
		return false
	}
	if prev.RemainingFraction >= 1 && cur.RemainingFraction < 1 && cycle > now {
		return true
	}
	if cycle != oldCycle {
		return cycle > oldCycle
	}
	return cur.RemainingFraction != prev.RemainingFraction
}

func collectLiveQuota(live *rpc.LiveQuotaSummary) map[string]quotaItem {
	if live == nil || !live.Available {
		return nil
	}
	var (
		out  = make(map[string]quotaItem, 4)
		addB = func(key QuotaKey, b *rpc.QuotaBucket) {
			if b == nil {
				return
			}
			var (
				reset = b.ResetTime
			)
			if b.RemainingFraction >= 1 {
				if !strings.HasSuffix(string(key), string(Suffix5h)) {
					return
				}
				reset = ""
			}
			out[string(key)] = quotaItem{
				RemainingFraction: math.Round(b.RemainingFraction*float64(QuotaScale)) / float64(QuotaScale),
				ResetTime:         reset,
			}
		}
	)
	{
		addB(KeyGeminiWeek, live.GeminiWeekly)
		addB(KeyGemini5h, live.Gemini5h)
		addB(KeyClaudeWeek, live.ClaudeWeekly)
		addB(KeyClaude5h, live.Claude5h)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func diffQuotaChanges(
	reported map[string]quotaItem,
	sent map[string]quotaItem,
	sentTimes map[string]int64,
	shared *aggregator.SharedQuotaState,
	now int64,
	full bool,
) map[string]quotaItem {
	if len(reported) == 0 {
		return nil
	}
	var (
		out    = make(map[string]quotaItem, len(reported))
		nowSec = float64(now)
	)
	for k, item := range reported {
		if item.ResetTime != "" {
			if cycle, ok := parseResetUnix(item.ResetTime); ok && cycle <= nowSec {
				continue
			}
		}
		if !full && shared != nil {
			if _, wasSent := sent[k]; !wasSent {
				if prior, ok := shared.Buckets[k]; ok {
					var (
						prevItem = quotaItem{
							RemainingFraction: math.Round(prior.RemainingFraction*float64(QuotaScale)) / float64(QuotaScale),
							ResetTime:         prior.ResetTime,
						}
					)
					if !quotaSupersedes(item, prevItem, nowSec) {
						continue
					}
				}
			}
		}
		if !full {
			if prev, ok := sent[k]; ok {
				if prev == item {
					continue
				}
				if item.ResetTime == prev.ResetTime &&
					item.RemainingFraction > prev.RemainingFraction &&
					now-sentTimes[k] < int64(QuotaDelaySec) {
					continue
				}
			}
		}
		out[k] = item
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
