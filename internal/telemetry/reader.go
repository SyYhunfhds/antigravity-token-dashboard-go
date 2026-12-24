package telemetry

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"antigravity-token-dashboard-go/internal/dao"
	"antigravity-token-dashboard-go/internal/model/entity"
	_ "github.com/gogf/gf/contrib/drivers/sqlite/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

var (
	summaryFilenames   = []string{"agyhub_summaries_proto.pb", "jetbox_summaries_proto.pb"}
	reWorkspaceEscape  = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
	reDrivePrefix      = regexp.MustCompile(`^/[A-Za-z]:(?:/|$)`)
	reDriveOnly        = regexp.MustCompile(`^[A-Za-z]:$`)
	rePbtxtTitle       = regexp.MustCompile(`title:\s*"([^"]+)"`)
	reUUID             = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	reSummaryFileURI   = regexp.MustCompile(`file://[/\\][^"\x00-\x1f\x7f]*`)
	reWireWorkspaceURI = regexp.MustCompile(`\x0a([\x80-\xff]?[\x01-\x7f])$`)
)

// ConversationMeta represents discovered metadata for a single conversation database.
type ConversationMeta struct {
	ConvoID          string
	DBPath           string
	Title            string
	Workspace        string
	WorkspacePath    string
	WorkspaceName    string
	GitBranch        string
	LastModified     float64
	SizeBytes        int64
	AgentName        string
	AgentDescription string
	AgentConfigURI   string
	IsSubagent       bool
	ParentConvoID    string
	SubagentType     string
	SubagentRole     string
}

// DefaultAntigravityDir returns ~/.gemini/antigravity.
func DefaultAntigravityDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity")
}

// AntigravityDataRoots returns existing desktop, CLI, IDE, and extra data roots.
func AntigravityDataRoots(primary string, extraDirs []string) []string {
	if primary == "" {
		primary = DefaultAntigravityDir()
	}
	parent := filepath.Dir(primary)
	base := filepath.Base(primary)
	candidates := []string{
		primary,
		filepath.Join(parent, base+"-cli"),
		filepath.Join(parent, base+"-ide"),
	}
	candidates = append(candidates, extraDirs...)

	var roots []string
	seen := make(map[string]struct{})
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		key := strings.ToLower(abs)
		if _, ok := seen[key]; ok {
			continue
		}
		if st, err := os.Stat(abs); err == nil && st.IsDir() {
			roots = append(roots, abs)
			seen[key] = struct{}{}
		}
	}
	return roots
}

// CleanWorkspacePath decodes a workspace URI/path and extracts its basename.
func CleanWorkspacePath(rawURI string) (string, string) {
	p := rawURI
	if strings.HasPrefix(p, "file://") {
		p = p[7:]
	}
	for i := 0; i < 2; i++ {
		if !reWorkspaceEscape.MatchString(p) {
			break
		}
		decoded, err := url.PathUnescape(p)
		if err != nil || !utf8.ValidString(decoded) || strings.ContainsRune(decoded, '\ufffd') || strings.ContainsRune(decoded, '\x00') {
			break
		}
		p = decoded
	}
	p = strings.TrimRight(strings.ReplaceAll(p, "\\", "/"), "/")
	if reDrivePrefix.MatchString(p) {
		p = p[1:]
	}
	name := p
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		name = p[idx+1:]
	}
	if name == "" || reDriveOnly.MatchString(name) {
		name = "Unknown Workspace"
	}
	return p, name
}

func sqliteReadOnlyDSN(dbPath string) string {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		abs = dbPath
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{
		Scheme:   "file",
		Path:     slashed,
		RawQuery: "mode=ro&_pragma=busy_timeout(5000)",
	}
	return u.String()
}

type summaryTitleCacheEntry struct {
	mtime int64
	size  int64
	data  map[string]string
}

var (
	summaryTitleCacheMu sync.Mutex
	summaryTitleCache   = make(map[string]summaryTitleCacheEntry)
)

