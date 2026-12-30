package team

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type CursorMode string

const (
	ModeFull  CursorMode = "full"
	ModeDelta CursorMode = "delta"
)

type QueryKey string

const (
	KeyGroup  QueryKey = "group"
	KeyCursor QueryKey = "cursor"
)

type WirePath string

const (
	PathUsage  WirePath = "/v1/usage"
	PathGroups WirePath = "/v1/groups"
	SepQuery   WirePath = "?"
)

type TupleIdx int

const (
	IdxMember    TupleIdx = 0
	IdxHour      TupleIdx = 1
	IdxModel     TupleIdx = 2
	IdxTokens    TupleIdx = 3
	MinTuple     TupleIdx = 3
	RowCols      TupleIdx = 4
	HourlyCols   TupleIdx = 9
	MaxVerDigits TupleIdx = 10
)

type ETagToken string

const (
	ETagQuote ETagToken = "\""
	ETagDash  ETagToken = "-"
)

type NullToken string

const (
	NullLiteral NullToken = "null"
)

type snapData struct {
	Members      []json.RawMessage
	Rows         []json.RawMessage
	Hourly       []json.RawMessage
	CycleSplits  []json.RawMessage
	MemberColors map[string]string
	AccountQuota json.RawMessage
}

type wireGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wireSnap struct {
	Delta         bool              `json:"delta"`
	OldestHour    int64             `json:"oldest_hour"`
	HistoryBefore *int64            `json:"history_before"`
	Group         string            `json:"group"`
	Members       []json.RawMessage `json:"members"`
	Rows          []json.RawMessage `json:"rows"`
	Hourly        []json.RawMessage `json:"hourly"`
	CycleSplits   []json.RawMessage `json:"cycle_splits"`
	MemberColors  map[string]string `json:"member_colors"`
	Groups        []wireGroup       `json:"groups"`
	AccountQuota  json.RawMessage   `json:"account_quota"`
}

type tupleKey struct {
	Member string
	Hour   int64
	Model  string
}

type tupleItem struct {
	Key tupleKey
	Raw json.RawMessage
}

func emptySnap() snapData {
	return snapData{
		Members:      make([]json.RawMessage, 0),
		Rows:         make([]json.RawMessage, 0),
		Hourly:       make([]json.RawMessage, 0),
		CycleSplits:  make([]json.RawMessage, 0),
		MemberColors: make(map[string]string),
	}
}

func buildUsageURL(baseURL string, groupID string, cursor string) string {
	var (
		q = url.Values{}
	)
	if groupID != "" && groupID != DefaultGroupID {
		q.Set(string(KeyGroup), groupID)
	}
	if cursor != "" {
		q.Set(string(KeyCursor), cursor)
	}
	var (
		encoded = q.Encode()
	)
	if encoded == "" {
		return baseURL + string(PathUsage)
	}
	return baseURL + string(PathUsage) + string(SepQuery) + encoded
}

func isDeltaResp(modeHeader string, snap wireSnap, hasBase bool) bool {
	if !hasBase {
		return false
	}
	var (
		mode = CursorMode(strings.TrimSpace(modeHeader))
	)
	if mode == ModeFull {
		return false
	}
	return mode == ModeDelta || snap.Delta
}

func applySnap(base snapData, snap wireSnap, delta bool) snapData {
	var (
		out = emptySnap()
	)
	if snap.Members != nil {
		out.Members = snap.Members
	}
	if snap.CycleSplits != nil {
		out.CycleSplits = snap.CycleSplits
	}
	if snap.MemberColors != nil {
		out.MemberColors = copyColors(snap.MemberColors)
	}
	if len(snap.AccountQuota) > 0 && NullToken(strings.TrimSpace(string(snap.AccountQuota))) != NullLiteral {
		out.AccountQuota = snap.AccountQuota
	} else if delta && len(base.AccountQuota) > 0 {
		out.AccountQuota = base.AccountQuota
	}
	if delta {
		{
			out.Rows = mergeTuples(base.Rows, snap.Rows, snap.OldestHour)
			out.Hourly = mergeTuples(base.Hourly, snap.Hourly, snap.OldestHour)
		}
		return out
	}
	if snap.Rows != nil {
		out.Rows = snap.Rows
	}
	if snap.Hourly != nil {
		out.Hourly = snap.Hourly
	}
	return out
}

func parseTupleKey(raw json.RawMessage) (tupleKey, bool) {
	var (
		cols []json.RawMessage
	)
	if err := json.Unmarshal(raw, &cols); err != nil || len(cols) < int(MinTuple) {
		return tupleKey{}, false
	}
	var (
		key tupleKey
	)
	if err := json.Unmarshal(cols[IdxMember], &key.Member); err != nil {
		return tupleKey{}, false
	}
	if err := json.Unmarshal(cols[IdxHour], &key.Hour); err != nil {
		return tupleKey{}, false
	}
	if err := json.Unmarshal(cols[IdxModel], &key.Model); err != nil {
		return tupleKey{}, false
	}
	return key, true
}

