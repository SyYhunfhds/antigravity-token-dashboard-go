package dashboard

import (
	"context"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) SettingsGet(ctx context.Context, req *v1.SettingsGetReq) (res *v1.SettingsGetRes, err error) {
	if !c.checkDashboardAction(ctx, "settings", false) {
		return nil, nil
	}
	return &v1.SettingsGetRes{
		ConfigPath:      c.cfgMgr.ConfigPath(),
		ConfigExists:    c.cfgMgr.ConfigExists(),
		RestartRequired: c.cfgMgr.RestartRequired(),
		Settings:        c.cfgMgr.Settings(),
		Defaults:        c.cfgMgr.Defaults(),
	}, nil
}
