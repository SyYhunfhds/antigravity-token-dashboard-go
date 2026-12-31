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
	"runtime"
	"sort"
	"strings"
	"sync"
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
	compactMinDepth  aggLimit = 20000
	compactDropNum   aggLimit = 65
	compactDropDen   aggLimit = 100
	halfDivisor      aggLimit = 2
	defBurstLimit    aggLimit = 3360000000
	streamWindowSec  aggLimit = 60
	burnMins         aggLimit = 5
	etagHexLen       aggLimit = 12
	maxIncidentsOut  aggLimit = 50
	minParallelBuild aggLimit = 4
	maxBuildWorkers  aggLimit = 8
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
	unknownWS    aggText = "Unknown Workspace"
	isoLayout    aggText = "2006-01-02T15:04:05.999999+00:00"
	modeBoost    aggText = "boost"
	metaIndent   aggText = "  "
	emptyTimeErr aggText = "empty timestamp"
	jsonOpenObj  aggText = "{"
	jsonCloseObj aggText = "}"
	jsonComma    aggText = ","
	jsonColon    aggText = ":"
)

var (
	exportCacheMu sync.Mutex
	exportCache   = make(map[string]convoCacheItem)
)

// ConvoSummary holds compact typed conversation metrics for data.js and data.json.
type ConvoSummary struct {
	ConvoID            string   `json:"convo_id"`
	Title              string   `json:"title,omitempty"`
	Workspace          string   `json:"workspace"`
	WorkspaceName      string   `json:"workspace_name"`
	WorkspacePath      string   `json:"-"`
	GitBranch          string   `json:"git_branch,omitempty"`
	FirstTurnTS        string   `json:"first_turn_ts,omitempty"`
	LastTurnTS         string   `json:"last_turn_ts,omitempty"`
	TurnCount          int      `json:"turn_count"`
	UncachedTokens     int64    `json:"prompt_tokens_uncached"`
	CachedTokens       int64    `json:"cached_tokens"`
	TotalInputTokens   int64    `json:"total_input_tokens"`
	TotalOutputTokens  int64    `json:"total_output_tokens"`
	ThinkingTokens     int64    `json:"thinking_tokens,omitempty"`
	CacheHitRatioPct   float64  `json:"cache_hit_ratio_pct"`
	EstimatedCostUSD   float64  `json:"estimated_cost_usd"`
	AvoidedCostUSD     float64  `json:"avoided_cost_usd"`
	AvoidedCostGBP     float64  `json:"avoided_cost_gbp"`
	ModelsUsed         []string `json:"models_used,omitempty"`
	PeakPromptDepth    int64    `json:"peak_prompt_depth,omitempty"`
	CompactionCount    int      `json:"compaction_count,omitempty"`
	CompactionEpoch    int      `json:"compaction_epoch,omitempty"`
	SessionMode        string   `json:"session_mode,omitempty"`
	AgentName          string   `json:"agent_name,omitempty"`
	AgentDescription   string   `json:"agent_description,omitempty"`
	AgentConfigURI     string   `json:"agent_config_uri,omitempty"`
	IsSubagent         bool     `json:"is_subagent,omitempty"`
	ParentConvoID      string   `json:"parent_convo_id,omitempty"`
	SubagentType       string   `json:"subagent_type,omitempty"`
	SubagentRole       string   `json:"subagent_role,omitempty"`
	ChildIDs           []string `json:"child_ids,omitempty"`
	HasChildren        bool     `json:"has_children,omitempty"`
	SubagentsCount     int      `json:"subagents_count,omitempty"`
	TreeChildrenCount  int      `json:"tree_children_count,omitempty"`
	TreeInputTokens    int64    `json:"tree_total_input_tokens,omitempty"`
	TreeOutputTokens   int64    `json:"tree_total_output_tokens,omitempty"`
	TreeThinkingTokens int64    `json:"tree_total_thinking_tokens,omitempty"`
	TreeCostUSD        float64  `json:"tree_total_cost_usd,omitempty"`
}

