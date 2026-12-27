package catalog

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/assets"
	"antigravity-token-dashboard-go/internal/config"
	"github.com/samber/do/v2"
)

var rePlaceholderM = regexp.MustCompile(`(?i)^MODEL_PLACEHOLDER_M([0-9]{1,9})$`)

// Rates holds per-million-token USD pricing.
type Rates struct {
	PromptUncached  float64 `json:"prompt_uncached"`
	PromptCached    float64 `json:"prompt_cached"`
	CandidateOutput float64 `json:"candidate_output"`
}

// ModelInfo represents merged metadata and pricing for a single model ID.
type ModelInfo struct {
	ID              string
	Name            string
	CanonicalName   string
	Provider        string
	Family          string
	TrackID         string
	Status          string
	Rates           *Rates
	ChangesOn       map[string]Rates
	WireAliases     []string
	RawMergedObject map[string]any
}

// Catalog holds the merged model census, pricing, currency, and quota tracks.
type Catalog struct {
	mu             sync.RWMutex
	models         map[string]*ModelInfo
	aliasToID      map[string]string
	rawPricing     map[string]any
	rawModelsMeta  map[string]any
	currency       map[string]any
	usdToGBP       float64
	quotaLimits    map[string]float64
	quotaTracks    []map[string]any
	catalogVersion int
}

// NewCatalogWithInjector constructs the Catalog using AppConfig from samber/do.
func NewCatalogWithInjector(i do.Injector) (*Catalog, error) {
	cfg, err := do.Invoke[*config.AppConfig](i)
	if err != nil {
		return nil, err
	}
	return Load(cfg.StateDir)
}

// Package registers Catalog into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewCatalogWithInjector),
)

// Load builds the catalog from embedded config/models.json, pricing.json, pricing_official.json,
// and overlays any cached ~/.antigravity-token-dashboard/model_catalog.json.
func Load(stateDir string) (*Catalog, error) {
	c := &Catalog{
		models:      make(map[string]*ModelInfo),
		aliasToID:   make(map[string]string),
		usdToGBP:    0.79,
		quotaLimits: make(map[string]float64),
	}

	modelsBytes, err := assets.ReadConfigFile("models.json")
	if err != nil {
		return nil, err
	}
	pricingBytes, err := assets.ReadConfigFile("pricing.json")
	if err != nil {
		return nil, err
	}
	officialBytes, _ := assets.ReadConfigFile("pricing_official.json")

	var rawModels map[string]any
	if err := json.Unmarshal(modelsBytes, &rawModels); err != nil {
		return nil, err
	}
	var rawPricing map[string]any
	if err := json.Unmarshal(pricingBytes, &rawPricing); err != nil {
		return nil, err
	}
	c.rawPricing = rawPricing
	c.rawModelsMeta = rawModels

	if cur, ok := rawPricing["currency"].(map[string]any); ok {
		c.currency = cur
		if fx, ok := toFloat(cur["usd_to_gbp_fx_rate"]); ok && fx > 0 {
			c.usdToGBP = fx
		}
	}
	if sub, ok := rawPricing["subscription"].(map[string]any); ok {
		if ql, ok := sub["quota_limits"].(map[string]any); ok {
			for k, v := range ql {
				if f, ok := toFloat(v); ok {
					c.quotaLimits[k] = f
				}
			}
		}
	}
	if qt, ok := rawPricing["quota_tracks"].([]any); ok {
		for _, item := range qt {
			if m, ok := item.(map[string]any); ok {
				c.quotaTracks = append(c.quotaTracks, m)
			}
		}
	}

	defaults := map[string]any{}
	if d, ok := rawModels["_defaults"].(map[string]any); ok {
		defaults = d
	}

	// 1. Seed from models.json
	if mMap, ok := rawModels["models"].(map[string]any); ok {
		for mid, v := range mMap {
			entry, ok := v.(map[string]any)
			if !ok {
				continue
			}
			merged := cloneMap(defaults)
			for k, val := range entry {
				merged[k] = val
			}
			c.upsertModelLocked(mid, merged)
		}
	}

	// 2. Overlay pricing.json models
	if pModels, ok := rawPricing["models"].(map[string]any); ok {
		for mid, v := range pModels {
			entry, ok := v.(map[string]any)
			if !ok {
				continue
			}
			c.mergeIntoModelLocked(mid, entry)
		}
	}

	// 3. Overlay pricing_official.json if present
	if len(officialBytes) > 0 {
		var off map[string]any
		if json.Unmarshal(officialBytes, &off) == nil {
			if offModels, ok := off["models"].(map[string]any); ok {
				for mid, v := range offModels {
					if entry, ok := v.(map[string]any); ok {
						c.mergeIntoModelLocked(mid, entry)
					}
				}
			}
		}
	}

	// 4. Overlay cached team model_catalog.json if present
	if stateDir != "" {
		c.LoadCachedOverlay(filepath.Join(stateDir, "model_catalog.json"))
	}

	return c, nil
}

