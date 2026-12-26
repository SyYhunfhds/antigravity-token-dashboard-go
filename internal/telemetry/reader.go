package telemetry

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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

type dbDriver string

const (
	driverSQLite dbDriver = "sqlite"
)

type dsnParam string

const (
	dsnScheme   dsnParam = "file"
	dsnReadOnly dsnParam = "mode=ro&_pragma=busy_timeout(5000)"
)

type dbLabel string

const (
	labelUnknownWS dbLabel = "Unknown Workspace"
	labelMainRow   dbLabel = "main"
	labelConvoPref dbLabel = "Conversation "
	labelConvoDir  dbLabel = "conversations"
	labelAnnotDir  dbLabel = "annotations"
	labelSumDB     dbLabel = "conversation_summaries.db"
	labelExtDB     dbLabel = ".db"
	labelExtPbtxt  dbLabel = ".pbtxt"
	labelCLISuf    dbLabel = "-cli"
	labelIDESuf    dbLabel = "-ide"
	labelDotGem    dbLabel = ".gemini"
	labelAGName    dbLabel = "antigravity"
)

type readerCap int

const (
	maxRetry      readerCap = 3
	maxUnescape   readerCap = 2
	maxTitleRunes readerCap = 80
	shortIDLen    readerCap = 8
	uriScanWin    readerCap = 300
	uriPrefixBack readerCap = 3
	minURISize    readerCap = 8
	stepTypeGen   readerCap = 15
	maxPoolWorker readerCap = 12
	initTurnsCap  readerCap = 64
	maxOpenConn   readerCap = 1
	maxIdleConn   readerCap = 0
)

type retryDelay time.Duration

const (
	baseRetryWait retryDelay = retryDelay(100 * time.Millisecond)
)

type sqlText string

const (
	sqlTrajBlob sqlText = "SELECT data FROM trajectory_metadata_blob WHERE id = ? LIMIT 1"
	sqlGenMeta  sqlText = "SELECT data FROM gen_metadata WHERE data IS NOT NULL"
	sqlStepsGen sqlText = "SELECT idx, metadata FROM steps WHERE step_type = ? ORDER BY idx ASC"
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

// LoadedConvo pairs conversation metadata with its parsed generation turns.
type LoadedConvo struct {
	Meta  ConversationMeta
	Turns []Turn
}

type summaryTitleCacheEntry struct {
	mtime int64
	size  int64
	data  map[string]string
}

type wsMapEntry struct {
	mtime int64
	size  int64
	data  map[string]string
}

type pbtxtEntry struct {
	mtime int64
	size  int64
	title string
}

type convoCacheEntry struct {
	mtime int64
	size  int64
	meta  ConversationMeta
	turns []Turn
}

var (
	summaryTitleCacheMu sync.Mutex
	summaryTitleCache   = make(map[string]summaryTitleCacheEntry)

	wsMapCacheMu sync.Mutex
	wsMapCache   = make(map[string]wsMapEntry)

	pbtxtCacheMu sync.Mutex
	pbtxtCache   = make(map[string]pbtxtEntry)

	convoCacheMu sync.Mutex
	convoCache   = make(map[string]convoCacheEntry)
)

// DefaultAntigravityDir returns ~/.gemini/antigravity.
func DefaultAntigravityDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, string(labelDotGem), string(labelAGName))
}

// AntigravityDataRoots returns existing desktop, CLI, IDE, and extra data roots.
func AntigravityDataRoots(primary string, extraDirs []string) []string {
	if primary == "" {
		primary = DefaultAntigravityDir()
	}
	var (
		parent     = filepath.Dir(primary)
		base       = filepath.Base(primary)
		candidates = []string{
			primary,
			filepath.Join(parent, base+string(labelCLISuf)),
			filepath.Join(parent, base+string(labelIDESuf)),
		}
		roots []string
		seen  = make(map[string]struct{})
	)
	candidates = append(candidates, extraDirs...)

	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		var (
			key = strings.ToLower(abs)
		)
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
	var (
		p = rawURI
	)
	if strings.HasPrefix(p, string(textFilePrefix)) {
		p = p[len(textFilePrefix):]
	}
	for i := 0; i < int(maxUnescape); i++ {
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
	var (
		name = p
	)
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		name = p[idx+1:]
	}
	if name == "" || reDriveOnly.MatchString(name) {
		name = string(labelUnknownWS)
	}
	return p, name
}