func mergeTuples(base []json.RawMessage, incoming []json.RawMessage, oldest int64) []json.RawMessage {
	var (
		idx = make(map[tupleKey]json.RawMessage, len(base)+len(incoming))
	)
	for _, raw := range base {
		var (
			key, ok = parseTupleKey(raw)
		)
		if !ok {
			continue
		}
		if oldest > 0 && key.Hour < oldest {
			continue
		}
		idx[key] = raw
	}
	for _, raw := range incoming {
		var (
			key, ok = parseTupleKey(raw)
		)
		if !ok {
			continue
		}
		if oldest > 0 && key.Hour < oldest {
			continue
		}
		idx[key] = raw
	}
	var (
		items = make([]tupleItem, 0, len(idx))
	)
	for k, raw := range idx {
		items = append(items, tupleItem{Key: k, Raw: raw})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Key.Hour != items[j].Key.Hour {
			return items[i].Key.Hour > items[j].Key.Hour
		}
		if items[i].Key.Member != items[j].Key.Member {
			return items[i].Key.Member < items[j].Key.Member
		}
		return items[i].Key.Model < items[j].Key.Model
	})
	var (
		out = make([]json.RawMessage, 0, len(items))
	)
	for _, item := range items {
		out = append(out, item.Raw)
	}
	return out
}

type GroupField string

const (
	FieldID   GroupField = "id"
	FieldName GroupField = "name"
)

func parseWireGroups(src []wireGroup) []map[string]string {
	if len(src) == 0 {
		return nil
	}
	var (
		out = make([]map[string]string, 0, len(src))
	)
	for _, item := range src {
		if ValidGroupID(item.ID) && item.Name != "" {
			out = append(out, map[string]string{
				string(FieldID):   item.ID,
				string(FieldName): item.Name,
			})
		}
	}
	return out
}

func hourBounds(now int64) (int64, int64) {
	var (
		newest = (now / HourSeconds) * HourSeconds
		oldest = newest - (RetentionHours-1)*HourSeconds
	)
	return oldest, newest
}

func parseGen(etag string) string {
	var (
		trimmed = strings.Trim(strings.TrimSpace(etag), string(ETagQuote))
	)
	if trimmed == "" {
		return ""
	}
	if idx := strings.Index(trimmed, string(ETagDash)); idx >= 0 {
		return trimmed[:idx]
	}
	return trimmed
}

func parseIntHeader(raw string) (int, bool) {
	var (
		s = strings.TrimSpace(raw)
	)
	if s == "" || len(s) > int(MaxVerDigits) {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return v, true
}

func encodeCompactNoEscape(v any) ([]byte, error) {
	var (
		buf bytes.Buffer
		enc = json.NewEncoder(&buf)
	)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

func decodeRowValue(raw json.RawMessage) ([]any, int64, bool) {
	var (
		dec  = json.NewDecoder(bytes.NewReader(raw))
		cols []any
	)
	dec.UseNumber()
	if err := dec.Decode(&cols); err != nil || len(cols) < int(RowCols) {
		return nil, 0, false
	}
	num, ok := cols[IdxHour].(json.Number)
	if !ok {
		return nil, 0, false
	}
	hr, err := num.Int64()
	if err != nil {
		return nil, 0, false
	}
	return cols, hr, true
}

// calcUsageHistory computes the exact Python-compatible SHA-256 history digest over closed hours:
// oldest, newest = hour_bounds(now)
// history = [row for row in hourly if oldest <= row[1] < newest]
// digest = sha256(json_bytes([newest, history])).hexdigest()
func calcUsageHistory(hourly []json.RawMessage, now int64) (int64, []json.RawMessage, string) {
	var (
		oldest, newest = hourBounds(now)
		histRaw        = make([]json.RawMessage, 0, len(hourly))
		histVal        = make([][]any, 0, len(hourly))
	)
	for _, raw := range hourly {
		cols, hr, ok := decodeRowValue(raw)
		if !ok {
			continue
		}
		if hr >= oldest && hr < newest {
			histRaw = append(histRaw, raw)
			histVal = append(histVal, cols)
		}
	}
	var (
		payload = [2]any{newest, histVal}
	)
	encoded, err := encodeCompactNoEscape(payload)
	if err != nil {
		return newest, histRaw, ""
	}
	var (
		sum = sha256.Sum256(encoded)
	)
	return newest, histRaw, hex.EncodeToString(sum[:])
}

func validNewestHourly(hourly []json.RawMessage, newest int64) bool {
	for _, raw := range hourly {
		cols, hr, ok := decodeRowValue(raw)
		if !ok || len(cols) != int(HourlyCols) || hr != newest {
			return false
		}
	}
	return true
}

func deriveRowsFromHourly(hourly []json.RawMessage) []json.RawMessage {
	var (
		out = make([]json.RawMessage, 0, len(hourly))
	)
	for _, raw := range hourly {
		var (
			cols []json.RawMessage
		)
		if err := json.Unmarshal(raw, &cols); err != nil || len(cols) < int(RowCols) {
			continue
		}
		rowBytes, err := encodeCompactNoEscape(cols[:RowCols])
		if err != nil {
			continue
		}
		out = append(out, json.RawMessage(rowBytes))
	}
	return out
}
