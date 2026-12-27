package team

import (
	"encoding/json"
	"net/url"
	"sort"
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
	PathUsage WirePath = "/v1/usage"
	SepQuery  WirePath = "?"
)

type TupleIdx int

const (
	IdxMember TupleIdx = 0
	IdxHour   TupleIdx = 1
	IdxModel  TupleIdx = 2
	MinTuple  TupleIdx = 3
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
	Delta        bool              `json:"delta"`
	OldestHour   int64             `json:"oldest_hour"`
	Group        string            `json:"group"`
	Members      []json.RawMessage `json:"members"`
	Rows         []json.RawMessage `json:"rows"`
	Hourly       []json.RawMessage `json:"hourly"`
	CycleSplits  []json.RawMessage `json:"cycle_splits"`
	MemberColors map[string]string `json:"member_colors"`
	Groups       []wireGroup       `json:"groups"`
	AccountQuota json.RawMessage   `json:"account_quota"`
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