// WorkspaceSummary holds aggregated token and cost totals per workspace.
type WorkspaceSummary struct {
	Workspace         string  `json:"workspace"`
	WorkspaceName     string  `json:"workspace_name"`
	WorkspacePath     string  `json:"workspace_path,omitempty"`
	ConversationCount int     `json:"conversation_count"`
	TurnCount         int     `json:"turn_count"`
	TotalInputTokens  int64   `json:"total_input_tokens"`
	CachedTokens      int64   `json:"cached_tokens"`
	TotalOutputTokens int64   `json:"total_output_tokens"`
	ThinkingTokens    int64   `json:"thinking_tokens,omitempty"`
	AvoidedCostUSD    float64 `json:"avoided_cost_usd"`
	AvoidedCostGBP    float64 `json:"avoided_cost_gbp"`
}

// CacheIncident records a cross-model cache miss event.
type CacheIncident struct {
	ConvoID        string  `json:"convo_id"`
	Title          string  `json:"title,omitempty"`
	StepIdx        int     `json:"step_idx"`
	Timestamp      string  `json:"timestamp"`
	FromModel      string  `json:"from_model"`
	ToModel        string  `json:"to_model"`
	UncachedTokens int64   `json:"uncached_tokens"`
	WastedCostUSD  float64 `json:"wasted_cost_usd"`
}

// CacheCoaching summarizes cross-model cache miss statistics.
type CacheCoaching struct {
	TotalIncidents     int             `json:"total_incidents"`
	TotalWastedTokens  int64           `json:"total_wasted_tokens"`
	TotalWastedCostUSD float64         `json:"total_wasted_cost_usd"`
	Incidents          []CacheIncident `json:"incidents"`
}

// SummaryPayload holds top-level dashboard totals.
type SummaryPayload struct {
	TotalConversations   int           `json:"total_conversations"`
	TotalTurns           int           `json:"total_turns"`
	UncachedTokens       int64         `json:"prompt_tokens_uncached"`
	CachedTokens         int64         `json:"cached_tokens"`
	TotalInputTokens     int64         `json:"total_input_tokens"`
	TotalOutputTokens    int64         `json:"total_output_tokens"`
	ThinkingTokens       int64         `json:"thinking_tokens"`
	AnswerTokens         int64         `json:"answer_tokens"`
	TotalProcessedTokens int64         `json:"total_processed_tokens"`
	CacheHitRatioPct     float64       `json:"cache_hit_ratio_pct"`
	AvoidedCostUSD       float64       `json:"avoided_cost_usd"`
	AvoidedCostGBP       float64       `json:"avoided_cost_gbp"`
	Burst5hLimitTokens   int64         `json:"burst_5h_limit_tokens"`
	CacheCoaching        CacheCoaching `json:"cache_coaching"`
	GeneratedAt          string        `json:"generated_at"`
}

// ExportPayload is the typed root JSON payload for data.js and data.json.
type ExportPayload struct {
	Summary        SummaryPayload     `json:"summary"`
	Quotas         map[string]any     `json:"quotas"`
	Currency       map[string]any     `json:"currency"`
	Catalog        map[string]any     `json:"catalog"`
	PricingModels  map[string]any     `json:"pricing_models"`
	Conversations  []ConvoSummary     `json:"conversations"`
	Workspaces     []WorkspaceSummary `json:"workspaces"`
	CurrentSession *ConvoSummary      `json:"current_session,omitempty"`
	LiveTicker     map[string]any     `json:"live_ticker"`
	TurnsRevision  string             `json:"turns_revision"`
}

// MetaPayload is the typed JSON payload for meta.js and meta.json.
type MetaPayload struct {
	ConversationsCount int            `json:"conversations_count"`
	ExportSeconds      float64        `json:"export_seconds"`
	GeneratedAt        string         `json:"generated_at"`
	PayloadBytes       int            `json:"payload_bytes"`
	PayloadSHA1        string         `json:"payload_sha1"`
	Ticker             map[string]any `json:"ticker"`
	VaultBytes         int            `json:"vault_bytes"`
}

