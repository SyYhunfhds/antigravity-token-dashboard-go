package telemetry

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type timeLayout string

const (
	isoMicroLayout timeLayout = "2006-01-02T15:04:05.999999+00:00"
)

type defaultText string

const (
	textUnknown    defaultText = "unknown"
	textMainBranch defaultText = "main"
	textDefAgent   defaultText = "default"
	textModelEnum  defaultText = "model_enum"
	textSessionKey defaultText = "sessionID"
	textFilePrefix defaultText = "file://"
	textMdSuffix   defaultText = ".md"
	textJSONSuffix defaultText = ".json"
)

type parseLimit int

const (
	maxSlugLen    parseLimit = 100
	shortEnumLen  parseLimit = 3
	shortEnumBase parseLimit = 1000
	decimalBase   parseLimit = 10
)

type latencyBound float64

const (
	msPerSec      latencyBound = 1000.0
	nsPerSec      latencyBound = 1e9
	pctScale      latencyBound = 100.0
	roundScale    latencyBound = 100.0
	maxTTFTMs     latencyBound = 600000.0
	maxLatencyMs  latencyBound = 1800000.0
	zeroThreshold latencyBound = 0.0
)

type protoField int

const (
	fieldOne        protoField = 1
	fieldTwo        protoField = 2
	fieldThree      protoField = 3
	fieldFour       protoField = 4
	fieldFive       protoField = 5
	fieldSix        protoField = 6
	fieldSeven      protoField = 7
	fieldEight      protoField = 8
	fieldNine       protoField = 9
	fieldTen        protoField = 10
	fieldEleven     protoField = 11
	fieldSeventeen  protoField = 17
	fieldNineteen   protoField = 19
	fieldTwenty     protoField = 20
	fieldTwentySix  protoField = 26
)

var (
	reGenModelEnum = regexp.MustCompile(`^MODEL_PLACEHOLDER_M([0-9]{1,9})$`)
	reModelSlug    = regexp.MustCompile(`^(?:gemini|claude|gpt|orchestrator|o[1-9])(?:-[a-z0-9]+(?:\.[a-z0-9]+)*)+$`)
	reControlChars = regexp.MustCompile(`[\x00-\x1f\x7f-\x9f]`)
)

// Turn represents a single decoded model generation turn.
type Turn struct {
	ConvoID              string    `json:"-"`
	StepIdx              int       `json:"step_idx"`
	Timestamp            string    `json:"timestamp"`
	ParsedAt             time.Time `json:"-"`
	ModelID              string    `json:"model_id"`
	ModelName            string    `json:"model_name,omitempty"`
	ModelSlug            string    `json:"-"`
	QuotaTrack           string    `json:"quota_track,omitempty"`
	PromptTokensUncached int64     `json:"prompt_tokens_uncached"`
	CachedTokens         int64     `json:"cached_tokens"`
	TotalInputTokens     int64     `json:"total_input_tokens"`
	OutputTokensTotal    int64     `json:"output_tokens_total"`
	ThinkingTokens       int64     `json:"thinking_tokens"`
	AnswerTokens         int64     `json:"-"`
	CacheHitRatioPct     float64   `json:"cache_hit_ratio_pct"`
	ResponseID           string    `json:"response_id,omitempty"`
	AgentID              string    `json:"-"`
	SessionID            string    `json:"-"`
	TTFTMs               *float64  `json:"ttft_ms,omitempty"`
	LatencyMs            *float64  `json:"latency_ms,omitempty"`
	EstimatedCostUSD     *float64  `json:"estimated_cost_usd,omitempty"`
	AvoidedCostUSD       *float64  `json:"-"`
	IsOverage            bool      `json:"-"`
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
	return len(s) > 0 && len(s) <= int(maxSlugLen) && reModelSlug.MatchString(s)
}

