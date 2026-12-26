package aggregator

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	"antigravity-token-dashboard-go/internal/catalog"
	"antigravity-token-dashboard-go/internal/rpc"
	"antigravity-token-dashboard-go/internal/telemetry"
)

type jsWrap string

const (
	prefixData  jsWrap = "window.__TELEMETRY_DATA__ = "
	prefixTurns jsWrap = "window.__TELEMETRY_TURNS__ = "
	prefixMeta  jsWrap = "window.__TELEMETRY_META__ = "
	suffixSemi  jsWrap = ";\n"
	suffixRev1  jsWrap = ";\nwindow.__TELEMETRY_TURNS_REVISION__ = \""
	suffixRev2  jsWrap = "\";\n"
)

type aggLimit int64

const (
	compactMinDepth   aggLimit = 20000
	compactDropNum    aggLimit = 65
	compactDropDen    aggLimit = 100
	halfDivisor       aggLimit = 2
	defBurstLimit     aggLimit = 3360000000
	streamWindowSec   aggLimit = 60
	burnMins          aggLimit = 5
	etagHexLen        aggLimit = 12
)

type aggScale float64

const (
	pctMult       aggScale = 100.0
	burnWindowSec aggScale = 300.0
	round2Scale   aggScale = 100.0
	round4Scale   aggScale = 10000.0
)

type aggText string

const (
	unknownWS      aggText = "Unknown Workspace"
	isoLayout      aggText = "2006-01-02T15:04:05.999999+00:00"
	modeBoost      aggText = "boost"
	metaIndent     aggText = "  "
	emptyTimeErr   aggText = "empty timestamp"
)

// ExportResult holds deduplicated JS/JSON bundles ready for HTTP serving or disk output.
type ExportResult struct {
	DataJS        []byte
	TurnsJS       []byte
	MetaJS        []byte
	DataJSONGzip  []byte
	TurnsJSONSpan [2]int
	MetaJSONSpan  [2]int
	PayloadBytes  int
	ETag          string
	LiveQuota     *rpc.LiveQuotaSummary
	ConvoCount    int
	ExportSeconds float64
}

// TurnsJSON returns a zero-copy JSON view sliced directly from TurnsJS.
func (r *ExportResult) TurnsJSON() []byte {
	if r == nil || r.TurnsJSONSpan[1] <= r.TurnsJSONSpan[0] || r.TurnsJSONSpan[1] > len(r.TurnsJS) {
		return nil
	}
	return r.TurnsJS[r.TurnsJSONSpan[0]:r.TurnsJSONSpan[1]]
}

// MetaJSON returns a zero-copy JSON view sliced directly from MetaJS.
func (r *ExportResult) MetaJSON() []byte {
	if r == nil || r.MetaJSONSpan[1] <= r.MetaJSONSpan[0] || r.MetaJSONSpan[1] > len(r.MetaJS) {
		return nil
	}
	return r.MetaJS[r.MetaJSONSpan[0]:r.MetaJSONSpan[1]]
}

// DataJSON decompresses DataJSONGzip on demand for uncompressed /data.json or --output-dir writes.
func (r *ExportResult) DataJSON() ([]byte, error) {
	if r == nil || len(r.DataJSONGzip) == 0 {
		return nil, nil
	}
	gr, err := gzip.NewReader(bytes.NewReader(r.DataJSONGzip))
	if err != nil {
		return nil, err
	}
	defer func() { _ = gr.Close() }()
	return io.ReadAll(gr)
}