// LoadCachedOverlay merges a persisted model_catalog.json file into the live catalog.
func (c *Catalog) LoadCachedOverlay(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cached struct {
		Version int                       `json:"version"`
		Models  map[string]map[string]any `json:"models"`
	}
	if err := json.Unmarshal(data, &cached); err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cached.Version > c.catalogVersion {
		c.catalogVersion = cached.Version
	}
	for mid, entry := range cached.Models {
		if del, _ := entry["deleted"].(bool); del {
			delete(c.models, mid)
			continue
		}
		c.mergeIntoModelLocked(mid, entry)
	}
}

func (c *Catalog) upsertModelLocked(mid string, merged map[string]any) {
	info := &ModelInfo{
		ID:              mid,
		Name:            strField(merged, "name", "Model "+mid),
		CanonicalName:   strField(merged, "canonical_name", ""),
		Provider:        strField(merged, "provider", "google"),
		Family:          strField(merged, "family", "unknown"),
		TrackID:         strField(merged, "track_id", "gemini"),
		Status:          strField(merged, "status", "active"),
		ChangesOn:       make(map[string]Rates),
		RawMergedObject: merged,
	}
	if r := parseRates(merged["rates_per_million"]); r != nil {
		info.Rates = r
	}
	if co, ok := merged["changes_on"].(map[string]any); ok {
		normCO := make(map[string]any, len(co))
		for dateStr, rv := range co {
			if r := parseRates(rv); r != nil {
				info.ChangesOn[dateStr] = *r
				normEntry := map[string]any{
					"prompt_uncached":  r.PromptUncached,
					"prompt_cached":    r.PromptCached,
					"candidate_output": r.CandidateOutput,
				}
				if rm, ok := rv.(map[string]any); ok {
					for k, v := range rm {
						if _, exists := normEntry[k]; !exists {
							normEntry[k] = v
						}
					}
				}
				normCO[dateStr] = normEntry
			} else {
				normCO[dateStr] = rv
			}
		}
		merged["changes_on"] = normCO
	}
	if aliases, ok := merged["wire_aliases"].([]any); ok {
		for _, a := range aliases {
			if s, ok := a.(string); ok && s != "" {
				info.WireAliases = append(info.WireAliases, s)
				c.aliasToID[strings.ToLower(s)] = mid
			}
		}
	}
	c.aliasToID[strings.ToLower(mid)] = mid
	c.models[mid] = info
}

func (c *Catalog) mergeIntoModelLocked(mid string, patch map[string]any) {
	existing, ok := c.models[mid]
	if !ok {
		c.upsertModelLocked(mid, cloneMap(patch))
		return
	}
	for k, v := range patch {
		existing.RawMergedObject[k] = v
	}
	c.upsertModelLocked(mid, existing.RawMergedObject)
}

// ResolveModelID normalizes wire enum names, slugs, or numeric IDs to a canonical model ID.
func (c *Catalog) ResolveModelID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "unknown"
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	if _, ok := c.models[s]; ok {
		return s
	}
	if id, ok := c.aliasToID[strings.ToLower(s)]; ok {
		return id
	}
	if m := rePlaceholderM.FindStringSubmatch(s); m != nil {
		digits := m[1]
		if num, err := strconv.Atoi(digits); err == nil {
			if len(digits) <= 3 {
				num += 1000
			}
			cand := strconv.Itoa(num)
			if _, ok := c.models[cand]; ok {
				return cand
			}
			return cand
		}
	}
	return s
}

