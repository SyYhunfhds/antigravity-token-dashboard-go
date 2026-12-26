package aggregator

import (
	"fmt"
	"math"
	"sort"
	"time"

	"antigravity-token-dashboard-go/internal/catalog"
	"antigravity-token-dashboard-go/internal/rpc"
	"antigravity-token-dashboard-go/internal/telemetry"
)

const (
	fiveHours = 5 * time.Hour
	oneWeek   = 7 * 24 * time.Hour
)

// SharedQuotaBucket represents one bucket from ~/.antigravity-token-dashboard/shared_quota.json.
type SharedQuotaBucket struct {
	RemainingFraction float64 `json:"remaining_fraction"`
	ResetTime         string  `json:"reset_time"`
}

// SharedQuotaState represents shared_quota.json persisted by team sync.
type SharedQuotaState struct {
	UpdatedAt int64                        `json:"updated_at"`
	Buckets   map[string]SharedQuotaBucket `json:"buckets"`
}

type resolvedBucket struct {
	Known             bool
	Idle              bool
	Source            string // "live", "shared", "cached", ""
	ObservedAt        time.Time
	RemainingFraction float64
	ResetTime         time.Time
	HasReset          bool
}

func resolveTrackBucket(live *rpc.QuotaBucket, liveAt time.Time, shared *SharedQuotaState, sharedKey string, now time.Time) resolvedBucket {
	if live != nil {
		rb := resolvedBucket{
			Known:             true,
			Source:            "live",
			ObservedAt:        liveAt,
			RemainingFraction: live.RemainingFraction,
		}
		if live.ResetTime != "" {
			if dt, err := time.Parse(time.RFC3339Nano, live.ResetTime); err == nil {
				rb.ResetTime = dt.UTC()
				rb.HasReset = true
			}
		}
		if !rb.HasReset && live.RemainingFraction >= 1.0 {
			rb.Idle = true
		}
		return rb
	}
	if shared != nil {
		if sb, ok := shared.Buckets[sharedKey]; ok {
			rb := resolvedBucket{
				Known:             true,
				Source:            "shared",
				ObservedAt:        time.Unix(shared.UpdatedAt, 0).UTC(),
				RemainingFraction: sb.RemainingFraction,
			}
			if sb.ResetTime != "" {
				if dt, err := time.Parse(time.RFC3339Nano, sb.ResetTime); err == nil {
					if dt.UTC().After(now) {
						rb.ResetTime = dt.UTC()
						rb.HasReset = true
					} else {
						rb.Known = false
					}
				}
			} else if sb.RemainingFraction >= 1.0 {
				rb.Idle = true
			}
			return rb
		}
	}
	return resolvedBucket{Known: false}
}

