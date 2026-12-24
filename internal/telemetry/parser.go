package telemetry

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	reGenModelEnum = regexp.MustCompile(`^MODEL_PLACEHOLDER_M([0-9]{1,9})$`)
	reModelSlug    = regexp.MustCompile(`^(?:gemini|claude|gpt|orchestrator|o[1-9])(?:-[a-z0-9]+(?:\.[a-z0-9]+)*)+$`)
	reControlChars = regexp.MustCompile(`[\x00-\x1f\x7f-\x9f]`)
)

// Turn represents a single decoded model generation turn.
type Turn struct {
	ConvoID              string   `json:"convo_id"`
	StepIdx              int      `json:"step_idx"`
	Timestamp            string   `json:"timestamp"`
	ModelID              string   `json:"model_id"`
	ModelName            string   `json:"model_name,omitempty"`
	ModelSlug            string   `json:"model_slug,omitempty"`
	QuotaTrack           string   `json:"quota_track,omitempty"`
	PromptTokensUncached int64    `json:"prompt_tokens_uncached"`
	CachedTokens         int64    `json:"cached_tokens"`
	TotalInputTokens     int64    `json:"total_input_tokens"`
	OutputTokensTotal    int64    `json:"output_tokens_total"`
	ThinkingTokens       int64    `json:"thinking_tokens"`
	AnswerTokens         int64    `json:"answer_tokens"`
	CacheHitRatioPct     float64  `json:"cache_hit_ratio_pct"`
	ResponseID           string   `json:"response_id,omitempty"`
	AgentID              string   `json:"-"`
	SessionID            string   `json:"-"`
	TTFTMs               *float64 `json:"ttft_ms"`
	LatencyMs            *float64 `json:"latency_ms"`
	EstimatedCostUSD     *float64 `json:"estimated_cost_usd"`
	AvoidedCostUSD       *float64 `json:"avoided_cost_usd"`
	IsOverage            bool     `json:"is_overage"`
}

// TrajectoryMeta holds decoded conversation metadata from trajectory_metadata_blob.
type TrajectoryMeta struct {
	RawWorkspaceURI  string
	GitBranch        string
	ConvoID          string
	AgentName        string
	AgentDescription string
	AgentConfigURI   string
	IsSubagent       bool
	ParentConvoID    string
	SubagentType     string
	SubagentRole     string
}

func ValidModelSlug(s string) bool {
	return len(s) > 0 && len(s) <= 100 && reModelSlug.MatchString(s)
}

// ExtractGenerationModel reads the requested model ID and slug from a gen_metadata blob.
func ExtractGenerationModel(data []byte) (string, string, bool) {
	type pair struct{ mid, slug string }
	models := make(map[pair]struct{})

	for _, f := range ParseWireFields(data) {
		if f.Number != 1 || f.WireType != "bytes" {
			continue
		}
		slugs := make(map[string]struct{})
		enums := make(map[string]struct{})
		for _, rf := range ParseWireFields(f.Bytes) {
			if rf.WireType != "bytes" {
				continue
			}
			if rf.Number == 19 {
				slugs[string(rf.Bytes)] = struct{}{}
			} else if rf.Number == 20 {
				var k, v string
				for _, kv := range ParseWireFields(rf.Bytes) {
					if kv.WireType != "bytes" {
						continue
					}
					if kv.Number == 1 {
						k = string(kv.Bytes)
					} else if kv.Number == 2 {
						v = string(kv.Bytes)
					}
				}
				if k == "model_enum" {
					enums[v] = struct{}{}
				}
			}
		}
		if len(slugs) != 1 || len(enums) != 1 {
			continue
		}
		var slug, enumVal string
		for s := range slugs {
			slug = s
		}
		for e := range enums {
			enumVal = e
		}
		m := reGenModelEnum.FindStringSubmatch(enumVal)
		if m != nil && ValidModelSlug(slug) {
			digits := m[1]
			num, err := strconv.Atoi(digits)
			if err == nil {
				if len(digits) <= 3 {
					num += 1000
				}
				models[pair{strconv.Itoa(num), slug}] = struct{}{}
			}
		}
	}

	if len(models) != 1 {
		return "", "", false
	}
	for p := range models {
		return p.mid, p.slug, true
	}
	return "", "", false
}