// ModelName returns the display name for a model ID.
func (c *Catalog) ModelName(modelID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if m, ok := c.models[modelID]; ok && m.Name != "" {
		return m.Name
	}
	return "Model " + modelID
}

// QuotaTrack returns "gemini" or "claude_gpt" for a given model ID.
func (c *Catalog) QuotaTrack(modelID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if m, ok := c.models[modelID]; ok {
		if m.TrackID != "" {
			return m.TrackID
		}
		lower := strings.ToLower(m.Name + " " + m.Provider + " " + m.Family)
		if strings.Contains(lower, "claude") || strings.Contains(lower, "anthropic") || strings.Contains(lower, "gpt") || strings.Contains(lower, "openai") {
			return "claude_gpt"
		}
	}
	lower := strings.ToLower(modelID)
	if strings.Contains(lower, "claude") || strings.Contains(lower, "gpt") {
		return "claude_gpt"
	}
	return "gemini"
}

// ExactRates returns the active per-million USD rates for a model at timestamp ts.
func (c *Catalog) ExactRates(modelID string, ts time.Time) *Rates {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m, ok := c.models[modelID]
	if !ok {
		return nil
	}
	var active *Rates
	if m.Rates != nil {
		cp := *m.Rates
		active = &cp
	}
	if len(m.ChangesOn) > 0 && !ts.IsZero() {
		day := ts.UTC().Format("2006-01-02")
		var dates []string
		for d := range m.ChangesOn {
			if d <= day {
				dates = append(dates, d)
			}
		}
		if len(dates) > 0 {
			sort.Strings(dates)
			r := m.ChangesOn[dates[len(dates)-1]]
			active = &r
		}
	}
	return active
}

// EstimateCostUSD calculates the API-equivalent USD cost for a turn (nil if model is unpriced).
func (c *Catalog) EstimateCostUSD(modelID string, ts time.Time, uncached, cached, output int64) *float64 {
	r := c.ExactRates(modelID, ts)
	if r == nil {
		return nil
	}
	cost := (float64(uncached)*r.PromptUncached +
		float64(cached)*r.PromptCached +
		float64(output)*r.CandidateOutput) / 1_000_000.0
	rounded := math.Round(cost*1_000_000) / 1_000_000
	return &rounded
}

// PricingModelsPayload returns the full pricing_models map for dashboard/data.js.
func (c *Catalog) PricingModelsPayload() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]any, len(c.models))
	for mid, m := range c.models {
		out[mid] = cloneMap(m.RawMergedObject)
	}
	return out
}

// CatalogMetaPayload returns the `catalog` object for dashboard/data.js.
func (c *Catalog) CatalogMetaPayload() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	families := map[string]any{}
	if f, ok := c.rawModelsMeta["_families"].(map[string]any); ok {
		families = f
	}
	return map[string]any{
		"schema_version": 2,
		"families":       families,
		"quota_tracks":   c.quotaTracks,
		"version":        c.catalogVersion,
	}
}

func (c *Catalog) CurrencyPayload() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.currency != nil {
		return cloneMap(c.currency)
	}
	return map[string]any{
		"default":            "GBP",
		"supported":          []string{"GBP", "USD"},
		"usd_to_gbp_fx_rate": c.usdToGBP,
	}
}

func (c *Catalog) USDToGBP() float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.usdToGBP
}

func (c *Catalog) QuotaLimit(key string, fallback float64) float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if v, ok := c.quotaLimits[key]; ok && v > 0 {
		return v
	}
	return fallback
}

func (c *Catalog) QuotaTracks() []map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.quotaTracks
}

func (c *Catalog) Version() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.catalogVersion
}

func parseRates(v any) *Rates {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	u, ok1 := toFloat(m["prompt_uncached"])
	ca, ok2 := toFloat(m["prompt_cached"])
	o, ok3 := toFloat(m["candidate_output"])
	if !ok1 || !ok2 || !ok3 {
		return nil
	}
	return &Rates{PromptUncached: u, PromptCached: ca, CandidateOutput: o}
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func strField(m map[string]any, key, fallback string) string {
	if s, ok := m[key].(string); ok && s != "" {
		return s
	}
	return fallback
}

func cloneMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