func buildWindowQuota(
	trackID string,
	windowDur time.Duration,
	windowHours int,
	capacityUSD float64,
	rb resolvedBucket,
	allTurns []telemetry.Turn,
	cat *catalog.Catalog,
	now time.Time,
) map[string]any {
	usdToGBP := cat.USDToGBP()

	var winStart, winEnd time.Time
	if rb.Known && rb.HasReset {
		winEnd = rb.ResetTime
		winStart = winEnd.Add(-windowDur)
	} else {
		winEnd = now
		winStart = now.Add(-windowDur)
	}

	var (
		turnCount    int
		uncached     int64
		cached       int64
		totalInput   int64
		totalOutput  int64
		thinking     int64
		answer       int64
		costUSD      float64
	)

	type modelAgg struct {
		ModelID    string
		ModelName  string
		Turns      int
		Uncached   int64
		Cached     int64
		TotalInput int64
		Output     int64
		Thinking   int64
		Answer     int64
		CostUSD    float64
	}
	byModelMap := make(map[string]*modelAgg)

	if !rb.Idle {
		for i := range allTurns {
			var (
				t = &allTurns[i]
			)
			if t.QuotaTrack != trackID {
				continue
			}
			ts, ok := turnTime(t)
			if !ok {
				continue
			}
			if ts.Before(winStart) || ts.After(winEnd) {
				continue
			}
			turnCount++
			uncached += t.PromptTokensUncached
			cached += t.CachedTokens
			totalInput += t.TotalInputTokens
			totalOutput += t.OutputTokensTotal
			thinking += t.ThinkingTokens
			answer += t.AnswerTokens
			c := 0.0
			if t.EstimatedCostUSD != nil {
				c = *t.EstimatedCostUSD
			}
			costUSD += c

			ma, ok := byModelMap[t.ModelID]
			if !ok {
				ma = &modelAgg{ModelID: t.ModelID, ModelName: t.ModelName}
				byModelMap[t.ModelID] = ma
			}
			ma.Turns++
			ma.Uncached += t.PromptTokensUncached
			ma.Cached += t.CachedTokens
			ma.TotalInput += t.TotalInputTokens
			ma.Output += t.OutputTokensTotal
			ma.Thinking += t.ThinkingTokens
			ma.Answer += t.AnswerTokens
			ma.CostUSD += c
		}
	}

	byModel := make([]map[string]any, 0, len(byModelMap))
	for _, ma := range byModelMap {
		cachePct := 0.0
		if ma.TotalInput > 0 {
			cachePct = round2(float64(ma.Cached) / float64(ma.TotalInput) * 100)
		}
		byModel = append(byModel, map[string]any{
			"model_id":               ma.ModelID,
			"model_name":             ma.ModelName,
			"turn_count":             ma.Turns,
			"prompt_tokens_uncached": ma.Uncached,
			"cached_tokens":          ma.Cached,
			"total_input_tokens":     ma.TotalInput,
			"output_tokens_total":    ma.Output,
			"thinking_tokens":        ma.Thinking,
			"answer_tokens":          ma.Answer,
			"total_processed_tokens": ma.TotalInput + ma.Output,
			"cache_hit_ratio_pct":    cachePct,
			"quota_burn_usd":         round4(ma.CostUSD),
			"avoided_cost_usd":       round4(ma.CostUSD),
			"avoided_cost_gbp":       round4(ma.CostUSD * usdToGBP),
			"imputed_value_usd":      round4(ma.CostUSD),
			"imputed_value_gbp":      round4(ma.CostUSD * usdToGBP),
		})
	}
	sort.Slice(byModel, func(i, j int) bool {
		return byModel[i]["total_processed_tokens"].(int64) > byModel[j]["total_processed_tokens"].(int64)
	})

	cachePct := 0.0
	if totalInput > 0 {
		cachePct = round2(float64(cached) / float64(totalInput) * 100)
	}

	var remainingPct, usedPct any
	if rb.Known {
		rem := round2(rb.RemainingFraction * 100.0)
		remainingPct = rem
		usedPct = round2(math.Max(0, 100.0-rem))
	} else if capacityUSD > 0 {
		u := math.Min(100.0, round2(costUSD/capacityUSD*100.0))
		usedPct = u
		remainingPct = round2(math.Max(0, 100.0-u))
	}

	accountCycle := map[string]any{
		"known": rb.Known,
	}
	if rb.Idle {
		accountCycle["idle"] = true
	}
	if rb.Source != "" {
		accountCycle["source"] = rb.Source
	}
	if !rb.ObservedAt.IsZero() {
		accountCycle["observed_at"] = rb.ObservedAt.Format("2006-01-02T15:04:05.999999+00:00")
	}
	if rb.HasReset {
		accountCycle["start"] = winStart.Format("2006-01-02T15:04:05+00:00")
		accountCycle["reset"] = winEnd.Format("2006-01-02T15:04:05+00:00")
	}

	remDur := winEnd.Sub(now)
	if remDur < 0 {
		remDur = 0
	}
	daysRem := int(remDur.Hours()) / 24
	hoursRem := int(remDur.Hours()) % 24
	minsRem := int(remDur.Minutes()) % 60
	humanRem := fmt.Sprintf("%d hours, %d mins", hoursRem, minsRem)
	if daysRem > 0 {
		humanRem = fmt.Sprintf("%d days, %d hours", daysRem, hoursRem)
	}

	res := map[string]any{
		"account_cycle":          accountCycle,
		"turn_count":             turnCount,
		"prompt_tokens_uncached": uncached,
		"cached_tokens":          cached,
		"total_input_tokens":     totalInput,
		"total_output_tokens":    totalOutput,
		"thinking_tokens":        thinking,
		"answer_tokens":          answer,
		"total_processed_tokens": totalInput + totalOutput,
		"cache_hit_ratio_pct":    cachePct,
		"capacity_usd":           capacityUSD,
		"quota_burn_usd":         round4(costUSD),
		"avoided_cost_usd":       round4(costUSD),
		"avoided_cost_gbp":       round4(costUSD * usdToGBP),
		"imputed_value_usd":      round4(costUSD),
		"imputed_value_gbp":      round4(costUSD * usdToGBP),
		"remaining_pct":          remainingPct,
		"used_pct":               usedPct,
		"live_desktop_sync":      rb.Source == "live",
		"window_hours":           windowHours,
		"window_start":           winStart.Format("2006-01-02T15:04:05+00:00"),
		"cycle_start_utc":        winStart.Format("2006-01-02T15:04:05+00:00"),
		"cycle_end_utc":          winEnd.Format("2006-01-02T15:04:05+00:00"),
		"weekly_reset_utc":       winEnd.Format("2006-01-02T15:04:05+00:00"),
		"reset_time":             winEnd.Format("2006-01-02T15:04:05Z"),
		"reference_time":         now.Format("2006-01-02T15:04:05.999999+00:00"),
		"days_remaining":         daysRem,
		"hours_remaining":        hoursRem,
		"minutes_remaining":      minsRem,
		"human_remaining":        humanRem,
		"by_model":               byModel,
	}
	return res
}