func openReadOnlyGDB(dbPath string) (gdb.DB, error) {
	return gdb.New(gdb.ConfigNode{
		Type: "sqlite",
		Name: sqliteReadOnlyDSN(dbPath),
	})
}

func getConversationSummariesTitles(baseDir string) map[string]string {
	csDB := filepath.Join(baseDir, "conversation_summaries.db")
	st, err := os.Stat(csDB)
	if err != nil {
		return nil
	}
	abs, _ := filepath.Abs(csDB)

	summaryTitleCacheMu.Lock()
	if cached, ok := summaryTitleCache[abs]; ok && cached.mtime == st.ModTime().UnixNano() && cached.size == st.Size() {
		summaryTitleCacheMu.Unlock()
		return cached.data
	}
	summaryTitleCacheMu.Unlock()

	ctx := context.Background()
	db, err := openReadOnlyGDB(abs)
	if err != nil {
		return nil
	}
	defer func() { _ = db.Close(ctx) }()

	cols := dao.ConversationSummaries.Columns()
	var rows []entity.ConversationSummaries
	err = db.Model(dao.ConversationSummaries.Table()).Ctx(ctx).
		Fields(cols.ConversationId, cols.Title, cols.Preview).
		Scan(&rows)
	if err != nil {
		return nil
	}

	titles := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.ConversationId == "" {
			continue
		}
		cleanTitle := strings.TrimSpace(r.Title)
		if cleanTitle != "" {
			titles[r.ConversationId] = cleanTitle
		} else if r.Preview != "" {
			for _, ln := range strings.Split(r.Preview, "\n") {
				ln = strings.TrimSpace(ln)
				if ln != "" {
					runes := []rune(ln)
					if len(runes) > 80 {
						ln = strings.TrimSpace(string(runes[:80]))
					}
					titles[r.ConversationId] = ln
					break
				}
			}
		}
	}

	summaryTitleCacheMu.Lock()
	summaryTitleCache[abs] = summaryTitleCacheEntry{
		mtime: st.ModTime().UnixNano(),
		size:  st.Size(),
		data:  titles,
	}
	summaryTitleCacheMu.Unlock()
	return titles
}

// GetConversationTitle reads a human-readable title from annotations or conversation_summaries.db.
func GetConversationTitle(convoID, baseDir string) string {
	pbtxt := filepath.Join(baseDir, "annotations", convoID+".pbtxt")
	if data, err := os.ReadFile(pbtxt); err == nil {
		if m := rePbtxtTitle.FindSubmatch(data); m != nil {
			if t := strings.TrimSpace(string(m[1])); t != "" {
				return t
			}
		}
	}
	if titles := getConversationSummariesTitles(baseDir); titles != nil {
		if t := titles[convoID]; t != "" {
			return t
		}
	}
	short := convoID
	if len(short) > 8 {
		short = short[:8]
	}
	return "Conversation " + short
}

func extractSummaryWorkspaceURI(chunk []byte) string {
	loc := reSummaryFileURI.FindIndex(chunk)
	if loc == nil {
		return ""
	}
	uri := chunk[loc[0]:loc[1]]
	prefixStart := loc[0] - 3
	if prefixStart < 0 {
		prefixStart = 0
	}
	if m := reWireWorkspaceURI.FindSubmatch(chunk[prefixStart:loc[0]]); m != nil {
		rawLen := m[1]
		size := int(rawLen[len(rawLen)-1])
		if len(rawLen) == 2 {
			size = (size << 7) | int(rawLen[0]&0x7f)
		}
		if size >= 8 && size < len(uri) {
			if utf8.Valid(uri[:size]) {
				return string(uri[:size])
			}
		}
	}
	return string(uri)
}

