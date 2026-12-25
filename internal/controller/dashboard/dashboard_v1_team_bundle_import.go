package dashboard

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"antigravity-token-dashboard-go/internal/config"
)

type FileTag string

const (
	ImportedCAFile FileTag = "imported_ca.pem"
	TmpSuffix      FileTag = ".tmp"
)

type FilePerm os.FileMode

const (
	DirPerm  FilePerm = 0o700
	CertPerm FilePerm = 0o600
)

func saveCert(stateDir string, pemText string) (string, error) {
	if err := os.MkdirAll(stateDir, os.FileMode(DirPerm)); err != nil {
		return "", err
	}
	var (
		dst = filepath.Join(stateDir, string(ImportedCAFile))
		tmp = dst + string(TmpSuffix)
	)
	if err := os.WriteFile(tmp, []byte(pemText+"\n"), os.FileMode(CertPerm)); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

func (c *ControllerV1) TeamBundleImport(ctx context.Context, req *v1.TeamBundleImportReq) (res *v1.TeamBundleImportRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionSettings), true) {
		return nil, nil
	}

	bundle, decErr := config.DecodeBundle(req.URI)
	if decErr != nil {
		c.writeJSON(ctx, http.StatusBadRequest, errRes{Error: decErr.Error()})
		return nil, nil
	}

	var (
		next   = c.cfgMgr.Settings()
		caFile string
	)
	if bundle.CAPEM != "" {
		savedPath, writeErr := saveCert(c.cfg.StateDir, bundle.CAPEM)
		if writeErr != nil {
			c.writeJSON(ctx, http.StatusServiceUnavailable, errRes{Error: "写入 CA 证书失败"})
			return nil, nil
		}
		caFile = savedPath
	}

	{
		next.Telemetry.TeamEnabled = true
		next.Telemetry.TeamURL = bundle.URL
		next.Telemetry.CAFile = caFile
	}
	if saveErr := c.cfgMgr.Save(next); saveErr != nil {
		c.writeJSON(ctx, http.StatusBadRequest, errRes{Error: saveErr.Error()})
		return nil, nil
	}

	if c.teamCli != nil {
		c.teamCli.Reconfigure(true, bundle.URL, caFile)
	}

	var (
		groupApplied bool
	)
	if req.ApplyGroup && bundle.Group != "" && c.teamCli != nil {
		c.teamCli.SetGroup(bundle.Group)
		groupApplied = true
	}

	if c.sched != nil {
		c.sched.Request(true)
	}

	c.log.Infof(ctx, "已导入 agteam:// 连接串（url=%s, has_ca=%v, group=%s, applied=%v）",
		bundle.URL, bundle.CAPEM != "", bundle.Group, groupApplied)

	return &v1.TeamBundleImportRes{
		URL:          bundle.URL,
		HasCA:        bundle.CAPEM != "",
		CAFile:       caFile,
		Group:        bundle.Group,
		GroupApplied: groupApplied,
		SettingsResponse: v1.SettingsGetRes{
			ConfigPath:      c.cfgMgr.ConfigPath(),
			ConfigExists:    c.cfgMgr.ConfigExists(),
			RestartRequired: c.cfgMgr.RestartRequired(),
			Settings:        c.cfgMgr.Settings(),
			Defaults:        c.cfgMgr.Defaults(),
		},
	}, nil
}
