// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package dashboard

import (
	"context"

	"antigravity-token-dashboard-go/api/dashboard/v1"
)

type IDashboardV1 interface {
	SyncGet(ctx context.Context, req *v1.SyncGetReq) (res *v1.SyncGetRes, err error)
	SyncPost(ctx context.Context, req *v1.SyncPostReq) (res *v1.SyncPostRes, err error)
	ThemePost(ctx context.Context, req *v1.ThemePostReq) (res *v1.ThemePostRes, err error)
	AutostartGet(ctx context.Context, req *v1.AutostartGetReq) (res *v1.AutostartGetRes, err error)
	AutostartPost(ctx context.Context, req *v1.AutostartPostReq) (res *v1.AutostartPostRes, err error)
	UpdateGet(ctx context.Context, req *v1.UpdateGetReq) (res *v1.UpdateGetRes, err error)
	UpdatePost(ctx context.Context, req *v1.UpdatePostReq) (res *v1.UpdatePostRes, err error)
	TeamUsageGet(ctx context.Context, req *v1.TeamUsageGetReq) (res *v1.TeamUsageGetRes, err error)
	TeamUsagePost(ctx context.Context, req *v1.TeamUsagePostReq) (res *v1.TeamUsagePostRes, err error)
	StopPost(ctx context.Context, req *v1.StopPostReq) (res *v1.StopPostRes, err error)
	SettingsGet(ctx context.Context, req *v1.SettingsGetReq) (res *v1.SettingsGetRes, err error)
	SettingsPost(ctx context.Context, req *v1.SettingsPostReq) (res *v1.SettingsPostRes, err error)
	TeamBundleGet(ctx context.Context, req *v1.TeamBundleGetReq) (res *v1.TeamBundleGetRes, err error)
	TeamBundleImport(ctx context.Context, req *v1.TeamBundleImportReq) (res *v1.TeamBundleImportRes, err error)
}
