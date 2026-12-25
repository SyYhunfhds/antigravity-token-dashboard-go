package dashboard

import (
	"context"
	"net/http"
	"os"
	"strings"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"antigravity-token-dashboard-go/internal/config"
)

type ActionSet string

const (
	ActionSettings ActionSet = "settings"
)

type ErrNote string

const (
	ErrNoTeamURL ErrNote = "当前未配置遥测服务端地址"
)

type errRes struct {
	Error string `json:"error"`
}

func activeCAPEM(caPath string) string {
	var (
		trimmed = strings.TrimSpace(caPath)
	)
	if trimmed != "" {
		if raw, err := os.ReadFile(trimmed); err == nil && len(raw) > 0 {
			return strings.TrimSpace(string(raw))
		}
	}
	if built, ok := config.BuiltCAPEM(); ok {
		return strings.TrimSpace(string(built))
	}
	return ""
}

func (c *ControllerV1) TeamBundleGet(ctx context.Context, req *v1.TeamBundleGetReq) (res *v1.TeamBundleGetRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionSettings), false) {
		return nil, nil
	}

	var (
		cur     = c.cfgMgr.Settings()
		teamURL = strings.TrimRight(strings.TrimSpace(cur.Telemetry.TeamURL), "/")
	)
	if teamURL == "" {
		c.writeJSON(ctx, http.StatusBadRequest, errRes{Error: string(ErrNoTeamURL)})
		return nil, nil
	}

	var (
		caPEM = activeCAPEM(cur.Telemetry.CAFile)
		group string
	)
	if c.teamCli != nil {
		group = c.teamCli.OwnGroup(ctx)
	}

	uri, encErr := config.EncodeBundle(config.TeamBundle{
		Version: int(config.BundleV1),
		URL:     teamURL,
		CAPEM:   caPEM,
		Group:   group,
	})
	if encErr != nil {
		c.writeJSON(ctx, http.StatusBadRequest, errRes{Error: encErr.Error()})
		return nil, nil
	}

	return &v1.TeamBundleGetRes{
		URI:   uri,
		URL:   teamURL,
		HasCA: caPEM != "",
		Group: group,
	}, nil
}