func sqliteReadOnlyDSN(dbPath string) string {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		abs = dbPath
	}
	var (
		slashed = filepath.ToSlash(abs)
	)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	var (
		u = url.URL{
			Scheme:   string(dsnScheme),
			Path:     slashed,
			RawQuery: string(dsnReadOnly),
		}
	)
	return u.String()
}

func openReadOnlyGDB(dbPath string) (gdb.DB, error) {
	return gdb.New(gdb.ConfigNode{
		Type: string(driverSQLite),
		Name: sqliteReadOnlyDSN(dbPath),
	})
}

func getConversationSummariesTitles(baseDir string) map[string]string {
	var (
		csDB = filepath.Join(baseDir, string(labelSumDB))
	)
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

	var (
		ctx = context.Background()
	)
	db, err := openReadOnlyGDB(abs)
	if err != nil {
		return nil
	}
	defer func() { _ = db.Close(ctx) }()

	var (
		cols = dao.ConversationSummaries.Columns()
		rows []entity.ConversationSummaries
	)
	err = db.Model(dao.ConversationSummaries.Table()).Ctx(ctx).
		Fields(cols.ConversationId, cols.Title, cols.Preview).
		Scan(&rows)
	if err != nil {
		return nil
	}

	var (
		titles = make(map[string]string, len(rows))
	)
	for _, r := range rows {
		if r.ConversationId == "" {
			continue
		}
		var (
			cleanTitle = strings.TrimSpace(r.Title)
		)
		if cleanTitle != "" {
			titles[r.ConversationId] = cleanTitle
		} else if r.Preview != "" {
			for _, ln := range strings.Split(r.Preview, "\n") {
				ln = strings.TrimSpace(ln)
				if ln != "" {
					var (
						runes = []rune(ln)
					)
					if len(runes) > int(maxTitleRunes) {
						ln = strings.TrimSpace(string(runes[:maxTitleRunes]))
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

func readPbtxtTitle(pbtxt string) string {
	st, err := os.Stat(pbtxt)
	if err != nil {
		return ""
	}
	var (
		mtime = st.ModTime().UnixNano()
		size  = st.Size()
	)
	pbtxtCacheMu.Lock()
	if cached, ok := pbtxtCache[pbtxt]; ok && cached.mtime == mtime && cached.size == size {
		pbtxtCacheMu.Unlock()
		return cached.title
	}
	pbtxtCacheMu.Unlock()

	data, err := os.ReadFile(pbtxt)
	if err != nil {
		return ""
	}
	var (
		title string
	)
	if m := rePbtxtTitle.FindSubmatch(data); m != nil {
		title = strings.TrimSpace(string(m[1]))
	}

	pbtxtCacheMu.Lock()
	pbtxtCache[pbtxt] = pbtxtEntry{
		mtime: mtime,
		size:  size,
		title: title,
	}
	pbtxtCacheMu.Unlock()
	return title
}

// GetConversationTitle reads a human-readable title from annotations or conversation_summaries.db.
func GetConversationTitle(convoID, baseDir string) string {
	var (
		pbtxt = filepath.Join(baseDir, string(labelAnnotDir), convoID+string(labelExtPbtxt))
	)
	if t := readPbtxtTitle(pbtxt); t != "" {
		return t
	}
	if titles := getConversationSummariesTitles(baseDir); titles != nil {
		if t := titles[convoID]; t != "" {
			return t
		}
	}
	var (
		short = convoID
	)
	if len(short) > int(shortIDLen) {
		short = short[:shortIDLen]
	}
	return string(labelConvoPref) + short
}

func extractSummaryWorkspaceURI(chunk []byte) string {
	var (
		loc = reSummaryFileURI.FindIndex(chunk)
	)
	if loc == nil {
		return ""
	}
	var (
		uri         = chunk[loc[0]:loc[1]]
		prefixStart = loc[0] - int(uriPrefixBack)
	)
	if prefixStart < 0 {
		prefixStart = 0
	}
	if m := reWireWorkspaceURI.FindSubmatch(chunk[prefixStart:loc[0]]); m != nil {
		var (
			rawLen = m[1]
			size   = int(rawLen[len(rawLen)-1])
		)
		if len(rawLen) == 2 {
			size = (size << shiftStep) | int(rawLen[0]&byte(maskPayload))
		}
		if size >= int(minURISize) && size < len(uri) {
			if utf8.Valid(uri[:size]) {
				return string(uri[:size])
			}
		}
	}
	return string(uri)
}

func readSummaryFileMap(fullPath string) map[string]string {
	st, err := os.Stat(fullPath)
	if err != nil {
		return nil
	}
	var (
		mtime = st.ModTime().UnixNano()
		size  = st.Size()
	)
	wsMapCacheMu.Lock()
	if cached, ok := wsMapCache[fullPath]; ok && cached.mtime == mtime && cached.size == size {
		wsMapCacheMu.Unlock()
		return cached.data
	}
	wsMapCacheMu.Unlock()

	content, err := os.ReadFile(fullPath)
	if err != nil {
		return nil
	}
	var (
		parsed  = make(map[string]string)
		matches = reUUID.FindAllIndex(content, -1)
	)
	for _, loc := range matches {
		var (
			cid = string(content[loc[0]:loc[1]])
			end = loc[1] + int(uriScanWin)
		)
		if end > len(content) {
			end = len(content)
		}
		var (
			uri = extractSummaryWorkspaceURI(content[loc[1]:end])
		)
		if uri != "" {
			_, ws := CleanWorkspacePath(uri)
			if ws != string(labelUnknownWS) {
				if _, exists := parsed[cid]; !exists {
					parsed[cid] = ws
				}
			}
		}
	}

	wsMapCacheMu.Lock()
	wsMapCache[fullPath] = wsMapEntry{
		mtime: mtime,
		size:  size,
		data:  parsed,
	}
	wsMapCacheMu.Unlock()
	return parsed
}

// GetWorkspaceMapping reads workspace names from summary protobufs in baseDir with mtime/size caching.
func GetWorkspaceMapping(baseDir string) map[string]string {
	var (
		mapping = make(map[string]string)
	)
	for _, fn := range summaryFilenames {
		var (
			part = readSummaryFileMap(filepath.Join(baseDir, fn))
		)
		for cid, ws := range part {
			if _, exists := mapping[cid]; !exists {
				mapping[cid] = ws
			}
		}
	}
	return mapping
}

func streamModelSlugs(ctx context.Context, sqlDB *sql.DB) map[string]string {
	rows, err := sqlDB.QueryContext(ctx, string(sqlGenMeta))
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()

	var (
		models    = make(map[string]string)
		ambiguous = make(map[string]bool)
		blob      []byte
	)
	for rows.Next() {
		blob = blob[:0]
		if err := rows.Scan(&blob); err != nil || len(blob) == 0 {
			continue
		}
		if mid, slug, ok := ExtractGenerationModel(blob); ok {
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

func readTrajMetaSQL(ctx context.Context, sqlDB *sql.DB, convoID, dbPath string) ConversationMeta {
	var (
		res = ConversationMeta{
			ConvoID:       convoID,
			DBPath:        dbPath,
			WorkspaceName: string(labelUnknownWS),
			Workspace:     string(labelUnknownWS),
			GitBranch:     string(textMainBranch),
			AgentName:     string(textDefAgent),
		}
		blob []byte
	)
	if err := sqlDB.QueryRowContext(ctx, string(sqlTrajBlob), string(labelMainRow)).Scan(&blob); err != nil {
		return res
	}
	var (
		traj = ExtractTrajectoryMetadata(blob)
	)
	wsPath, wsName := CleanWorkspacePath(traj.RawWorkspaceURI)
	{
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
	}
	return res
}

func streamStepsSQL(ctx context.Context, sqlDB *sql.DB, convoID string) ([]Turn, error) {
	var (
		slugs = streamModelSlugs(ctx, sqlDB)
	)
	rows, err := sqlDB.QueryContext(ctx, string(sqlStepsGen), int(stepTypeGen))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var (
		turns    = make([]Turn, 0, int(initTurnsCap))
		idx      int
		metaBlob []byte
	)
	for rows.Next() {
		metaBlob = metaBlob[:0]
		if err := rows.Scan(&idx, &metaBlob); err != nil {
			return nil, err
		}
		t, ok := ExtractStepValue(metaBlob)
		if !ok {
			continue
		}
		{
			t.StepIdx = idx
			t.ConvoID = convoID
		}
		if slug, ok := slugs[t.ModelID]; ok && slug != "" {
			t.ModelSlug = slug
		}
		turns = append(turns, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return turns, nil
}

// readConvoOnce opens a conversation SQLite DB once and streams metadata + generation turns.
func readConvoOnce(dbPath string) (ConversationMeta, []Turn, error) {
	var (
		ctx     = context.Background()
		convoID = strings.TrimSuffix(filepath.Base(dbPath), filepath.Ext(dbPath))
		dsn     = sqliteReadOnlyDSN(dbPath)
		lastErr error
	)
	for attempt := 0; attempt < int(maxRetry); attempt++ {
		sqlDB, err := sql.Open(string(driverSQLite), dsn)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(baseRetryWait) * time.Duration(1<<attempt))
			continue
		}
		{
			sqlDB.SetMaxOpenConns(int(maxOpenConn))
			sqlDB.SetMaxIdleConns(int(maxIdleConn))
		}
		var (
			meta = readTrajMetaSQL(ctx, sqlDB, convoID, dbPath)
		)
		turns, readErr := streamStepsSQL(ctx, sqlDB, convoID)
		_ = sqlDB.Close()
		if readErr == nil {
			return meta, turns, nil
		}
		lastErr = readErr
		time.Sleep(time.Duration(baseRetryWait) * time.Duration(1<<attempt))
	}
	return ConversationMeta{ConvoID: convoID, DBPath: dbPath}, nil, lastErr
}

// ReadConversationTurns reads all step_type=15 generation turns from a conversation DB in read-only mode via GoFrame gdb.
func ReadConversationTurns(dbPath string) ([]Turn, error) {
	_, turns, err := readConvoOnce(dbPath)
	return turns, err
}

// ReadSingleConversationMetadata extracts trajectory_metadata_blob from a conversation DB via GoFrame gdb.
func ReadSingleConversationMetadata(dbPath string) ConversationMeta {
	meta, _, _ := readConvoOnce(dbPath)
	return meta
}

type dbFileEntry struct {
	path    string
	absPath string
	baseDir string
	convoID string
	mtime   int64
	size    int64
	name    string
}

func scanDBFiles(roots []string) []dbFileEntry {
	var (
		entries []dbFileEntry
	)
	for _, root := range roots {
		var (
			convDir = filepath.Join(root, string(labelConvoDir))
		)
		dirEntries, err := os.ReadDir(convDir)
		if err != nil || len(dirEntries) == 0 {
			continue
		}
		for _, de := range dirEntries {
			if de.IsDir() {
				continue
			}
			var (
				name = de.Name()
			)
			if !strings.HasSuffix(strings.ToLower(name), string(labelExtDB)) {
				continue
			}
			st, err := de.Info()
			if err != nil || st.IsDir() {
				continue
			}
			var (
				p   = filepath.Join(convDir, name)
				cid = strings.TrimSuffix(name, filepath.Ext(name))
			)
			entries = append(entries, dbFileEntry{
				path:    p,
				absPath: p,
				baseDir: root,
				convoID: cid,
				mtime:   st.ModTime().UnixNano(),
				size:    st.Size(),
				name:    name,
			})
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].mtime != entries[j].mtime {
			return entries[i].mtime > entries[j].mtime
		}
		return entries[i].name > entries[j].name
	})

	var (
		seen   = make(map[string]struct{}, len(entries))
		unique = make([]dbFileEntry, 0, len(entries))
	)
	for _, e := range entries {
		var (
			key = strings.ToLower(e.convoID)
		)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, e)
	}
	return unique
}

func scanAnnotSet(baseDir string) map[string]struct{} {
	dirEntries, err := os.ReadDir(filepath.Join(baseDir, string(labelAnnotDir)))
	if err != nil || len(dirEntries) == 0 {
		return nil
	}
	var (
		set = make(map[string]struct{}, len(dirEntries))
	)
	for _, de := range dirEntries {
		if de.IsDir() {
			continue
		}
		var (
			name = de.Name()
		)
		if strings.HasSuffix(name, string(labelExtPbtxt)) {
			set[strings.TrimSuffix(name, string(labelExtPbtxt))] = struct{}{}
		}
	}
	return set
}

func resolveTitle(convoID, baseDir string, annotSet map[string]struct{}, summaryTitles map[string]string) string {
	if annotSet != nil {
		if _, ok := annotSet[convoID]; ok {
			var (
				pbtxt = filepath.Join(baseDir, string(labelAnnotDir), convoID+string(labelExtPbtxt))
			)
			if t := readPbtxtTitle(pbtxt); t != "" {
				return t
			}
		}
	}
	if summaryTitles != nil {
		if t := summaryTitles[convoID]; t != "" {
			return t
		}
	}
	var (
		short = convoID
	)
	if len(short) > int(shortIDLen) {
		short = short[:shortIDLen]
	}
	return string(labelConvoPref) + short
}

// LoadAllConversations discovers and loads all local conversations using (path, mtime, size) caching
// and a bounded parallel worker pool for cache misses. Returns loaded items and count of freshly parsed DBs.
func LoadAllConversations(primaryDir string, extraDirs []string) ([]LoadedConvo, int, error) {
	var (
		roots = AntigravityDataRoots(primaryDir, extraDirs)
	)
	if len(roots) == 0 {
		return nil, 0, fmt.Errorf("未找到 Antigravity 数据目录，请先打开并使用 Antigravity")
	}

	var (
		entries       = scanDBFiles(roots)
		wsMappings    = make(map[string]map[string]string, len(roots))
		summaryTitles = make(map[string]map[string]string, len(roots))
		annotSets     = make(map[string]map[string]struct{}, len(roots))
		activeKeys    = make(map[string]struct{}, len(entries))
		results       = make([]LoadedConvo, len(entries))
		missIdx       []int
	)
	for _, root := range roots {
		{
			wsMappings[root] = GetWorkspaceMapping(root)
			summaryTitles[root] = getConversationSummariesTitles(root)
			annotSets[root] = scanAnnotSet(root)
		}
	}

	convoCacheMu.Lock()
	for i, e := range entries {
		activeKeys[e.absPath] = struct{}{}
		if cached, ok := convoCache[e.absPath]; ok && cached.mtime == e.mtime && cached.size == e.size {
			results[i] = LoadedConvo{
				Meta:  cached.meta,
				Turns: cached.turns,
			}
		} else {
			missIdx = append(missIdx, i)
		}
	}
	for k := range convoCache {
		if _, alive := activeKeys[k]; !alive {
			delete(convoCache, k)
		}
	}
	convoCacheMu.Unlock()

	if len(missIdx) > 0 {
		var (
			workers = runtime.NumCPU()
		)
		if workers > int(maxPoolWorker) {
			workers = int(maxPoolWorker)
		}
		if workers > len(missIdx) {
			workers = len(missIdx)
		}
		if workers < 1 {
			workers = 1
		}

		var (
			jobs    = make(chan int, len(missIdx))
			wg      sync.WaitGroup
			parsedM sync.Mutex
			updates = make(map[string]convoCacheEntry, len(missIdx))
		)
		for _, idx := range missIdx {
			jobs <- idx
		}
		close(jobs)

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					var (
						e = entries[idx]
					)
					meta, turns, err := readConvoOnce(e.path)
					if err != nil {
						continue
					}
					results[idx] = LoadedConvo{
						Meta:  meta,
						Turns: turns,
					}
					parsedM.Lock()
					updates[e.absPath] = convoCacheEntry{
						mtime: e.mtime,
						size:  e.size,
						meta:  meta,
						turns: turns,
					}
					parsedM.Unlock()
				}
			}()
		}
		wg.Wait()

		convoCacheMu.Lock()
		for k, v := range updates {
			convoCache[k] = v
		}
		convoCacheMu.Unlock()
	}

	var (
		out = make([]LoadedConvo, 0, len(results))
	)
	for i, e := range entries {
		var (
			item = results[i]
		)
		if item.Meta.ConvoID == "" {
			continue
		}
		if item.Meta.WorkspaceName == "" || item.Meta.WorkspaceName == string(labelUnknownWS) {
			if mapped := wsMappings[e.baseDir][e.convoID]; mapped != "" {
				item.Meta.WorkspaceName = mapped
				item.Meta.Workspace = mapped
			}
		}
		{
			item.Meta.Title = resolveTitle(e.convoID, e.baseDir, annotSets[e.baseDir], summaryTitles[e.baseDir])
			item.Meta.LastModified = float64(e.mtime) / float64(nsPerSec)
			item.Meta.SizeBytes = e.size
		}
		out = append(out, item)
	}
	return out, len(missIdx), nil
}

// DiscoverAllConversations scans all Antigravity data roots and returns deduplicated conversation metadata sorted by mtime desc.
func DiscoverAllConversations(primaryDir string, extraDirs []string) ([]ConversationMeta, error) {
	loaded, _, err := LoadAllConversations(primaryDir, extraDirs)
	if err != nil {
		return nil, err
	}
	var (
		out = make([]ConversationMeta, 0, len(loaded))
	)
	for _, item := range loaded {
		out = append(out, item.Meta)
	}
	return out, nil
}