// ExportResult holds pre-compressed JS/JSON bundles for zero-recompression HTTP serving and low RAM.
type ExportResult struct {
	DataJSONGzip  []byte
	TurnsJSONGzip []byte
	MetaJSONGzip  []byte
	TurnsSufGzip  []byte
	TurnsRev      string
	PayloadBytes  int
	ETag          string
	LiveQuota     *rpc.LiveQuotaSummary
	ConvoCount    int
	ExportSeconds float64
}

func gunzipBytes(gz []byte) ([]byte, error) {
	if len(gz) == 0 {
		return nil, nil
	}
	gr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	defer func() { _ = gr.Close() }()
	return io.ReadAll(gr)
}

func writeWrappedGzip(w io.Writer, prefix []byte, bodyGzip []byte, suffix []byte) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err != nil {
		return err
	}
	if len(prefix) > 0 {
		if _, err := gz.Write(prefix); err != nil {
			_ = gz.Close()
			return err
		}
	}
	if len(bodyGzip) > 0 {
		gr, err := gzip.NewReader(bytes.NewReader(bodyGzip))
		if err != nil {
			_ = gz.Close()
			return err
		}
		_, copyErr := io.Copy(gz, gr)
		_ = gr.Close()
		if copyErr != nil {
			_ = gz.Close()
			return copyErr
		}
	}
	if len(suffix) > 0 {
		if _, err := gz.Write(suffix); err != nil {
			_ = gz.Close()
			return err
		}
	}
	return gz.Close()
}

// WriteDataJSGzip writes a single-member gzip stream for data.js.
func (r *ExportResult) WriteDataJSGzip(w io.Writer) error {
	return writeWrappedGzip(w, []byte(prefixData), r.DataJSONGzip, []byte(suffixSemi))
}

// WriteTurnsJSGzip writes a single-member gzip stream for turns.js.
func (r *ExportResult) WriteTurnsJSGzip(w io.Writer) error {
	var (
		suf = string(suffixRev1) + r.TurnsRev + string(suffixRev2)
	)
	return writeWrappedGzip(w, []byte(prefixTurns), r.TurnsJSONGzip, []byte(suf))
}

// WriteMetaJSGzip writes a single-member gzip stream for meta.js.
func (r *ExportResult) WriteMetaJSGzip(w io.Writer) error {
	return writeWrappedGzip(w, []byte(prefixMeta), r.MetaJSONGzip, []byte(suffixSemi))
}

// DataJSON decompresses DataJSONGzip on demand for uncompressed clients or --output-dir writes.
func (r *ExportResult) DataJSON() ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	return gunzipBytes(r.DataJSONGzip)
}

// TurnsJSON decompresses TurnsJSONGzip on demand for uncompressed clients or --output-dir writes.
func (r *ExportResult) TurnsJSON() ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	return gunzipBytes(r.TurnsJSONGzip)
}

// MetaJSON decompresses MetaJSONGzip on demand for uncompressed clients or --output-dir writes.
func (r *ExportResult) MetaJSON() ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	return gunzipBytes(r.MetaJSONGzip)
}

// DataJSBytes builds uncompressed data.js bytes on demand.
func (r *ExportResult) DataJSBytes() ([]byte, error) {
	raw, err := r.DataJSON()
	if err != nil {
		return nil, err
	}
	var (
		out = make([]byte, 0, len(prefixData)+len(raw)+len(suffixSemi))
	)
	{
		out = append(out, prefixData...)
		out = append(out, raw...)
		out = append(out, suffixSemi...)
	}
	return out, nil
}

// TurnsJSBytes builds uncompressed turns.js bytes on demand.
func (r *ExportResult) TurnsJSBytes() ([]byte, error) {
	raw, err := r.TurnsJSON()
	if err != nil {
		return nil, err
	}
	var (
		suf = string(suffixRev1) + r.TurnsRev + string(suffixRev2)
		out = make([]byte, 0, len(prefixTurns)+len(raw)+len(suf))
	)
	{
		out = append(out, prefixTurns...)
		out = append(out, raw...)
		out = append(out, suf...)
	}
	return out, nil
}