// GetWorkspaceMapping reads workspace names from summary protobufs in baseDir.
func GetWorkspaceMapping(baseDir string) map[string]string {
	mapping := make(map[string]string)
	for _, fn := range summaryFilenames {
		content, err := os.ReadFile(filepath.Join(baseDir, fn))
		if err != nil {
			continue
		}
		matches := reUUID.FindAllIndex(content, -1)
		for _, loc := range matches {
			cid := string(content[loc[0]:loc[1]])
			end := loc[1] + 300
			if end > len(content) {
				end = len(content)
			}
			uri := extractSummaryWorkspaceURI(content[loc[1]:end])
			if uri != "" {
				_, ws := CleanWorkspacePath(uri)
				if ws != "Unknown Workspace" {
					if _, exists := mapping[cid]; !exists {
						mapping[cid] = ws
					}
				}
			}
		}
	}
	return mapping
}

func readModelSlugs(ctx context.Context, db gdb.DB) map[string]string {
	count, err := db.Model("sqlite_master").Ctx(ctx).
		Where("type", "table").
		Where("name", dao.GenMetadata.Table()).
		Count()
	if err != nil || count == 0 {
		return nil
	}
	cols := dao.GenMetadata.Columns()
	var rows []entity.GenMetadata
	if err := db.Model(dao.GenMetadata.Table()).Ctx(ctx).
		Fields(cols.Data).
		WhereNotNull(cols.Data).
		Scan(&rows); err != nil {
		return nil
	}

	models := make(map[string]string)
	ambiguous := make(map[string]bool)
	for _, r := range rows {
		if len(r.Data) == 0 {
			continue
		}
		if mid, slug, ok := ExtractGenerationModel(r.Data); ok {
			if existing, seen := models[mid]; seen && existing != slug {
				ambiguous[mid] = true
			} else {
				models[mid] = slug
			}
		}
	}
	for mid := range ambiguous {
		delete(models, mid)
	}
	return models
}

// ReadConversationTurns reads all step_type=15 generation turns from a conversation DB in read-only mode via GoFrame gdb.
func ReadConversationTurns(dbPath string) ([]Turn, error) {
	ctx := context.Background()
	convoID := strings.TrimSuffix(filepath.Base(dbPath), filepath.Ext(dbPath))

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		db, err := openReadOnlyGDB(dbPath)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(100*(1<<attempt)) * time.Millisecond)
			continue
		}

		turns, err := readTurnsFromGDB(ctx, db, convoID)
		_ = db.Close(ctx)
		if err == nil {
			return turns, nil
		}
		lastErr = err
		time.Sleep(time.Duration(100*(1<<attempt)) * time.Millisecond)
	}
	return nil, lastErr
}

func readTurnsFromGDB(ctx context.Context, db gdb.DB, convoID string) ([]Turn, error) {
	cols := dao.Steps.Columns()
	var rows []entity.Steps
	err := db.Model(dao.Steps.Table()).Ctx(ctx).
		Fields(cols.Idx, cols.Metadata).
		Where(cols.StepType, 15).
		OrderAsc(cols.Idx).
		Scan(&rows)
	if err != nil {
		return nil, err
	}

	slugs := readModelSlugs(ctx, db)
	var turns []Turn
	for _, r := range rows {
		t := ExtractStepTelemetry(r.Metadata)
		if t == nil {
			continue
		}
		t.StepIdx = r.Idx
		t.ConvoID = convoID
		if slug, ok := slugs[t.ModelID]; ok && slug != "" {
			t.ModelSlug = slug
		}
		ttft, lat := ExtractWireLatencyMs(r.Metadata)
		t.TTFTMs = ttft
		t.LatencyMs = lat
		turns = append(turns, *t)
	}
	return turns, nil
}