// ExtractStepTelemetry decodes token usage and timestamp from steps.metadata.
func ExtractStepTelemetry(metadata []byte) *Turn {
	if len(metadata) == 0 {
		return nil
	}
	topFields := ParseWireFields(metadata)

	var timestampISO string
	for _, f := range topFields {
		if f.Number == 1 && f.WireType == "bytes" {
			var sec, nanos int64
			for _, sf := range ParseWireFields(f.Bytes) {
				if sf.Number == 1 && sf.WireType == "varint" {
					sec = int64(sf.Varint)
				} else if sf.Number == 2 && sf.WireType == "varint" {
					nanos = int64(sf.Varint)
				}
			}
			if sec > 0 {
				dt := time.Unix(sec, nanos).UTC()
				timestampISO = dt.Format("2006-01-02T15:04:05.999999+00:00")
			}
			break
		}
	}

	var usageFields []WireField
	for _, f := range topFields {
		if f.Number == 9 && f.WireType == "bytes" {
			usageFields = ParseWireFields(f.Bytes)
			break
		}
	}
	if len(usageFields) == 0 {
		return nil
	}

	var (
		hasModelID     bool
		modelID        uint64
		uncachedPrompt int64
		totalOutput    int64
		cachedPrompt   int64
		thinkingTokens int64
		answerTokens   int64
		agentID        string
		sessionID      string
		responseID     string
	)

	for _, sf := range usageFields {
		switch {
		case sf.Number == 1 && sf.WireType == "varint":
			modelID = sf.Varint
			hasModelID = true
		case sf.Number == 2 && sf.WireType == "varint":
			uncachedPrompt = int64(sf.Varint)
		case sf.Number == 3 && sf.WireType == "varint":
			totalOutput = int64(sf.Varint)
		case sf.Number == 5 && sf.WireType == "varint":
			cachedPrompt = int64(sf.Varint)
		case sf.Number == 7 && sf.WireType == "bytes":
			agentID = string(sf.Bytes)
		case sf.Number == 8 && sf.WireType == "bytes":
			sub8 := make(map[int][]byte)
			for _, s8 := range ParseWireFields(sf.Bytes) {
				if s8.WireType == "bytes" {
					sub8[s8.Number] = s8.Bytes
				}
			}
			if v, ok := sub8[2]; ok {
				sessionID = string(v)
			} else if v, ok := sub8[1]; ok && string(v) != "sessionID" {
				sessionID = string(v)
			} else {
				cleaned := reControlChars.ReplaceAllString(string(sf.Bytes), "")
				sessionID = strings.TrimSpace(strings.ReplaceAll(cleaned, "sessionID", ""))
			}
		case sf.Number == 9 && sf.WireType == "varint":
			thinkingTokens = int64(sf.Varint)
		case sf.Number == 10 && sf.WireType == "varint":
			answerTokens = int64(sf.Varint)
		case sf.Number == 11 && sf.WireType == "bytes":
			responseID = string(sf.Bytes)
		}
	}

	totalInput := uncachedPrompt + cachedPrompt
	cacheHitPct := 0.0
	if totalInput > 0 {
		cacheHitPct = math.Round((float64(cachedPrompt)/float64(totalInput)*100.0)*100) / 100
	}
	if answerTokens == 0 && totalOutput >= thinkingTokens {
		answerTokens = totalOutput - thinkingTokens
	}

	midStr := "unknown"
	if hasModelID {
		midStr = strconv.FormatUint(modelID, 10)
	}

	return &Turn{
		Timestamp:            timestampISO,
		ModelID:              midStr,
		PromptTokensUncached: uncachedPrompt,
		CachedTokens:         cachedPrompt,
		TotalInputTokens:     totalInput,
		OutputTokensTotal:    totalOutput,
		ThinkingTokens:       thinkingTokens,
		AnswerTokens:         answerTokens,
		CacheHitRatioPct:     cacheHitPct,
		ResponseID:           responseID,
		AgentID:              agentID,
		SessionID:            sessionID,
	}
}

func parseTimestampField(b []byte) (float64, bool) {
	if len(b) == 0 {
		return 0, false
	}
	var sec, nanos uint64
	var hasSec bool
	for _, sf := range ParseWireFields(b) {
		if sf.Number == 1 && sf.WireType == "varint" {
			sec = sf.Varint
			hasSec = true
		} else if sf.Number == 2 && sf.WireType == "varint" {
			nanos = sf.Varint
		}
	}
	if hasSec || nanos > 0 {
		return float64(sec) + float64(nanos)/1e9, true
	}
	return 0, false
}