// MetaJSBytes builds uncompressed meta.js bytes on demand.
func (r *ExportResult) MetaJSBytes() ([]byte, error) {
	raw, err := r.MetaJSON()
	if err != nil {
		return nil, err
	}
	var (
		out = make([]byte, 0, len(prefixMeta)+len(raw)+len(suffixSemi))
	)
	{
		out = append(out, prefixMeta...)
		out = append(out, raw...)
		out = append(out, suffixSemi...)
	}
	return out, nil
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

type convoSig struct {
	lastMod   float64
	sizeBytes int64
	turnCount int
	firstTS   string
	lastTS    string
	title     string
	wsName    string
	wsPath    string
	branch    string
	parentID  string
	isSub     bool
}

type convoCacheItem struct {
	sig       convoSig
	summary   ConvoSummary
	turns     []telemetry.Turn
	entryGzip []byte
	turnsSHA  [32]byte
	incidents []CacheIncident
	wastedTok int64
	wastedUSD float64
	costUSD   float64
	ansTok    int64
}

func makeConvoSig(sess SessionInput) convoSig {
	var (
		n       = len(sess.Turns)
		firstTS string
		lastTS  string
	)
	if n > 0 {
		firstTS = sess.Turns[0].Timestamp
		lastTS = sess.Turns[n-1].Timestamp
	}
	return convoSig{
		lastMod:   sess.Meta.LastModified,
		sizeBytes: sess.Meta.SizeBytes,
		turnCount: n,
		firstTS:   firstTS,
		lastTS:    lastTS,
		title:     sess.Meta.Title,
		wsName:    sess.Meta.WorkspaceName,
		wsPath:    sess.Meta.WorkspacePath,
		branch:    sess.Meta.GitBranch,
		parentID:  sess.Meta.ParentConvoID,
		isSub:     sess.Meta.IsSubagent,
	}
}

func buildConvoItem(sess SessionInput, cat *catalog.Catalog, usdToGBP float64, sig convoSig) (convoCacheItem, error) {
	var (
		cid        = sess.Meta.ConvoID
		enriched   = make([]telemetry.Turn, 0, len(sess.Turns))
		cUncached  int64
		cCached    int64
		cIn        int64
		cOut       int64
		cThink     int64
		cAns       int64
		cPeakDepth int64
		cCostUSD   float64
		modelsSet  = make(map[string]struct{})
		modelsUsed []string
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
		if _, seen := modelsSet[mid]; !seen {
			modelsSet[mid] = struct{}{}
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
		incidents       []CacheIncident
		wastedTok       int64
		wastedUSD       float64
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
				wCost = 0.0
			)
			if curr.EstimatedCostUSD != nil {
				wCost = *curr.EstimatedCostUSD
			}
			{
				wastedTok += curr.PromptTokensUncached
				wastedUSD += wCost
			}
			incidents = append(incidents, CacheIncident{
				ConvoID:        cid,
				Title:          sess.Meta.Title,
				StepIdx:        curr.StepIdx,
				Timestamp:      curr.Timestamp,
				FromModel:      prev.ModelName,
				ToModel:        curr.ModelName,
				UncachedTokens: curr.PromptTokensUncached,
				WastedCostUSD:  round4(wCost),
			})
		}
	}

	var (
		firstTS   = enriched[0].Timestamp
		lastTS    = enriched[len(enriched)-1].Timestamp
		cCachePct = 0.0
		wsName    = sess.Meta.WorkspaceName
	)
	if cIn > 0 {
		cCachePct = round2(float64(cCached) / float64(cIn) * float64(pctMult))
	}
	if wsName == "" {
		wsName = string(unknownWS)
	}

	keyJSON, err := json.Marshal(cid)
	if err != nil {
		return convoCacheItem{}, err
	}
	turnsJSON, err := json.Marshal(enriched)
	if err != nil {
		return convoCacheItem{}, err
	}
	var (
		turnsSHA = sha256.Sum256(turnsJSON)
		gzBuf    bytes.Buffer
	)
	gw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed)
	if err != nil {
		return convoCacheItem{}, err
	}
	if _, err := gw.Write(keyJSON); err != nil {
		_ = gw.Close()
		return convoCacheItem{}, err
	}
	if _, err := gw.Write([]byte(jsonColon)); err != nil {
		_ = gw.Close()
		return convoCacheItem{}, err
	}
	if _, err := gw.Write(turnsJSON); err != nil {
		_ = gw.Close()
		return convoCacheItem{}, err
	}
	if err := gw.Close(); err != nil {
		return convoCacheItem{}, err
	}

	var (
		costR4 = round4(cCostUSD)
		sum    = ConvoSummary{
			ConvoID:           cid,
			Title:             sess.Meta.Title,
			Workspace:         wsName,
			WorkspaceName:     wsName,
			WorkspacePath:     sess.Meta.WorkspacePath,
			GitBranch:         sess.Meta.GitBranch,
			FirstTurnTS:       firstTS,
			LastTurnTS:        lastTS,
			TurnCount:         len(enriched),
			UncachedTokens:    cUncached,
			CachedTokens:      cCached,
			TotalInputTokens:  cIn,
			TotalOutputTokens: cOut,
			ThinkingTokens:    cThink,
			CacheHitRatioPct:  cCachePct,
			EstimatedCostUSD:  costR4,
			AvoidedCostUSD:    costR4,
			AvoidedCostGBP:    round4(cCostUSD * usdToGBP),
			ModelsUsed:        modelsUsed,
			PeakPromptDepth:   cPeakDepth,
			CompactionCount:   compactionCount,
			CompactionEpoch:   compactionCount + 1,
			SessionMode:       string(modeBoost),
			AgentName:         sess.Meta.AgentName,
			AgentDescription:  sess.Meta.AgentDescription,
			AgentConfigURI:    sess.Meta.AgentConfigURI,
			IsSubagent:        sess.Meta.IsSubagent,
			ParentConvoID:     sess.Meta.ParentConvoID,
			SubagentType:      sess.Meta.SubagentType,
			SubagentRole:      sess.Meta.SubagentRole,
		}
	)

	return convoCacheItem{
		sig:       sig,
		summary:   sum,
		turns:     enriched,
		entryGzip: gzBuf.Bytes(),
		turnsSHA:  turnsSHA,
		incidents: incidents,
		wastedTok: wastedTok,
		wastedUSD: wastedUSD,
		costUSD:   cCostUSD,
		ansTok:    cAns,
	}, nil
}