// ReadSingleConversationMetadata extracts trajectory_metadata_blob from a conversation DB via GoFrame gdb.
func ReadSingleConversationMetadata(dbPath string) ConversationMeta {
	ctx := context.Background()
	convoID := strings.TrimSuffix(filepath.Base(dbPath), filepath.Ext(dbPath))
	res := ConversationMeta{
		ConvoID:       convoID,
		DBPath:        dbPath,
		WorkspaceName: "Unknown Workspace",
		Workspace:     "Unknown Workspace",
		GitBranch:     "main",
		AgentName:     "default",
	}

	cols := dao.TrajectoryMetadataBlob.Columns()
	for attempt := 0; attempt < 3; attempt++ {
		db, err := openReadOnlyGDB(dbPath)
		if err != nil {
			time.Sleep(time.Duration(100*(1<<attempt)) * time.Millisecond)
			continue
		}
		var row *entity.TrajectoryMetadataBlob
		err = db.Model(dao.TrajectoryMetadataBlob.Table()).Ctx(ctx).
			Fields(cols.Data).
			Where(cols.Id, "main").
			Scan(&row)
		_ = db.Close(ctx)
		if err != nil {
			time.Sleep(time.Duration(100*(1<<attempt)) * time.Millisecond)
			continue
		}
		var blob []byte
		if row != nil {
			blob = row.Data
		}
		traj := ExtractTrajectoryMetadata(blob)
		wsPath, wsName := CleanWorkspacePath(traj.RawWorkspaceURI)
		res.WorkspacePath = wsPath
		res.WorkspaceName = wsName
		res.Workspace = wsName
		res.GitBranch = traj.GitBranch
		res.AgentName = traj.AgentName
		res.AgentDescription = traj.AgentDescription
		res.AgentConfigURI = traj.AgentConfigURI
		res.IsSubagent = traj.IsSubagent || traj.ParentConvoID != "" || traj.SubagentType != ""
		res.ParentConvoID = traj.ParentConvoID
		res.SubagentType = traj.SubagentType
		res.SubagentRole = traj.SubagentRole
		return res
	}
	return res
}

// DiscoverAllConversations scans all Antigravity data roots and returns deduplicated conversation metadata sorted by mtime desc.
func DiscoverAllConversations(primaryDir string, extraDirs []string) ([]ConversationMeta, error) {
	roots := AntigravityDataRoots(primaryDir, extraDirs)
	if len(roots) == 0 {
		return nil, fmt.Errorf("未找到 Antigravity 数据目录，请先打开并使用 Antigravity")
	}

	type dbEntry struct {
		path    string
		baseDir string
		mtime   int64
		size    int64
		name    string
	}

	var entries []dbEntry
	wsMappings := make(map[string]map[string]string)

	for _, root := range roots {
		convDir := filepath.Join(root, "conversations")
		matches, err := filepath.Glob(filepath.Join(convDir, "*.db"))
		if err != nil || len(matches) == 0 {
			continue
		}
		wsMappings[root] = GetWorkspaceMapping(root)
		for _, p := range matches {
			st, err := os.Stat(p)
			if err != nil || st.IsDir() {
				continue
			}
			entries = append(entries, dbEntry{
				path:    p,
				baseDir: root,
				mtime:   st.ModTime().UnixNano(),
				size:    st.Size(),
				name:    filepath.Base(p),
			})
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].mtime != entries[j].mtime {
			return entries[i].mtime > entries[j].mtime
		}
		return entries[i].name > entries[j].name
	})

	seen := make(map[string]struct{})
	var results []ConversationMeta
	for _, e := range entries {
		cid := strings.TrimSuffix(e.name, filepath.Ext(e.name))
		key := strings.ToLower(cid)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		meta := ReadSingleConversationMetadata(e.path)
		if meta.WorkspaceName == "" || meta.WorkspaceName == "Unknown Workspace" {
			if mapped := wsMappings[e.baseDir][cid]; mapped != "" {
				meta.WorkspaceName = mapped
				meta.Workspace = mapped
			}
		}
		meta.Title = GetConversationTitle(cid, e.baseDir)
		meta.LastModified = float64(e.mtime) / 1e9
		meta.SizeBytes = e.size
		results = append(results, meta)
	}
	return results, nil
}
