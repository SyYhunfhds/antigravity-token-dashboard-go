package v1

import (
	"antigravity-token-dashboard-go/internal/config"
	"github.com/gogf/gf/v2/frame/g"
)

type SyncGetReq struct {
	g.Meta `path:"/sync" method:"get" tags:"Dashboard" summary:"Get telemetry sync status"`
}

type SyncGetRes struct {
	Syncing  bool `json:"syncing"`
	Queued   bool `json:"queued"`
	Revision int  `json:"revision"`
}

type SyncPostReq struct {
	g.Meta `path:"/sync" method:"post" tags:"Dashboard" summary:"Trigger telemetry sync"`
	Auto   string `in:"query" json:"auto"`
}

type SyncPostRes struct {
	Syncing  bool `json:"syncing"`
	Queued   bool `json:"queued"`
	Revision int  `json:"revision"`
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
	Available bool   `json:"available"`
	Current   int    `json:"current"`
	Instance  string `json:"instance"`
	Request   any    `json:"request"`
	Phase     string `json:"phase"`
	Message   string `json:"message"`
}

type UpdatePostReq struct {
	g.Meta `path:"/update" method:"post" tags:"Dashboard" summary:"Apply update (unsupported in GoFrame binary)"`
}

type UpdatePostRes struct{}

type TeamUsageGetReq struct {
	g.Meta   `path:"/team-usage" method:"get" tags:"Dashboard" summary:"Get team usage view"`
	Revision string `in:"query" json:"revision"`
}

type TeamUsageGetRes struct {
	Member       string              `json:"member"`
	Nickname     string              `json:"nickname"`
	Color        any                 `json:"color"`
	Group        string              `json:"group"`
	Groups       []map[string]string `json:"groups"`
	Status       string              `json:"status"`
	LastSync     any                 `json:"lastSync"`
	Revision     any                 `json:"revision"`
	Members      []any               `json:"members,omitempty"`
	Rows         []any               `json:"rows,omitempty"`
	Hourly       []any               `json:"hourly,omitempty"`
	CycleSplits  []any               `json:"cycle_splits,omitempty"`
	MemberColors map[string]any      `json:"member_colors,omitempty"`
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
}

type SettingsPostRes struct {
	ConfigPath      string                   `json:"config_path"`
	ConfigExists    bool                     `json:"config_exists"`
	RestartRequired bool                     `json:"restart_required"`
	Reloaded        []string                 `json:"reloaded"`
	Settings        config.DashboardSettings `json:"settings"`
	Defaults        config.DashboardSettings `json:"defaults"`
}