func assembleTurnsGzip(items []convoCacheItem) ([]byte, string, error) {
	var (
		outBuf  bytes.Buffer
		revHash = sha256.New()
	)
	gw, err := gzip.NewWriterLevel(&outBuf, gzip.BestSpeed)
	if err != nil {
		return nil, "", err
	}
	if _, err := gw.Write([]byte(jsonOpenObj)); err != nil {
		_ = gw.Close()
		return nil, "", err
	}
	for i := range items {
		if i > 0 {
			if _, err := gw.Write([]byte(jsonComma)); err != nil {
				_ = gw.Close()
				return nil, "", err
			}
		}
		gr, err := gzip.NewReader(bytes.NewReader(items[i].entryGzip))
		if err != nil {
			_ = gw.Close()
			return nil, "", err
		}
		_, copyErr := io.Copy(gw, gr)
		_ = gr.Close()
		if copyErr != nil {
			_ = gw.Close()
			return nil, "", copyErr
		}
		{
			_, _ = revHash.Write([]byte(items[i].summary.ConvoID))
			_, _ = revHash.Write(items[i].turnsSHA[:])
		}
	}
	if _, err := gw.Write([]byte(jsonCloseObj)); err != nil {
		_ = gw.Close()
		return nil, "", err
	}
	if err := gw.Close(); err != nil {
		return nil, "", err
	}
	return outBuf.Bytes(), hex.EncodeToString(revHash.Sum(nil)), nil
}

// ClearCache releases cached per-conversation export items to reclaim memory in headless mode.
func ClearCache() {
	exportCacheMu.Lock()
	exportCache = make(map[string]convoCacheItem)
	exportCacheMu.Unlock()
}

