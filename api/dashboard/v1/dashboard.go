package v1

import (
	"encoding/json"

	"antigravity-token-dashboard-go/internal/config"
	"github.com/gogf/gf/v2/frame/g"
)

type SyncGetReq struct {
	g.Meta `path:"/sync" method:"get" tags:"Dashboard" summary:"Get telemetry sync status"`
}

type SyncGetRes struct {
	Syncing   bool `json:"syncing"`
	Uploading bool `json:"uploading"`
	Queued    bool `json:"queued"`
	Revision  int  `json:"revision"`
}

type SyncPostReq struct {
	g.Meta `path:"/sync" method:"post" tags:"Dashboard" summary:"Trigger telemetry sync"`
	Auto   string `in:"query" json:"auto"`
}

type SyncPostRes struct {
	Syncing   bool `json:"syncing"`
	Uploading bool `json:"uploading"`
	Queued    bool `json:"queued"`
	Revision  int  `json:"revision"`
}

type ThemePostReq struct {
	g.Meta `path:"/theme" method:"post" tags:"Dashboard" summary:"Persist local dashboard theme"`
	Theme  string `json:"theme"`
}

type ThemePostRes struct{}

type AutostartGetReq struct {
	g.Meta `path:"/autostart" method:"get" tags:"Dashboard" summary:"Get autostart status"`
}

type AutostartGetRes struct {
	Available bool   `json:"available"`
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Error     string `json:"error,omitempty"`
}

type AutostartPostReq struct {
	g.Meta  `path:"/autostart" method:"post" tags:"Dashboard" summary:"Toggle autostart"`
	Enabled *bool `json:"enabled"`
}

type AutostartPostRes struct {
	Available bool   `json:"available"`
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Error     string `json:"error,omitempty"`
}

type UpdateGetReq struct {
	g.Meta `path:"/update" method:"get" tags:"Dashboard" summary:"Get dashboard update status"`
}

type UpdateGetRes struct {
	CurrentVersion      string `json:"current_version"`
	LatestVersion       string `json:"latest_version"`
	HasUpdate           bool   `json:"has_update"`
	IsDev               bool   `json:"is_dev"`
	CanSelfUpdate       bool   `json:"can_self_update"`
	BakedPrivateWarning bool   `json:"baked_private_warning"`
	ReleaseURL          string `json:"release_url"`
	ReleaseNotes        string `json:"release_notes"`
	PublishedAt         string `json:"published_at"`
	AssetName           string `json:"asset_name"`
	AssetSize           int64  `json:"asset_size"`
	State               string `json:"state"`
	Progress            int    `json:"progress"`
	Error               string `json:"error"`
	CheckedAt           string `json:"checked_at"`
	UpdateEnabled       bool   `json:"update_enabled"`
	UpdateRepo          string `json:"update_repo"`
}

type UpdatePostReq struct {
	g.Meta `path:"/update" method:"post" tags:"Dashboard" summary:"Check or apply GitHub Releases update"`
	Action string `json:"action"`
}

type UpdatePostRes struct {
	CurrentVersion      string `json:"current_version"`
	LatestVersion       string `json:"latest_version"`
	HasUpdate           bool   `json:"has_update"`
	IsDev               bool   `json:"is_dev"`
	CanSelfUpdate       bool   `json:"can_self_update"`
	BakedPrivateWarning bool   `json:"baked_private_warning"`
	ReleaseURL          string `json:"release_url"`
	ReleaseNotes        string `json:"release_notes"`
	PublishedAt         string `json:"published_at"`
	AssetName           string `json:"asset_name"`
	AssetSize           int64  `json:"asset_size"`
	State               string `json:"state"`
	Progress            int    `json:"progress"`
	Error               string `json:"error"`
	CheckedAt           string `json:"checked_at"`
	UpdateEnabled       bool   `json:"update_enabled"`
	UpdateRepo          string `json:"update_repo"`
}

type GroupItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type TeamUsageGetReq struct {
	g.Meta   `path:"/team-usage" method:"get" tags:"Dashboard" summary:"Get team usage view"`
	Revision string `in:"query" p:"revision" json:"revision"`
	Group    string `in:"query" p:"group" json:"group"`
	Force    string `in:"query" p:"force" json:"force"`
	Local    string `in:"query" p:"local" json:"local"`
}

type TeamUsageGetRes struct {
	Member       string             `json:"member"`
	Nickname     string             `json:"nickname"`
	Color        *string            `json:"color"`
	Group        string             `json:"group"`
	OwnGroup     string             `json:"own_group"`
	IsPeeking    bool               `json:"is_peeking"`
	Groups       []GroupItem        `json:"groups"`
	Status       string             `json:"status"`
	LastSync     *int64             `json:"lastSync"`
	Revision     *string            `json:"revision"`
	Members      *[]json.RawMessage `json:"members,omitempty"`
	Rows         *[]json.RawMessage `json:"rows,omitempty"`
	Hourly       *[]json.RawMessage `json:"hourly,omitempty"`
	CycleSplits  *[]json.RawMessage `json:"cycle_splits,omitempty"`
	MemberColors *map[string]string `json:"member_colors,omitempty"`
	AccountQuota *json.RawMessage   `json:"account_quota,omitempty"`
}

type TeamUsagePostReq struct {
	g.Meta   `path:"/team-usage" method:"post" tags:"Dashboard" summary:"Update team group or member profile"`
	Group    *string `json:"group,omitempty"`
	Nickname *string `json:"nickname,omitempty"`
	Color    *string `json:"color,omitempty"`
}

// TeamUsagePostRes is a flexible JSON response (either TeamUsageGetRes when switching group, or nickname+color on rename).
type TeamUsagePostRes map[string]any

type StopPostReq struct {
	g.Meta `path:"/stop" method:"post" tags:"Dashboard" summary:"Stop the dashboard background process"`
}

type StopPostRes struct{}

type SettingsGetReq struct {
	g.Meta `path:"/settings" method:"get" tags:"Dashboard" summary:"Get dashboard YAML settings and defaults"`
}

type SettingsGetRes struct {
	ConfigPath      string                   `json:"config_path"`
	ConfigExists    bool                     `json:"config_exists"`
	RestartRequired bool                     `json:"restart_required"`
	Settings        config.DashboardSettings `json:"settings"`
	Defaults        config.DashboardSettings `json:"defaults"`
}

type SettingsPostReq struct {
	g.Meta    `path:"/settings" method:"post" tags:"Dashboard" summary:"Save dashboard YAML settings and hot-reload"`
	Server    config.ServerSettings    `json:"server"`
	Logger    config.LoggerSettings    `json:"logger"`
	Telemetry config.TelemetrySettings `json:"telemetry"`
	Update    *config.UpdateSettings   `json:"update,omitempty"`
}

type SettingsPostRes struct {
	ConfigPath      string                   `json:"config_path"`
	ConfigExists    bool                     `json:"config_exists"`
	RestartRequired bool                     `json:"restart_required"`
	Reloaded        []string                 `json:"reloaded"`
	Settings        config.DashboardSettings `json:"settings"`
	Defaults        config.DashboardSettings `json:"defaults"`
}

type TeamBundleGetReq struct {
	g.Meta `path:"/team-bundle" method:"get" tags:"Dashboard" summary:"Export portable agteam:// connection bundle"`
}

type TeamBundleGetRes struct {
	URI   string `json:"uri"`
	URL   string `json:"url"`
	HasCA bool   `json:"has_ca"`
	Group string `json:"group"`
}

type TeamBundleImportReq struct {
	g.Meta     `path:"/team-bundle/import" method:"post" tags:"Dashboard" summary:"Import portable agteam:// connection bundle"`
	URI        string `json:"uri"`
	ApplyGroup bool   `json:"apply_group"`
}

type TeamBundleImportRes struct {
	URL              string         `json:"url"`
	HasCA            bool           `json:"has_ca"`
	CAFile           string         `json:"ca_file"`
	Group            string         `json:"group"`
	GroupApplied     bool           `json:"group_applied"`
	SettingsResponse SettingsGetRes `json:"settings_response"`
}
