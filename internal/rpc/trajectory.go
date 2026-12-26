package rpc

import (
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/internal/catalog"
	"antigravity-token-dashboard-go/internal/telemetry"
	"github.com/google/uuid"
	"github.com/samber/do/v2"
)

const (
	rpcPrefix         = "/exa.language_server_pb.LanguageServerService/"
	maxFetchesPerSync = 8
	maxTrajBytes      = 16 * 1024 * 1024
)

type cachedSession struct {
	Port        int
	ModTime     string
	StepCount   int64
	HasStepCnt  bool
	LastAttempt int
	Ready       bool
	Turns       []telemetry.Turn
	Meta        telemetry.ConversationMeta
}

// TrajectoryClient supplements local SQLite telemetry with cloud/in-memory trajectories from the local language server.
type TrajectoryClient struct {
	mu       sync.Mutex
	sessions map[string]*cachedSession
	syncNum  int
}

func NewTrajectoryClient() *TrajectoryClient {
	return &TrajectoryClient{
		sessions: make(map[string]*cachedSession),
	}
}

// NewTrajectoryClientWithInjector provides TrajectoryClient via samber/do.
func NewTrajectoryClientWithInjector(i do.Injector) (*TrajectoryClient, error) {
	return NewTrajectoryClient(), nil
}

// Package registers TrajectoryClient into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewTrajectoryClientWithInjector),
)

// SupplementedSession pairs conversation metadata with its parsed turns.
type SupplementedSession struct {
	Meta  telemetry.ConversationMeta
	Turns []telemetry.Turn
}