// BuildTurns enriches and sorts per-conversation turns for telemetry-only sync,
// skipping all Web JSON/JS serialization and gzip pre-compression.
func BuildTurns(sessions []SessionInput, cat *catalog.Catalog) map[string][]telemetry.Turn {
	var (
		out = make(map[string][]telemetry.Turn, len(sessions))
	)
	for _, sess := range sessions {
		if len(sess.Turns) == 0 {
			continue
		}
		var (
			cid      = sess.Meta.ConvoID
			enriched = make([]telemetry.Turn, 0, len(sess.Turns))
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
			enriched = append(enriched, t)
		}
		sort.Slice(enriched, func(i, j int) bool {
			if enriched[i].Timestamp != enriched[j].Timestamp {
				return enriched[i].Timestamp < enriched[j].Timestamp
			}
			return enriched[i].StepIdx < enriched[j].StepIdx
		})
		out[cid] = enriched
	}
	return out
}

// BuildExport aggregates all local and supplemented sessions into pre-compressed dashboard JS/JSON payloads.
// It returns turnsByConvo separately so the caller can hand it to team sync without pinning it on ExportResult.
func BuildExport(
	sessions []SessionInput,
	liveQuota *rpc.LiveQuotaSummary,
	sharedQuota *SharedQuotaState,
	cat *catalog.Catalog,
	startedAt time.Time,
) (*ExportResult, map[string][]telemetry.Turn, error) {
	var (
		now      = time.Now().UTC()
		usdToGBP = cat.USDToGBP()
		estTurns = 0
	)
	for _, sess := range sessions {
		estTurns += len(sess.Turns)
	}

	type missJob struct {
		slot int
		sess SessionInput
		sig  convoSig
	}
	var (
		turnsByConvo = make(map[string][]telemetry.Turn, len(sessions))
		allTurns     = make([]telemetry.Turn, 0, estTurns)
		items        = make([]convoCacheItem, 0, len(sessions))
		activeIDs    = make(map[string]struct{}, len(sessions))
		misses       []missJob
	)

	exportCacheMu.Lock()
	for _, sess := range sessions {
		if len(sess.Turns) == 0 {
			continue
		}
		var (
			cid = sess.Meta.ConvoID
			sig = makeConvoSig(sess)
		)
		activeIDs[cid] = struct{}{}
		if cached, ok := exportCache[cid]; ok && cached.sig == sig {
			items = append(items, cached)
			continue
		}
		var (
			slot = len(items)
		)
		items = append(items, convoCacheItem{})
		misses = append(misses, missJob{slot: slot, sess: sess, sig: sig})
	}
	for cid := range exportCache {
		if _, alive := activeIDs[cid]; !alive {
			delete(exportCache, cid)
		}
	}
	exportCacheMu.Unlock()

	if len(misses) > 0 {
		if len(misses) < int(minParallelBuild) {
			for _, m := range misses {
				built, err := buildConvoItem(m.sess, cat, usdToGBP, m.sig)
				if err != nil {
					return nil, nil, err
				}
				items[m.slot] = built
			}
		} else {
			var (
				workers = runtime.NumCPU()
			)
			if workers > int(maxBuildWorkers) {
				workers = int(maxBuildWorkers)
			}
			if workers > len(misses) {
				workers = len(misses)
			}
			var (
				jobs     = make(chan missJob, len(misses))
				wg       sync.WaitGroup
				errMu    sync.Mutex
				firstErr error
			)
			for _, m := range misses {
				jobs <- m
			}
			close(jobs)
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for m := range jobs {
						built, err := buildConvoItem(m.sess, cat, usdToGBP, m.sig)
						if err != nil {
							errMu.Lock()
							if firstErr == nil {
								firstErr = err
							}
							errMu.Unlock()
							continue
						}
						items[m.slot] = built
					}
				}()
			}
			wg.Wait()
			if firstErr != nil {
				return nil, nil, firstErr
			}
		}

		exportCacheMu.Lock()
		for _, m := range misses {
			exportCache[m.sess.Meta.ConvoID] = items[m.slot]
		}
		exportCacheMu.Unlock()
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].summary.LastTurnTS != items[j].summary.LastTurnTS {
			return items[i].summary.LastTurnTS > items[j].summary.LastTurnTS
		}
		return items[i].summary.ConvoID > items[j].summary.ConvoID
	})

	var (
		totalTurns         int
		totalUncached      int64
		totalCached        int64
		totalInput         int64
		totalOutput        int64
		totalThinking      int64
		totalAnswer        int64
		totalCostUSD       float64
		cacheWastedTokens  int64
		cacheWastedCostUSD float64
		cacheIncidents     = make([]CacheIncident, 0)
		wsAgg              = make(map[string]*WorkspaceSummary)
		convoSummaries     = make([]ConvoSummary, len(items))
		idxByID            = make(map[string]int, len(items))
	)

	for i := range items {
		var (
			it = &items[i]
			s  = it.summary
		)
		{
			convoSummaries[i] = s
			idxByID[s.ConvoID] = i
			turnsByConvo[s.ConvoID] = it.turns
			allTurns = append(allTurns, it.turns...)
			totalTurns += s.TurnCount
			totalUncached += s.UncachedTokens
			totalCached += s.CachedTokens
			totalInput += s.TotalInputTokens
			totalOutput += s.TotalOutputTokens
			totalThinking += s.ThinkingTokens
			totalAnswer += it.ansTok
			totalCostUSD += it.costUSD
			cacheWastedTokens += it.wastedTok
			cacheWastedCostUSD += it.wastedUSD
		}
		if len(it.incidents) > 0 {
			cacheIncidents = append(cacheIncidents, it.incidents...)
		}

		ws, ok := wsAgg[s.WorkspaceName]
		if !ok {
			ws = &WorkspaceSummary{
				Workspace:     s.WorkspaceName,
				WorkspaceName: s.WorkspaceName,
				WorkspacePath: s.WorkspacePath,
			}
			wsAgg[s.WorkspaceName] = ws
		}
		{
			ws.ConversationCount++
			ws.TurnCount += s.TurnCount
			ws.TotalInputTokens += s.TotalInputTokens
			ws.CachedTokens += s.CachedTokens
			ws.TotalOutputTokens += s.TotalOutputTokens
			ws.ThinkingTokens += s.ThinkingTokens
			ws.AvoidedCostUSD += it.costUSD
		}
	}

	var (
		childrenMap = make(map[string][]string)
	)
	for i := range convoSummaries {
		var (
			parentID = convoSummaries[i].ParentConvoID
			cid      = convoSummaries[i].ConvoID
		)
		if parentID != "" && parentID != cid {
			if _, ok := idxByID[parentID]; ok {
				childrenMap[parentID] = append(childrenMap[parentID], cid)
			}
		}
	}
	for parentID, kids := range childrenMap {
		var (
			pIdx      = idxByID[parentID]
			p         = &convoSummaries[pIdx]
			treeIn    = p.TotalInputTokens
			treeOut   = p.TotalOutputTokens
			treeThink = p.ThinkingTokens
			treeCost  = items[pIdx].costUSD
		)
		for _, kidID := range kids {
			if kIdx, ok := idxByID[kidID]; ok {
				treeIn += convoSummaries[kIdx].TotalInputTokens
				treeOut += convoSummaries[kIdx].TotalOutputTokens
				treeThink += convoSummaries[kIdx].ThinkingTokens
				treeCost += items[kIdx].costUSD
			}
		}
		{
			p.ChildIDs = kids
			p.HasChildren = true
			p.SubagentsCount = len(kids)
			p.TreeChildrenCount = len(kids)
			p.TreeInputTokens = treeIn
			p.TreeOutputTokens = treeOut
			p.TreeThinkingTokens = treeThink
			p.TreeCostUSD = round4(treeCost)
		}
	}

	var (
		workspaces = make([]WorkspaceSummary, 0, len(wsAgg))
	)
	for _, w := range wsAgg {
		var (
			costR4 = round4(w.AvoidedCostUSD)
		)
		{
			w.AvoidedCostUSD = costR4
			w.AvoidedCostGBP = round4(costR4 * usdToGBP)
		}
		workspaces = append(workspaces, *w)
	}
	sort.Slice(workspaces, func(i, j int) bool {
		return workspaces[i].TotalInputTokens > workspaces[j].TotalInputTokens
	})

	var (
		totalIncidents = len(cacheIncidents)
	)
	if len(cacheIncidents) > int(maxIncidentsOut) {
		sort.Slice(cacheIncidents, func(i, j int) bool {
			return cacheIncidents[i].UncachedTokens > cacheIncidents[j].UncachedTokens
		})
		cacheIncidents = cacheIncidents[:int(maxIncidentsOut)]
	}

	turnsJSONGzip, turnsRev, err := assembleTurnsGzip(items)
	if err != nil {
		return nil, nil, err
	}
	turnsSufGzip, err := compressBestSpeed([]byte(string(suffixRev1) + turnsRev + string(suffixRev2)))
	if err != nil {
		return nil, nil, err
	}

	var (
		quotas   = BuildQuotas(liveQuota, sharedQuota, allTurns, cat, now)
		ticker   = buildLiveTickerFromAll(allTurns, quotas, now)
		cachePct = 0.0
	)
	if totalInput > 0 {
		cachePct = round2(float64(totalCached) / float64(totalInput) * float64(pctMult))
	}

	var (
		currentSession *ConvoSummary
	)
	if len(convoSummaries) > 0 {
		var (
			first = convoSummaries[0]
		)
		currentSession = &first
	}

	var (
		payload = ExportPayload{
			Summary: SummaryPayload{
				TotalConversations:   len(convoSummaries),
				TotalTurns:           totalTurns,
				UncachedTokens:       totalUncached,
				CachedTokens:         totalCached,
				TotalInputTokens:     totalInput,
				TotalOutputTokens:    totalOutput,
				ThinkingTokens:       totalThinking,
				AnswerTokens:         totalAnswer,
				TotalProcessedTokens: totalInput + totalOutput,
				CacheHitRatioPct:     cachePct,
				AvoidedCostUSD:       round4(totalCostUSD),
				AvoidedCostGBP:       round4(totalCostUSD * usdToGBP),
				Burst5hLimitTokens:   int64(cat.QuotaLimit("burst_5h_tokens", float64(defBurstLimit))),
				CacheCoaching: CacheCoaching{
					TotalIncidents:     totalIncidents,
					TotalWastedTokens:  cacheWastedTokens,
					TotalWastedCostUSD: round4(cacheWastedCostUSD),
					Incidents:          cacheIncidents,
				},
				GeneratedAt: now.Format(string(isoLayout)),
			},
			Quotas:         quotas,
			Currency:       cat.CurrencyPayload(),
			Catalog:        cat.CatalogMetaPayload(),
			PricingModels:  cat.PricingModelsPayload(),
			Conversations:  convoSummaries,
			Workspaces:     workspaces,
			CurrentSession: currentSession,
			LiveTicker:     ticker,
			TurnsRevision:  turnsRev,
		}
	)

	dataJSON, err := json.Marshal(payload)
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
		metaPayload = MetaPayload{
			ConversationsCount: len(convoSummaries),
			ExportSeconds:      exportSec,
			GeneratedAt:        now.Format(string(isoLayout)),
			PayloadBytes:       payloadBytes,
			PayloadSHA1:        shaHex,
			Ticker:             ticker,
			VaultBytes:         0,
		}
	)
	metaJSON, err := json.MarshalIndent(metaPayload, "", string(metaIndent))
	if err != nil {
		return nil, nil, err
	}
	metaJSONGzip, err := compressBestSpeed(metaJSON)
	if err != nil {
		return nil, nil, err
	}
	var (
		etag = shaHex[:int(etagHexLen)] + "-" + turnsRev[:int(etagHexLen)]
	)

	return &ExportResult{
		DataJSONGzip:  dataJSONGzip,
		TurnsJSONGzip: turnsJSONGzip,
		MetaJSONGzip:  metaJSONGzip,
		TurnsSufGzip:  turnsSufGzip,
		TurnsRev:      turnsRev,
		PayloadBytes:  payloadBytes,
		ETag:          etag,
		LiveQuota:     liveQuota,
		ConvoCount:    len(convoSummaries),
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