// ExtractWireLatencyMs computes TTFT and end-to-end turn latency from steps.metadata.
func ExtractWireLatencyMs(raw []byte) (*float64, *float64) {
	if len(raw) == 0 {
		return nil, nil
	}
	var (
		hasCreated, hasReq, hasFirst, hasDone bool
		tCreated, tReq, tFirst, tDone         float64
		f26                                   []float64
	)

	for _, f := range ParseWireFields(raw) {
		if f.WireType != "bytes" {
			continue
		}
		switch f.Number {
		case 1:
			tCreated, hasCreated = parseTimestampField(f.Bytes)
		case 6:
			tReq, hasReq = parseTimestampField(f.Bytes)
		case 7:
			tFirst, hasFirst = parseTimestampField(f.Bytes)
		case 8:
			tDone, hasDone = parseTimestampField(f.Bytes)
		case 26:
			if ts, ok := parseTimestampField(f.Bytes); ok && ts > 0 {
				f26 = append(f26, ts)
			} else {
				for _, sf := range ParseWireFields(f.Bytes) {
					if sf.WireType != "bytes" {
						continue
					}
					if tsSub, ok := parseTimestampField(sf.Bytes); ok && tsSub > 0 {
						f26 = append(f26, tsSub)
					} else {
						for _, ssf := range ParseWireFields(sf.Bytes) {
							if ssf.WireType == "bytes" {
								if tsNested, ok := parseTimestampField(ssf.Bytes); ok && tsNested > 0 {
									f26 = append(f26, tsNested)
								}
							}
						}
					}
				}
			}
		}
	}

	var req float64
	hasReqFinal := false
	if hasReq {
		req = tReq
		hasReqFinal = true
	} else if hasCreated {
		req = tCreated
		hasReqFinal = true
	}

	var validF26 []float64
	for _, ts := range f26 {
		if !hasReqFinal || ts >= req {
			validF26 = append(validF26, ts)
		}
	}

	first, hasFirstFinal := tFirst, hasFirst
	if !hasFirstFinal && len(validF26) > 0 {
		m := validF26[0]
		for _, v := range validF26[1:] {
			if v < m {
				m = v
			}
		}
		first = m
		hasFirstFinal = true
	}

	done, hasDoneFinal := tDone, hasDone
	if len(validF26) > 0 {
		m := validF26[0]
		for _, v := range validF26[1:] {
			if v > m {
				m = v
			}
		}
		if !hasDoneFinal || m > done {
			done = m
			hasDoneFinal = true
		}
	}

	var ttftMs, latencyMs *float64
	if hasReqFinal {
		if hasFirstFinal {
			diff := (first - req) * 1000.0
			if diff > 0 && diff < 600000.0 {
				v := math.Round(diff*100) / 100
				ttftMs = &v
			}
		}
		if hasDoneFinal {
			diff := (done - req) * 1000.0
			if diff > 0 && diff < 1800000.0 {
				v := math.Round(diff*100) / 100
				latencyMs = &v
			}
		}
	}
	return ttftMs, latencyMs
}

// ExtractTrajectoryMetadata decodes trajectory_metadata_blob.
func ExtractTrajectoryMetadata(raw []byte) TrajectoryMeta {
	meta := TrajectoryMeta{
		GitBranch: "main",
		AgentName: "default",
	}
	if len(raw) == 0 {
		return meta
	}

	fMap := make(map[int]WireField)
	for _, f := range ParseWireFields(raw) {
		fMap[f.Number] = f
	}

	if f, ok := fMap[1]; ok && f.WireType == "bytes" {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.WireType != "bytes" {
				continue
			}
			if sf.Number == 1 {
				meta.RawWorkspaceURI = strings.TrimSpace(string(sf.Bytes))
			} else if sf.Number == 4 {
				if br := strings.TrimSpace(string(sf.Bytes)); br != "" {
					meta.GitBranch = br
				}
			}
		}
	}
	if meta.RawWorkspaceURI == "" {
		if f, ok := fMap[7]; ok && f.WireType == "bytes" {
			meta.RawWorkspaceURI = strings.TrimSpace(string(f.Bytes))
		}
	}
	if f, ok := fMap[6]; ok && f.WireType == "bytes" {
		meta.ConvoID = strings.TrimSpace(string(f.Bytes))
	}
	if f, ok := fMap[17]; ok && f.WireType == "varint" && f.Varint == 1 {
		meta.IsSubagent = true
	}
	if f, ok := fMap[5]; ok && f.WireType == "bytes" {
		meta.ParentConvoID = strings.TrimSpace(string(f.Bytes))
	}
	if f, ok := fMap[8]; ok && f.WireType == "bytes" {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.WireType != "bytes" {
				continue
			}
			if sf.Number == 1 {
				meta.SubagentType = strings.TrimSpace(string(sf.Bytes))
			} else if sf.Number == 2 {
				meta.SubagentRole = strings.TrimSpace(string(sf.Bytes))
			}
		}
	}
	if f, ok := fMap[4]; ok && f.WireType == "bytes" {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.WireType != "bytes" {
				continue
			}
			if sf.Number == 1 {
				if an := strings.TrimSpace(string(sf.Bytes)); an != "" {
					meta.AgentName = an
				}
			} else if sf.Number == 8 {
				meta.AgentDescription = strings.TrimSpace(string(sf.Bytes))
			}
		}
	}
	if f, ok := fMap[10]; ok && f.WireType == "bytes" {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.WireType != "bytes" {
				continue
			}
			for _, ssf := range ParseWireFields(sf.Bytes) {
				if ssf.WireType == "bytes" {
					s := string(ssf.Bytes)
					if strings.HasPrefix(s, "file://") || strings.HasSuffix(s, ".md") || strings.HasSuffix(s, ".json") {
						meta.AgentConfigURI = strings.TrimSpace(s)
						break
					}
				}
			}
			if meta.AgentConfigURI != "" {
				break
			}
		}
	}
	return meta
}