// Supplement fetches sessions from the local language server that are not present in localIDs.
func (tc *TrajectoryClient) Supplement(endpoints []EndpointCredentials, localIDs map[string]bool, cat *catalog.Catalog) []SupplementedSession {
	tc.mu.Lock()
	defer tc.mu.Unlock()

	type listingEntry struct {
		ep      EndpointCredentials
		listing map[string]any
	}
	var listings []listingEntry
	seenPorts := make(map[int]bool)

	for _, ep := range endpoints {
		if seenPorts[ep.Port] {
			continue
		}
		seenPorts[ep.Port] = true
		resp, err := fetchRPCJSON(ep, rpcPrefix+"GetAllCascadeTrajectories", []byte("{}"), 2*time.Second, maxTrajBytes)
		if err != nil {
			continue
		}
		if summaries, ok := resp["trajectorySummaries"].(map[string]any); ok {
			listings = append(listings, listingEntry{ep: ep, listing: summaries})
		}
	}

	if len(listings) > 0 {
		tc.syncNum++
		refreshedPorts := make(map[int]bool)
		for _, l := range listings {
			refreshedPorts[l.ep.Port] = true
		}

		nextSessions := make(map[string]*cachedSession)
		for cid, row := range tc.sessions {
			if !refreshedPorts[row.Port] && !localIDs[cid] {
				nextSessions[cid] = row
			}
		}

		type cand struct {
			rawID string
			row   *cachedSession
			ep    EndpointCredentials
		}
		var candidates []cand
		listedIDs := make(map[string]bool)

		for _, l := range listings {
			for rawID, rawSum := range l.listing {
				parsedUUID, err := uuid.Parse(rawID)
				if err != nil {
					continue
				}
				cid := strings.ToLower(parsedUUID.String())
				if listedIDs[cid] || localIDs[cid] {
					continue
				}
				summary, ok := rawSum.(map[string]any)
				if !ok {
					continue
				}
				listedIDs[cid] = true
				modTime := strings.TrimSpace(asStr(summary["lastModifiedTime"]))
				stepCnt, hasStepCnt := parseInt64(summary["stepCount"])
				versioned := modTime != "" || hasStepCnt

				old := tc.sessions[cid]
				ready := old != nil && old.Port == l.ep.Port && old.Ready && versioned &&
					old.ModTime == modTime && old.StepCount == stepCnt && old.HasStepCnt == hasStepCnt
				lastAttempt := 0
				var turns []telemetry.Turn
				if old != nil {
					lastAttempt = old.LastAttempt
					turns = old.Turns
				}
				row := &cachedSession{
					Port:        l.ep.Port,
					ModTime:     modTime,
					StepCount:   stepCnt,
					HasStepCnt:  hasStepCnt,
					LastAttempt: lastAttempt,
					Ready:       ready,
					Turns:       turns,
					Meta:        buildSessionMeta(cid, summary),
				}
				nextSessions[cid] = row
				if !row.Ready {
					candidates = append(candidates, cand{rawID: rawID, row: row, ep: l.ep})
				}
			}
		}
		tc.sessions = nextSessions

		sort.SliceStable(candidates, func(i, j int) bool {
			if candidates[i].row.LastAttempt != candidates[j].row.LastAttempt {
				return candidates[i].row.LastAttempt < candidates[j].row.LastAttempt
			}
			if candidates[i].row.ModTime != candidates[j].row.ModTime {
				return candidates[i].row.ModTime > candidates[j].row.ModTime
			}
			return candidates[i].rawID > candidates[j].rawID
		})

		limit := maxFetchesPerSync
		if len(candidates) < limit {
			limit = len(candidates)
		}
		for _, c := range candidates[:limit] {
			c.row.LastAttempt = tc.syncNum
			body, _ := json.Marshal(map[string]string{"cascadeId": c.rawID})
			payload, err := fetchRPCJSON(c.ep, rpcPrefix+"GetCascadeTrajectory", body, 2*time.Second, maxTrajBytes)
			if err != nil {
				continue
			}
			turns, ok := parseTrajectoryTurns(c.row.Meta.ConvoID, payload, cat)
			if ok {
				c.row.Turns = turns
				c.row.Ready = true
			}
		}
	}

	var out []SupplementedSession
	for cid, row := range tc.sessions {
		if !localIDs[cid] && len(row.Turns) > 0 {
			turnsCopy := make([]telemetry.Turn, len(row.Turns))
			copy(turnsCopy, row.Turns)
			out = append(out, SupplementedSession{Meta: row.Meta, Turns: turnsCopy})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ti := out[i].Turns[len(out[i].Turns)-1].Timestamp
		tj := out[j].Turns[len(out[j].Turns)-1].Timestamp
		if ti != tj {
			return ti > tj
		}
		return out[i].Meta.ConvoID > out[j].Meta.ConvoID
	})
	return out
}

func buildSessionMeta(convoID string, summary map[string]any) telemetry.ConversationMeta {
	var primary map[string]any
	if wsList, ok := summary["workspaces"].([]any); ok && len(wsList) > 0 {
		primary, _ = wsList[0].(map[string]any)
	}
	uri := firstNonEmpty(
		asStr(primary["workspaceFolderAbsoluteUri"]),
		asStr(primary["gitRootAbsoluteUri"]),
		asStr(summary["workspaceFolderAbsoluteUri"]),
		asStr(summary["workspaceUri"]),
	)
	wsPath, wsName := telemetry.CleanWorkspacePath(asStr(primary["name"]))
	if wsName == "Unknown Workspace" {
		if u, err := url.Parse(uri); err == nil && u.Path != "" {
			wsPath, wsName = telemetry.CleanWorkspacePath(u.Path)
		}
		if wsName == "Unknown Workspace" {
			wsName = "语言服务（工作区未知）"
		}
	}
	ann, _ := summary["annotations"].(map[string]any)
	title := firstNonEmpty(asStr(ann["title"]), asStr(summary["summary"]))
	if title == "" {
		short := convoID
		if len(short) > 8 {
			short = short[:8]
		}
		title = "Conversation " + short
	}
	return telemetry.ConversationMeta{
		ConvoID:       convoID,
		Title:         title,
		Workspace:     wsName,
		WorkspaceName: wsName,
		WorkspacePath: wsPath,
		GitBranch:     "main",
		AgentName:     "default",
	}
}