// BuildQuotas constructs the `quotas` section of dashboard/data.json.
func BuildQuotas(live *rpc.LiveQuotaSummary, shared *SharedQuotaState, allTurns []telemetry.Turn, cat *catalog.Catalog, now time.Time) map[string]any {
	var liveAt time.Time
	var gWeekLive, g5hLive, cWeekLive, c5hLive *rpc.QuotaBucket
	if live != nil && live.Available {
		liveAt = live.ObservedAt
		gWeekLive = live.GeminiWeekly
		g5hLive = live.Gemini5h
		cWeekLive = live.ClaudeWeekly
		c5hLive = live.Claude5h
	}

	gWeekRB := resolveTrackBucket(gWeekLive, liveAt, shared, "gemini_weekly", now)
	g5hRB := resolveTrackBucket(g5hLive, liveAt, shared, "gemini_5h", now)
	cWeekRB := resolveTrackBucket(cWeekLive, liveAt, shared, "claude_weekly", now)
	c5hRB := resolveTrackBucket(c5hLive, liveAt, shared, "claude_5h", now)

	g5hCap := cat.QuotaLimit("gemini_5h_capacity_usd", 600.0)
	gWeekCap := cat.QuotaLimit("gemini_weekly_capacity_usd", 2400.0)
	c5hCap := cat.QuotaLimit("claude_5h_capacity_usd", 28.0)
	cWeekCap := cat.QuotaLimit("claude_weekly_capacity_usd", 56.0)

	g5h := buildWindowQuota("gemini", fiveHours, 5, g5hCap, g5hRB, allTurns, cat, now)
	gWeek := buildWindowQuota("gemini", oneWeek, 168, gWeekCap, gWeekRB, allTurns, cat, now)
	c5h := buildWindowQuota("claude_gpt", fiveHours, 5, c5hCap, c5hRB, allTurns, cat, now)
	cWeek := buildWindowQuota("claude_gpt", oneWeek, 168, cWeekCap, cWeekRB, allTurns, cat, now)

	providers := map[string]any{
		"gemini": map[string]any{
			"display_name":    "Gemini Models",
			"credit_spillover": true,
			"five_hour":       g5h,
			"weekly":          gWeek,
		},
		"claude_gpt": map[string]any{
			"display_name":    "Claude and GPT Models",
			"credit_spillover": false,
			"five_hour":       c5h,
			"weekly":          cWeek,
		},
	}

	return map[string]any{
		"providers":        providers,
		"weekly_cycle":     gWeek,
		"rolling_5h":       g5h,
		"rolling_1w":       gWeek,
		"live_desktop_sync": live != nil && live.Available,
		"generated_at":     now.Format("2006-01-02T15:04:05.999999+00:00"),
	}
}