func compressBestSpeed(raw []byte) ([]byte, error) {
	var (
		buf bytes.Buffer
	)
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SessionInput groups a discovered conversation and its raw turns.
type SessionInput struct {
	Meta  telemetry.ConversationMeta
	Turns []telemetry.Turn
}

// BuildExport aggregates all local and supplemented sessions into deduplicated dashboard JS/JSON payloads.
// It returns turnsByConvo separately so the caller can hand it to team sync without pinning it on ExportResult.
func BuildExport(
	sessions []SessionInput,
	liveQuota *rpc.LiveQuotaSummary,
	sharedQuota *SharedQuotaState,
	cat *catalog.Catalog,
	startedAt time.Time,
) (*ExportResult, map[string][]telemetry.Turn, error) {
	var (
		now           = time.Now().UTC()
		usdToGBP      = cat.USDToGBP()
		estTurns      = 0
	)
	for _, sess := range sessions {
		estTurns += len(sess.Turns)
	}

	var (
		turnsByConvo = make(map[string][]telemetry.Turn, len(sessions))
		allTurns     = make([]telemetry.Turn, 0, estTurns)
	)

	type convoRecord struct {
		summary map[string]any
		turns   []telemetry.Turn
		costUSD float64
		inTok   int64
		outTok  int64
		thkTok  int64
		lastTS  string
	}
	var (
		convoRecords = make([]*convoRecord, 0, len(sessions))
		recordByID   = make(map[string]*convoRecord, len(sessions))
	)

	var (
		totalTurns         int
		totalUncached      int64
		totalCached        int64
		totalInput         int64
		totalOutput        int64
		totalThinking      int64
		totalAnswer        int64
		totalCostUSD       float64
		wsAgg              = make(map[string]map[string]any)
		cacheIncidents     = make([]map[string]any, 0)
		cacheWastedTokens  int64
		cacheWastedCostUSD float64
	)

	for _, sess := range sessions {
		if len(sess.Turns) == 0 {
			continue
		}
		var (
			cid      = sess.Meta.ConvoID
			enriched = make([]telemetry.Turn, 0, len(sess.Turns))
		)

		var (
			cUncached, cCached, cIn, cOut, cThink, cAns int64
			cPeakDepth                                  int64
			cCostUSD                                    float64
			modelsSet                                   = make(map[string]bool)
			modelsUsed                                  []string
		)

		for _, t := range sess.Turns {
			var (
				mid = cat.ResolveModelID(t.ModelID)
			)
			{
				t.ModelID = mid
				t.ModelName = cat.ModelName(mid)
				t.QuotaTrack = cat.QuotaTrack(mid)
				t.ConvoID = cid
			}

			ts, _ := turnTime(&t)
			var (
				cost = cat.EstimateCostUSD(mid, ts, t.PromptTokensUncached, t.CachedTokens, t.OutputTokensTotal)
			)
			{
				t.EstimatedCostUSD = cost
				t.AvoidedCostUSD = cost
			}
			if cost != nil {
				cCostUSD += *cost
			}

			{
				cUncached += t.PromptTokensUncached
				cCached += t.CachedTokens
				cIn += t.TotalInputTokens
				cOut += t.OutputTokensTotal
				cThink += t.ThinkingTokens
				cAns += t.AnswerTokens
			}
			if t.TotalInputTokens > cPeakDepth {
				cPeakDepth = t.TotalInputTokens
			}
			if !modelsSet[mid] {
				modelsSet[mid] = true
				modelsUsed = append(modelsUsed, mid)
			}
			enriched = append(enriched, t)
		}

		sort.Slice(enriched, func(i, j int) bool {
			if enriched[i].Timestamp != enriched[j].Timestamp {
				return enriched[i].Timestamp < enriched[j].Timestamp
			}
			return enriched[i].StepIdx < enriched[j].StepIdx
		})

		var (
			compactionCount = 0
		)
		for idx := 1; idx < len(enriched); idx++ {
			var (
				prev = enriched[idx-1]
				curr = enriched[idx]
			)
			if prev.TotalInputTokens >= int64(compactMinDepth) && curr.TotalInputTokens*int64(compactDropDen) < prev.TotalInputTokens*int64(compactDropNum) {
				compactionCount++
			}
			if curr.ModelID != prev.ModelID && prev.TotalInputTokens > 0 &&
				curr.PromptTokensUncached > 0 && curr.CachedTokens < prev.TotalInputTokens/int64(halfDivisor) {
				var (
					wastedUSD = 0.0
				)
				if curr.EstimatedCostUSD != nil {
					wastedUSD = *curr.EstimatedCostUSD
				}
				{
					cacheWastedTokens += curr.PromptTokensUncached
					cacheWastedCostUSD += wastedUSD
				}
				cacheIncidents = append(cacheIncidents, map[string]any{
					"convo_id":        cid,
					"title":           sess.Meta.Title,
					"step_idx":        curr.StepIdx,
					"timestamp":       curr.Timestamp,
					"from_model":      prev.ModelName,
					"to_model":        curr.ModelName,
					"uncached_tokens": curr.PromptTokensUncached,
					"wasted_cost_usd": round4(wastedUSD),
				})
			}
		}

		var (
			compactionEpoch = compactionCount + 1
			firstTS         = enriched[0].Timestamp
			lastTS          = enriched[len(enriched)-1].Timestamp
			cCachePct       = 0.0
			wsName          = sess.Meta.WorkspaceName
		)
		if cIn > 0 {
			cCachePct = round2(float64(cCached) / float64(cIn) * float64(pctMult))
		}
		if wsName == "" {
			wsName = string(unknownWS)
		}

		var (
			summaryObj = map[string]any{
				"convo_id":                   cid,
				"title":                      sess.Meta.Title,
				"workspace":                  wsName,
				"workspace_name":             wsName,
				"workspace_path":             sess.Meta.WorkspacePath,
				"git_branch":                 sess.Meta.GitBranch,
				"first_turn_ts":              firstTS,
				"last_turn_ts":               lastTS,
				"turn_count":                 len(enriched),
				"prompt_tokens_uncached":     cUncached,
				"cached_tokens":              cCached,
				"total_input_tokens":         cIn,
				"total_output_tokens":        cOut,
				"thinking_tokens":            cThink,
				"answer_tokens":              cAns,
				"cache_hit_ratio_pct":        cCachePct,
				"estimated_cost_usd":         round4(cCostUSD),
				"avoided_cost_usd":           round4(cCostUSD),
				"avoided_cost_gbp":           round4(cCostUSD * usdToGBP),
				"actual_overage_usd":         0.0,
				"actual_overage_gbp":         0.0,
				"actual_overage_credits":     0,
				"overage_turns":              0,
				"subscription_covered_turns": len(enriched),
				"subscription_covered_pct":   float64(pctMult),
				"models_used":                modelsUsed,
				"peak_prompt_depth":          cPeakDepth,
				"compaction_count":           compactionCount,
				"compaction_epoch":           compactionEpoch,
				"has_truncated":              false,
				"has_file_churn":             false,
				"file_churn_max":             0,
				"first_truncation_step":      nil,
				"depth_at_truncation":        nil,
				"session_mode":               string(modeBoost),
				"agent_name":                 sess.Meta.AgentName,
				"agent_description":          sess.Meta.AgentDescription,
				"agent_config_uri":           sess.Meta.AgentConfigURI,
				"is_subagent":                sess.Meta.IsSubagent,
				"parent_convo_id":            sess.Meta.ParentConvoID,
				"subagent_type":              sess.Meta.SubagentType,
				"subagent_role":              sess.Meta.SubagentRole,
				"child_ids":                  []string{},
				"has_children":               false,
				"subagents_count":            0,
				"tree_children_count":        0,
				"tree_total_input_tokens":    cIn,
				"tree_total_output_tokens":   cOut,
				"tree_total_thinking_tokens": cThink,
				"tree_total_cost_usd":        round4(cCostUSD),
			}
			rec = &convoRecord{
				summary: summaryObj,
				turns:   enriched,
				costUSD: cCostUSD,
				inTok:   cIn,
				outTok:  cOut,
				thkTok:  cThink,
				lastTS:  lastTS,
			}
		)
		{
			convoRecords = append(convoRecords, rec)
			recordByID[cid] = rec
			turnsByConvo[cid] = enriched
			allTurns = append(allTurns, enriched...)
			totalTurns += len(enriched)
			totalUncached += cUncached
			totalCached += cCached
			totalInput += cIn
			totalOutput += cOut
			totalThinking += cThink
			totalAnswer += cAns
			totalCostUSD += cCostUSD
		}

		ws, ok := wsAgg[wsName]
		if !ok {
			ws = map[string]any{
				"workspace":           wsName,
				"workspace_name":      wsName,
				"workspace_path":      sess.Meta.WorkspacePath,
				"conversation_count":  0,
				"turn_count":          0,
				"total_input_tokens":  int64(0),
				"cached_tokens":       int64(0),
				"total_output_tokens": int64(0),
				"thinking_tokens":     int64(0),
				"avoided_cost_usd":    0.0,
				"avoided_cost_gbp":    0.0,
			}
			wsAgg[wsName] = ws
		}
		{
			ws["conversation_count"] = ws["conversation_count"].(int) + 1
			ws["turn_count"] = ws["turn_count"].(int) + len(enriched)
			ws["total_input_tokens"] = ws["total_input_tokens"].(int64) + cIn
			ws["cached_tokens"] = ws["cached_tokens"].(int64) + cCached
			ws["total_output_tokens"] = ws["total_output_tokens"].(int64) + cOut
			ws["thinking_tokens"] = ws["thinking_tokens"].(int64) + cThink
			ws["avoided_cost_usd"] = round4(ws["avoided_cost_usd"].(float64) + cCostUSD)
			ws["avoided_cost_gbp"] = round4(ws["avoided_cost_usd"].(float64) * usdToGBP)
		}
	}

	var (
		childrenMap = make(map[string][]string)
	)
	for _, rec := range convoRecords {
		parentID, _ := rec.summary["parent_convo_id"].(string)
		cid, _ := rec.summary["convo_id"].(string)
		if parentID != "" && parentID != cid {
			if _, ok := recordByID[parentID]; ok {
				childrenMap[parentID] = append(childrenMap[parentID], cid)
			}
		}
	}
	for parentID, kids := range childrenMap {
		var (
			parent    = recordByID[parentID]
			treeIn    = parent.inTok
			treeOut   = parent.outTok
			treeThink = parent.thkTok
			treeCost  = parent.costUSD
		)
		{
			parent.summary["child_ids"] = kids
			parent.summary["has_children"] = true
			parent.summary["subagents_count"] = len(kids)
			parent.summary["tree_children_count"] = len(kids)
		}
		for _, kidID := range kids {
			if kr, ok := recordByID[kidID]; ok {
				treeIn += kr.inTok
				treeOut += kr.outTok
				treeThink += kr.thkTok
				treeCost += kr.costUSD
			}
		}
		{
			parent.summary["tree_total_input_tokens"] = treeIn
			parent.summary["tree_total_output_tokens"] = treeOut
			parent.summary["tree_total_thinking_tokens"] = treeThink
			parent.summary["tree_total_cost_usd"] = round4(treeCost)
		}
	}

	sort.Slice(convoRecords, func(i, j int) bool {
		if convoRecords[i].lastTS != convoRecords[j].lastTS {
			return convoRecords[i].lastTS > convoRecords[j].lastTS
		}
		return convoRecords[i].summary["convo_id"].(string) > convoRecords[j].summary["convo_id"].(string)
	})

	var (
		convoListForJS   = make([]map[string]any, 0, len(convoRecords))
		convoListForJSON = make([]map[string]any, 0, len(convoRecords))
	)
	for _, rec := range convoRecords {
		convoListForJS = append(convoListForJS, rec.summary)
		var (
			withTurns = make(map[string]any, len(rec.summary)+1)
		)
		for k, v := range rec.summary {
			withTurns[k] = v
		}
		withTurns["turns"] = rec.turns
		convoListForJSON = append(convoListForJSON, withTurns)
	}

	var (
		workspaces = make([]map[string]any, 0, len(wsAgg))
	)
	for _, w := range wsAgg {
		workspaces = append(workspaces, w)
	}
	sort.Slice(workspaces, func(i, j int) bool {
		return workspaces[i]["total_input_tokens"].(int64) > workspaces[j]["total_input_tokens"].(int64)
	})

	turnsBytes, err := json.Marshal(turnsByConvo)
	if err != nil {
		return nil, nil, err
	}
	var (
		turnsHash = sha256.Sum256(turnsBytes)
		turnsRev  = hex.EncodeToString(turnsHash[:])
		turnsPref = []byte(prefixTurns)
		turnsSuf  = []byte(string(suffixRev1) + turnsRev + string(suffixRev2))
		turnsJS   = make([]byte, 0, len(turnsPref)+len(turnsBytes)+len(turnsSuf))
	)
	{
		turnsJS = append(turnsJS, turnsPref...)
		turnsJS = append(turnsJS, turnsBytes...)
		turnsJS = append(turnsJS, turnsSuf...)
	}
	var (
		turnsSpan = [2]int{len(turnsPref), len(turnsPref) + len(turnsBytes)}
		quotas    = BuildQuotas(liveQuota, sharedQuota, allTurns, cat, now)
		ticker    = buildLiveTickerFromAll(allTurns, quotas, now)
		cachePct  = 0.0
	)
	if totalInput > 0 {
		cachePct = round2(float64(totalCached) / float64(totalInput) * float64(pctMult))
	}

	var (
		summary = map[string]any{
			"total_conversations":    len(convoRecords),
			"total_turns":            totalTurns,
			"prompt_tokens_uncached": totalUncached,
			"cached_tokens":          totalCached,
			"total_input_tokens":     totalInput,
			"total_output_tokens":    totalOutput,
			"thinking_tokens":        totalThinking,
			"answer_tokens":          totalAnswer,
			"total_processed_tokens": totalInput + totalOutput,
			"cache_hit_ratio_pct":    cachePct,
			"avoided_cost_usd":       round4(totalCostUSD),
			"avoided_cost_gbp":       round4(totalCostUSD * usdToGBP),
			"actual_overage_usd":     0.0,
			"actual_overage_gbp":     0.0,
			"actual_overage_credits": 0,
			"burst_5h_limit_tokens":  int64(cat.QuotaLimit("burst_5h_tokens", float64(defBurstLimit))),
			"active_promotions":      []any{},
			"cache_coaching": map[string]any{
				"total_incidents":       len(cacheIncidents),
				"total_wasted_tokens":   cacheWastedTokens,
				"total_wasted_cost_usd": round4(cacheWastedCostUSD),
				"incidents":             cacheIncidents,
			},
			"generated_at": now.Format(string(isoLayout)),
		}
		currentSession any
	)
	if len(convoListForJS) > 0 {
		currentSession = convoListForJS[0]
	}

	var (
		basePayload = map[string]any{
			"summary":                summary,
			"quotas":                 quotas,
			"currency":               cat.CurrencyPayload(),
			"catalog":                cat.CatalogMetaPayload(),
			"pricing_models":         cat.PricingModelsPayload(),
			"conversations":          convoListForJS,
			"workspaces":             workspaces,
			"projects":               workspaces,
			"current_session":        currentSession,
			"live_ticker":            ticker,
			"turns_revision":         turnsRev,
			"active_swarms":          []any{},
			"swarms":                 map[string]any{"swarms": []any{}},
			"exhaustion_intervals":   []any{},
			"hourly_credit_activity": []any{},
			"modes_summary":          map[string]any{},
			"tool_analytics":         map[string]any{},
			"agent_attribution":      map[string]any{},
			"weekly_trends":          map[string]any{},
			"temporal":               map[string]any{},
			"horizon_analytics":      map[string]any{},
		}
	)

	dataJSBytes, err := json.Marshal(basePayload)
	if err != nil {
		return nil, nil, err
	}
	var (
		dataPref = []byte(prefixData)
		semiSuf  = []byte(suffixSemi)
		dataJS   = make([]byte, 0, len(dataPref)+len(dataJSBytes)+len(semiSuf))
	)
	{
		dataJS = append(dataJS, dataPref...)
		dataJS = append(dataJS, dataJSBytes...)
		dataJS = append(dataJS, semiSuf...)
	}

	basePayload["conversations"] = convoListForJSON
	dataJSON, err := json.Marshal(basePayload)
	if err != nil {
		return nil, nil, err
	}
	var (
		payloadBytes = len(dataJSON)
		sha          = sha1.Sum(dataJSON)
		shaHex       = hex.EncodeToString(sha[:])
	)
	dataJSONGzip, err := compressBestSpeed(dataJSON)
	if err != nil {
		return nil, nil, err
	}

	var (
		exportSec   = round2(time.Since(startedAt).Seconds())
		metaPayload = map[string]any{
			"conversations_count": len(convoRecords),
			"export_seconds":      exportSec,
			"generated_at":        now.Format(string(isoLayout)),
			"payload_bytes":       payloadBytes,
			"payload_sha1":        shaHex,
			"ticker":              ticker,
			"vault_bytes":         0,
		}
	)
	metaJSON, err := json.MarshalIndent(metaPayload, "", string(metaIndent))
	if err != nil {
		return nil, nil, err
	}
	var (
		metaPref = []byte(prefixMeta)
		metaJS   = make([]byte, 0, len(metaPref)+len(metaJSON)+len(semiSuf))
	)
	{
		metaJS = append(metaJS, metaPref...)
		metaJS = append(metaJS, metaJSON...)
		metaJS = append(metaJS, semiSuf...)
	}
	var (
		metaSpan = [2]int{len(metaPref), len(metaPref) + len(metaJSON)}
		etag     = shaHex[:int(etagHexLen)] + "-" + turnsRev[:int(etagHexLen)]
	)

	return &ExportResult{
		DataJS:        dataJS,
		TurnsJS:       turnsJS,
		MetaJS:        metaJS,
		DataJSONGzip:  dataJSONGzip,
		TurnsJSONSpan: turnsSpan,
		MetaJSONSpan:  metaSpan,
		PayloadBytes:  payloadBytes,
		ETag:          etag,
		LiveQuota:     liveQuota,
		ConvoCount:    len(convoRecords),
		ExportSeconds: exportSec,
	}, turnsByConvo, nil
}

func buildLiveTickerFromAll(allTurns []telemetry.Turn, quotas map[string]any, now time.Time) map[string]any {
	var (
		recentTokens int64
		recentTurns  int
		latest       *telemetry.Turn
		latestTime   time.Time
		cutoff5m     = now.Add(-time.Duration(burnMins) * time.Minute)
	)
	for i := range allTurns {
		var (
			t = &allTurns[i]
		)
		ts, ok := turnTime(t)
		if !ok {
			continue
		}
		if latest == nil || ts.After(latestTime) {
			latest = t
			latestTime = ts
		}
		if !ts.Before(cutoff5m) {
			recentTurns++
			recentTokens += t.TotalInputTokens + t.OutputTokensTotal
		}
	}

	g5h, _ := quotas["rolling_5h"].(map[string]any)
	g5hTok, _ := g5h["total_processed_tokens"].(int64)
	var (
		g5hRem  = g5h["remaining_pct"]
		g5hUsed = g5h["used_pct"]
		ticker  = map[string]any{
			"burn_rate_tok_per_min":   recentTokens / int64(burnMins),
			"burn_rate_tok_per_sec":   round2(float64(recentTokens) / float64(burnWindowSec)),
			"gemini_5h_tokens":        g5hTok,
			"gemini_5h_remaining_pct": g5hRem,
			"gemini_5h_used_pct":      g5hUsed,
			"recent_tokens_5m":        recentTokens,
			"recent_turns_5m":         recentTurns,
			"is_streaming":            false,
			"kv_cache_wiped":          false,
		}
	)

	if latest != nil {
		var (
			secSince = int(now.Sub(latestTime).Seconds())
		)
		if secSince < 0 {
			secSince = 0
		}
		{
			ticker["seconds_since_last_turn"] = secSince
			ticker["is_streaming"] = secSince <= int(streamWindowSec)
			ticker["last_turn_ts"] = latest.Timestamp
			ticker["last_turn_model"] = latest.ModelName
			ticker["last_turn_prompt"] = latest.TotalInputTokens
			ticker["last_turn_cached"] = latest.CachedTokens
			ticker["last_turn_cache_pct"] = latest.CacheHitRatioPct
			ticker["last_turn_output"] = latest.OutputTokensTotal
			ticker["last_turn_thoughts"] = latest.ThinkingTokens
			ticker["last_turn_tokens"] = latest.TotalInputTokens + latest.OutputTokensTotal
			ticker["last_turn_ttft_ms"] = latest.TTFTMs
			ticker["last_turn_latency_ms"] = latest.LatencyMs
		}
	}
	return ticker
}

func turnTime(t *telemetry.Turn) (time.Time, bool) {
	if !t.ParsedAt.IsZero() {
		return t.ParsedAt, true
	}
	ts, err := parseTurnTime(t.Timestamp)
	if err != nil {
		return time.Time{}, false
	}
	t.ParsedAt = ts
	return ts, true
}

func parseTurnTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New(string(emptyTimeErr))
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	return time.Parse(string(isoLayout), s)
}

func round2(v float64) float64 {
	return math.Round(v*float64(round2Scale)) / float64(round2Scale)
}

func round4(v float64) float64 {
	return math.Round(v*float64(round4Scale)) / float64(round4Scale)
}
