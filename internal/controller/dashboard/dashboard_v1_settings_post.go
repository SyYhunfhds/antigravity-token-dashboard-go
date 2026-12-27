package dashboard

import (
	"context"
	"net/http"
	"time"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/logger"
)

func (c *ControllerV1) SettingsPost(ctx context.Context, req *v1.SettingsPostReq) (res *v1.SettingsPostRes, err error) {
	if !c.checkDashboardAction(ctx, "settings", true) {
		return nil, nil
	}

	var (
		cur     = c.cfgMgr.Settings()
		nextUpd = cur.Update
	)
	if req.Update != nil {
		nextUpd = *req.Update
		if nextUpd.APIBase == "" {
			nextUpd.APIBase = cur.Update.APIBase
		}
	}
	next := config.DashboardSettings{
		Server:    req.Server,
		Logger:    req.Logger,
		Telemetry: req.Telemetry,
		Update:    nextUpd,
	}
	if err := c.cfgMgr.Save(next); err != nil {
		c.writeJSON(ctx, http.StatusBadRequest, errRes{Error: err.Error()})
		return nil, nil
	}

	saved := c.cfgMgr.Settings()
	reloaded := make([]string, 0, 4)

	if err := logger.ApplySettings(c.log, saved.Logger); err != nil {
		c.log.Warningf(ctx, "热重载日志配置失败：%v", err)
	} else {
		reloaded = append(reloaded, "logger")
	}

	if c.teamCli != nil {
		c.teamCli.Reconfigure(saved.Telemetry.TeamEnabled, saved.Telemetry.TeamURL, saved.Telemetry.CAFile)
		reloaded = append(reloaded, "telemetry")
	}

	if c.sched != nil {
		c.sched.UpdateSettings(
			time.Duration(saved.Server.IntervalSeconds)*time.Second,
			saved.Server.AntigravityDir,
		)
		reloaded = append(reloaded, "scheduler")
	}

	if c.upd != nil {
		c.upd.Reconfigure(saved.Update)
		reloaded = append(reloaded, "updater")
	}

	c.log.Infof(ctx, "配置已保存至 %s（热重载模块：%v，需要重启：%v）",
		c.cfgMgr.ConfigPath(), reloaded, c.cfgMgr.RestartRequired())

	return &v1.SettingsPostRes{
		ConfigPath:      c.cfgMgr.ConfigPath(),
		ConfigExists:    c.cfgMgr.ConfigExists(),
		RestartRequired: c.cfgMgr.RestartRequired(),
		Reloaded:        reloaded,
		Settings:        saved,
		Defaults:        c.cfgMgr.Defaults(),
	}, nil
}