// ExtractGenerationModel reads the requested model ID and slug from a gen_metadata blob.
func ExtractGenerationModel(data []byte) (string, string, bool) {
	type pair struct{ mid, slug string }
	var (
		models = make(map[pair]struct{})
	)

	for _, f := range ParseWireFields(data) {
		if f.Number != int(fieldOne) || f.Kind != WireBytes {
			continue
		}
		var (
			slugs = make(map[string]struct{})
			enums = make(map[string]struct{})
		)
		for _, rf := range ParseWireFields(f.Bytes) {
			if rf.Kind != WireBytes {
				continue
			}
			if rf.Number == int(fieldNineteen) {
				slugs[string(rf.Bytes)] = struct{}{}
			} else if rf.Number == int(fieldTwenty) {
				var (
					k string
					v string
				)
				for _, kv := range ParseWireFields(rf.Bytes) {
					if kv.Kind != WireBytes {
						continue
					}
					if kv.Number == int(fieldOne) {
						k = string(kv.Bytes)
					} else if kv.Number == int(fieldTwo) {
						v = string(kv.Bytes)
					}
				}
				if k == string(textModelEnum) {
					enums[v] = struct{}{}
				}
			}
		}
		if len(slugs) != 1 || len(enums) != 1 {
			continue
		}
		var (
			slug    string
			enumVal string
		)
		for s := range slugs {
			slug = s
		}
		for e := range enums {
			enumVal = e
		}
		var (
			m = reGenModelEnum.FindStringSubmatch(enumVal)
		)
		if m != nil && ValidModelSlug(slug) {
			var (
				digits = m[1]
			)
			num, err := strconv.Atoi(digits)
			if err == nil {
				if len(digits) <= int(shortEnumLen) {
					num += int(shortEnumBase)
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

// ExtractStepValue decodes token telemetry and wire latency in one zero-slice-allocation pass.
func ExtractStepValue(metadata []byte) (Turn, bool) {
	if len(metadata) == 0 {
		return Turn{}, false
	}

	var (
		hasUsage       bool
		timestampISO   string
		parsedAt       time.Time
		hasCreated     bool
		hasReq         bool
		hasFirst       bool
		hasDone        bool
		tCreated       float64
		tReq           float64
		tFirst         float64
		tDone          float64
		f26            []float64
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

	ScanWireFields(metadata, func(f WireField) bool {
		if f.Kind != WireBytes {
			return true
		}
		switch f.Number {
		case int(fieldOne):
			var (
				sec    uint64
				nanos  uint64
				hasSec bool
			)
			ScanWireFields(f.Bytes, func(sf WireField) bool {
				if sf.Kind != WireVarint {
					return true
				}
				if sf.Number == int(fieldOne) {
					sec = sf.Varint
					hasSec = true
				} else if sf.Number == int(fieldTwo) {
					nanos = sf.Varint
				}
				return true
			})
			if hasSec || nanos > 0 {
				tCreated = float64(sec) + float64(nanos)/float64(nsPerSec)
				hasCreated = true
			}
			if timestampISO == "" && sec > 0 {
				var (
					dt = time.Unix(int64(sec), int64(nanos)).UTC()
				)
				{
					parsedAt = dt
					timestampISO = dt.Format(string(isoMicroLayout))
				}
			}
		case int(fieldSix):
			tReq, hasReq = parseTimestampField(f.Bytes)
		case int(fieldSeven):
			tFirst, hasFirst = parseTimestampField(f.Bytes)
		case int(fieldEight):
			tDone, hasDone = parseTimestampField(f.Bytes)
		case int(fieldNine):
			if !hasUsage {
				ScanWireFields(f.Bytes, func(sf WireField) bool {
					hasUsage = true
					switch {
					case sf.Number == int(fieldOne) && sf.Kind == WireVarint:
						modelID = sf.Varint
						hasModelID = true
					case sf.Number == int(fieldTwo) && sf.Kind == WireVarint:
						uncachedPrompt = int64(sf.Varint)
					case sf.Number == int(fieldThree) && sf.Kind == WireVarint:
						totalOutput = int64(sf.Varint)
					case sf.Number == int(fieldFive) && sf.Kind == WireVarint:
						cachedPrompt = int64(sf.Varint)
					case sf.Number == int(fieldSeven) && sf.Kind == WireBytes:
						agentID = string(sf.Bytes)
					case sf.Number == int(fieldEight) && sf.Kind == WireBytes:
						var (
							sub1    []byte
							sub2    []byte
							hasSub1 bool
							hasSub2 bool
						)
						ScanWireFields(sf.Bytes, func(s8 WireField) bool {
							if s8.Kind != WireBytes {
								return true
							}
							if s8.Number == int(fieldOne) {
								sub1 = s8.Bytes
								hasSub1 = true
							} else if s8.Number == int(fieldTwo) {
								sub2 = s8.Bytes
								hasSub2 = true
							}
							return true
						})
						if hasSub2 {
							sessionID = string(sub2)
						} else if hasSub1 && string(sub1) != string(textSessionKey) {
							sessionID = string(sub1)
						} else {
							var (
								cleaned = reControlChars.ReplaceAllString(string(sf.Bytes), "")
							)
							sessionID = strings.TrimSpace(strings.ReplaceAll(cleaned, string(textSessionKey), ""))
						}
					case sf.Number == int(fieldNine) && sf.Kind == WireVarint:
						thinkingTokens = int64(sf.Varint)
					case sf.Number == int(fieldTen) && sf.Kind == WireVarint:
						answerTokens = int64(sf.Varint)
					case sf.Number == int(fieldEleven) && sf.Kind == WireBytes:
						responseID = string(sf.Bytes)
					}
					return true
				})
			}
		case int(fieldTwentySix):
			if ts, ok := parseTimestampField(f.Bytes); ok && ts > float64(zeroThreshold) {
				f26 = append(f26, ts)
			} else {
				ScanWireFields(f.Bytes, func(sf WireField) bool {
					if sf.Kind != WireBytes {
						return true
					}
					if tsSub, ok := parseTimestampField(sf.Bytes); ok && tsSub > float64(zeroThreshold) {
						f26 = append(f26, tsSub)
					} else {
						ScanWireFields(sf.Bytes, func(ssf WireField) bool {
							if ssf.Kind == WireBytes {
								if tsNested, ok := parseTimestampField(ssf.Bytes); ok && tsNested > float64(zeroThreshold) {
									f26 = append(f26, tsNested)
								}
							}
							return true
						})
					}
					return true
				})
			}
		}
		return true
	})

	if !hasUsage {
		return Turn{}, false
	}

	var (
		totalInput  = uncachedPrompt + cachedPrompt
		cacheHitPct = float64(zeroThreshold)
		midStr      = string(textUnknown)
	)
	if totalInput > 0 {
		cacheHitPct = math.Round((float64(cachedPrompt)/float64(totalInput)*float64(pctScale))*float64(roundScale)) / float64(roundScale)
	}
	if answerTokens == 0 && totalOutput >= thinkingTokens {
		answerTokens = totalOutput - thinkingTokens
	}
	if hasModelID {
		midStr = strconv.FormatUint(modelID, int(decimalBase))
	}

	ttftMs, latencyMs := resolveLatencies(hasCreated, tCreated, hasReq, tReq, hasFirst, tFirst, hasDone, tDone, f26)
	return Turn{
		Timestamp:            timestampISO,
		ParsedAt:             parsedAt,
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
		TTFTMs:               ttftMs,
		LatencyMs:            latencyMs,
	}, true
}

// ExtractStepData decodes both token telemetry and wire latency in a single protobuf pass.
func ExtractStepData(metadata []byte) *Turn {
	turn, ok := ExtractStepValue(metadata)
	if !ok {
		return nil
	}
	return &turn
}

// ExtractStepTelemetry decodes token usage and timestamp from steps.metadata.
func ExtractStepTelemetry(metadata []byte) *Turn {
	if len(metadata) == 0 {
		return nil
	}
	return extractTurnFields(ParseWireFields(metadata))
}

func extractTurnFields(topFields []WireField) *Turn {
	var (
		timestampISO string
		parsedAt     time.Time
		usageFields  []WireField
	)

	for _, f := range topFields {
		if f.Kind != WireBytes {
			continue
		}
		if f.Number == int(fieldOne) && timestampISO == "" {
			var (
				sec   int64
				nanos int64
			)
			for _, sf := range ParseWireFields(f.Bytes) {
				if sf.Kind != WireVarint {
					continue
				}
				if sf.Number == int(fieldOne) {
					sec = int64(sf.Varint)
				} else if sf.Number == int(fieldTwo) {
					nanos = int64(sf.Varint)
				}
			}
			if sec > 0 {
				var (
					dt = time.Unix(sec, nanos).UTC()
				)
				{
					parsedAt = dt
					timestampISO = dt.Format(string(isoMicroLayout))
				}
			}
		} else if f.Number == int(fieldNine) && len(usageFields) == 0 {
			usageFields = ParseWireFields(f.Bytes)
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
		case sf.Number == int(fieldOne) && sf.Kind == WireVarint:
			modelID = sf.Varint
			hasModelID = true
		case sf.Number == int(fieldTwo) && sf.Kind == WireVarint:
			uncachedPrompt = int64(sf.Varint)
		case sf.Number == int(fieldThree) && sf.Kind == WireVarint:
			totalOutput = int64(sf.Varint)
		case sf.Number == int(fieldFive) && sf.Kind == WireVarint:
			cachedPrompt = int64(sf.Varint)
		case sf.Number == int(fieldSeven) && sf.Kind == WireBytes:
			agentID = string(sf.Bytes)
		case sf.Number == int(fieldEight) && sf.Kind == WireBytes:
			var (
				sub1    []byte
				sub2    []byte
				hasSub1 bool
				hasSub2 bool
			)
			for _, s8 := range ParseWireFields(sf.Bytes) {
				if s8.Kind != WireBytes {
					continue
				}
				if s8.Number == int(fieldOne) {
					sub1 = s8.Bytes
					hasSub1 = true
				} else if s8.Number == int(fieldTwo) {
					sub2 = s8.Bytes
					hasSub2 = true
				}
			}
			if hasSub2 {
				sessionID = string(sub2)
			} else if hasSub1 && string(sub1) != string(textSessionKey) {
				sessionID = string(sub1)
			} else {
				var (
					cleaned = reControlChars.ReplaceAllString(string(sf.Bytes), "")
				)
				sessionID = strings.TrimSpace(strings.ReplaceAll(cleaned, string(textSessionKey), ""))
			}
		case sf.Number == int(fieldNine) && sf.Kind == WireVarint:
			thinkingTokens = int64(sf.Varint)
		case sf.Number == int(fieldTen) && sf.Kind == WireVarint:
			answerTokens = int64(sf.Varint)
		case sf.Number == int(fieldEleven) && sf.Kind == WireBytes:
			responseID = string(sf.Bytes)
		}
	}

	var (
		totalInput  = uncachedPrompt + cachedPrompt
		cacheHitPct = float64(zeroThreshold)
		midStr      = string(textUnknown)
	)
	if totalInput > 0 {
		cacheHitPct = math.Round((float64(cachedPrompt)/float64(totalInput)*float64(pctScale))*float64(roundScale)) / float64(roundScale)
	}
	if answerTokens == 0 && totalOutput >= thinkingTokens {
		answerTokens = totalOutput - thinkingTokens
	}
	if hasModelID {
		midStr = strconv.FormatUint(modelID, int(decimalBase))
	}

	return &Turn{
		Timestamp:            timestampISO,
		ParsedAt:             parsedAt,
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
	var (
		sec    uint64
		nanos  uint64
		hasSec bool
	)
	ScanWireFields(b, func(sf WireField) bool {
		if sf.Kind != WireVarint {
			return true
		}
		if sf.Number == int(fieldOne) {
			sec = sf.Varint
			hasSec = true
		} else if sf.Number == int(fieldTwo) {
			nanos = sf.Varint
		}
		return true
	})
	if hasSec || nanos > 0 {
		return float64(sec) + float64(nanos)/float64(nsPerSec), true
	}
	return 0, false
}

// ExtractWireLatencyMs computes TTFT and end-to-end turn latency from steps.metadata.
func ExtractWireLatencyMs(raw []byte) (*float64, *float64) {
	if len(raw) == 0 {
		return nil, nil
	}
	return extractLatencyFields(ParseWireFields(raw))
}

func extractLatencyFields(topFields []WireField) (*float64, *float64) {
	var (
		hasCreated, hasReq, hasFirst, hasDone bool
		tCreated, tReq, tFirst, tDone         float64
		f26                                   []float64
	)

	for _, f := range topFields {
		if f.Kind != WireBytes {
			continue
		}
		switch f.Number {
		case int(fieldOne):
			tCreated, hasCreated = parseTimestampField(f.Bytes)
		case int(fieldSix):
			tReq, hasReq = parseTimestampField(f.Bytes)
		case int(fieldSeven):
			tFirst, hasFirst = parseTimestampField(f.Bytes)
		case int(fieldEight):
			tDone, hasDone = parseTimestampField(f.Bytes)
		case int(fieldTwentySix):
			if ts, ok := parseTimestampField(f.Bytes); ok && ts > float64(zeroThreshold) {
				f26 = append(f26, ts)
			} else {
				for _, sf := range ParseWireFields(f.Bytes) {
					if sf.Kind != WireBytes {
						continue
					}
					if tsSub, ok := parseTimestampField(sf.Bytes); ok && tsSub > float64(zeroThreshold) {
						f26 = append(f26, tsSub)
					} else {
						for _, ssf := range ParseWireFields(sf.Bytes) {
							if ssf.Kind == WireBytes {
								if tsNested, ok := parseTimestampField(ssf.Bytes); ok && tsNested > float64(zeroThreshold) {
									f26 = append(f26, tsNested)
								}
							}
						}
					}
				}
			}
		}
	}

	return resolveLatencies(hasCreated, tCreated, hasReq, tReq, hasFirst, tFirst, hasDone, tDone, f26)
}

func resolveLatencies(
	hasCreated bool, tCreated float64,
	hasReq bool, tReq float64,
	hasFirst bool, tFirst float64,
	hasDone bool, tDone float64,
	f26 []float64,
) (*float64, *float64) {
	var (
		req         float64
		hasReqFinal bool
	)
	if hasReq {
		req = tReq
		hasReqFinal = true
	} else if hasCreated {
		req = tCreated
		hasReqFinal = true
	}

	var (
		first         = tFirst
		hasFirstFinal = hasFirst
		done          = tDone
		hasDoneFinal  = hasDone
		minF26        float64
		maxF26        float64
		hasValidF26   bool
	)
	for _, ts := range f26 {
		if hasReqFinal && ts < req {
			continue
		}
		if !hasValidF26 {
			minF26 = ts
			maxF26 = ts
			hasValidF26 = true
		} else {
			if ts < minF26 {
				minF26 = ts
			}
			if ts > maxF26 {
				maxF26 = ts
			}
		}
	}

	if hasValidF26 {
		if !hasFirstFinal {
			first = minF26
			hasFirstFinal = true
		}
		if !hasDoneFinal || maxF26 > done {
			done = maxF26
			hasDoneFinal = true
		}
	}

	var (
		ttftMs    *float64
		latencyMs *float64
	)
	if hasReqFinal {
		if hasFirstFinal {
			var (
				diff = (first - req) * float64(msPerSec)
			)
			if diff > float64(zeroThreshold) && diff < float64(maxTTFTMs) {
				var (
					v = math.Round(diff*float64(roundScale)) / float64(roundScale)
				)
				ttftMs = &v
			}
		}
		if hasDoneFinal {
			var (
				diff = (done - req) * float64(msPerSec)
			)
			if diff > float64(zeroThreshold) && diff < float64(maxLatencyMs) {
				var (
					v = math.Round(diff*float64(roundScale)) / float64(roundScale)
				)
				latencyMs = &v
			}
		}
	}
	return ttftMs, latencyMs
}

// ExtractTrajectoryMetadata decodes trajectory_metadata_blob.
func ExtractTrajectoryMetadata(raw []byte) TrajectoryMeta {
	var (
		meta = TrajectoryMeta{
			GitBranch: string(textMainBranch),
			AgentName: string(textDefAgent),
		}
	)
	if len(raw) == 0 {
		return meta
	}

	var (
		fMap = make(map[int]WireField)
	)
	for _, f := range ParseWireFields(raw) {
		fMap[f.Number] = f
	}

	if f, ok := fMap[int(fieldOne)]; ok && f.Kind == WireBytes {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.Kind != WireBytes {
				continue
			}
			if sf.Number == int(fieldOne) {
				meta.RawWorkspaceURI = strings.TrimSpace(string(sf.Bytes))
			} else if sf.Number == int(fieldFour) {
				if br := strings.TrimSpace(string(sf.Bytes)); br != "" {
					meta.GitBranch = br
				}
			}
		}
	}
	if meta.RawWorkspaceURI == "" {
		if f, ok := fMap[int(fieldSeven)]; ok && f.Kind == WireBytes {
			meta.RawWorkspaceURI = strings.TrimSpace(string(f.Bytes))
		}
	}
	if f, ok := fMap[int(fieldSix)]; ok && f.Kind == WireBytes {
		meta.ConvoID = strings.TrimSpace(string(f.Bytes))
	}
	if f, ok := fMap[int(fieldSeventeen)]; ok && f.Kind == WireVarint && f.Varint == 1 {
		meta.IsSubagent = true
	}
	if f, ok := fMap[int(fieldFive)]; ok && f.Kind == WireBytes {
		meta.ParentConvoID = strings.TrimSpace(string(f.Bytes))
	}
	if f, ok := fMap[int(fieldEight)]; ok && f.Kind == WireBytes {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.Kind != WireBytes {
				continue
			}
			if sf.Number == int(fieldOne) {
				meta.SubagentType = strings.TrimSpace(string(sf.Bytes))
			} else if sf.Number == int(fieldTwo) {
				meta.SubagentRole = strings.TrimSpace(string(sf.Bytes))
			}
		}
	}
	if f, ok := fMap[int(fieldFour)]; ok && f.Kind == WireBytes {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.Kind != WireBytes {
				continue
			}
			if sf.Number == int(fieldOne) {
				if an := strings.TrimSpace(string(sf.Bytes)); an != "" {
					meta.AgentName = an
				}
			} else if sf.Number == int(fieldEight) {
				meta.AgentDescription = strings.TrimSpace(string(sf.Bytes))
			}
		}
	}
	if f, ok := fMap[int(fieldTen)]; ok && f.Kind == WireBytes {
		for _, sf := range ParseWireFields(f.Bytes) {
			if sf.Kind != WireBytes {
				continue
			}
			for _, ssf := range ParseWireFields(sf.Bytes) {
				if ssf.Kind == WireBytes {
					var (
						s = string(ssf.Bytes)
					)
					if strings.HasPrefix(s, string(textFilePrefix)) || strings.HasSuffix(s, string(textMdSuffix)) || strings.HasSuffix(s, string(textJSONSuffix)) {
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