func parseTrajectoryTurns(convoID string, resp map[string]any, cat *catalog.Catalog) ([]telemetry.Turn, bool) {
	traj, _ := resp["trajectory"].(map[string]any)
	steps, ok := traj["steps"].([]any)
	if !ok {
		return nil, false
	}
	if exp, ok := parseInt64(resp["numTotalSteps"]); ok && int(exp) > len(steps) {
		return nil, false
	}

	byIdx := make(map[int]telemetry.Turn)
	for pos, sItem := range steps {
		step, ok := sItem.(map[string]any)
		if !ok {
			continue
		}
		meta, _ := step["metadata"].(map[string]any)
		usage, _ := meta["modelUsage"].(map[string]any)
		if len(usage) == 0 {
			if retries, ok := meta["retryInfos"].([]any); ok && len(retries) > 0 {
				if r0, ok := retries[0].(map[string]any); ok {
					usage, _ = r0["usage"].(map[string]any)
				}
			}
		}
		if len(usage) == 0 {
			continue
		}
		createdAt := strings.TrimSpace(asStr(meta["createdAt"]))
		if createdAt == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			continue
		}
		uncached, okU := parseInt64(usage["inputTokens"])
		cached, okC := parseInt64(usage["cacheReadTokens"])
		output, okO := parseInt64(usage["outputTokens"])
		if !okU && !okC && !okO {
			continue
		}
		planner, _ := step["plannerResponse"].(map[string]any)
		thinking, okT := parseInt64(planner["thinkingTokens"])
		if !okT {
			thinking, _ = parseInt64(usage["thinkingOutputTokens"])
		}
		if thinking > output {
			thinking = output
		}
		answer, okA := parseInt64(planner["responseTokens"])
		if !okA {
			answer, okA = parseInt64(usage["responseOutputTokens"])
		}
		if !okA {
			answer = output - thinking
			if answer < 0 {
				answer = 0
			}
		}
		idx := pos
		if srcInfo, ok := meta["sourceTrajectoryStepInfo"].(map[string]any); ok {
			if si, ok := parseInt64(srcInfo["stepIndex"]); ok {
				idx = int(si)
			}
		}
		modelRaw := ""
		switch mv := usage["model"].(type) {
		case string:
			modelRaw = mv
		case float64:
			modelRaw = strconv.FormatInt(int64(mv), 10)
		}
		mid := "unknown"
		if modelRaw != "" {
			mid = cat.ResolveModelID(modelRaw)
		}
		totalIn := uncached + cached
		cachePct := 0.0
		if totalIn > 0 {
			cachePct = float64(int(float64(cached)/float64(totalIn)*10000+0.5)) / 100
		}
		byIdx[idx] = telemetry.Turn{
			ConvoID:              convoID,
			StepIdx:              idx,
			Timestamp:            ts.UTC().Format("2006-01-02T15:04:05.999999+00:00"),
			ParsedAt:             ts.UTC(),
			ModelID:              mid,
			PromptTokensUncached: uncached,
			CachedTokens:         cached,
			TotalInputTokens:     totalIn,
			OutputTokensTotal:    output,
			ThinkingTokens:       thinking,
			AnswerTokens:         answer,
			CacheHitRatioPct:     cachePct,
		}
	}

	out := make([]telemetry.Turn, 0, len(byIdx))
	for _, t := range byIdx {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Timestamp != out[j].Timestamp {
			return out[i].Timestamp < out[j].Timestamp
		}
		return out[i].StepIdx < out[j].StepIdx
	})
	return out, true
}

func parseInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		if x >= 0 && x <= float64(1<<53-1) {
			return int64(x), true
		}
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil && n >= 0 {
			return n, true
		}
	}
	return 0, false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
