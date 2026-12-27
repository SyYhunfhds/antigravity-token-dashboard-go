package dashboard

import (
	"context"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"antigravity-token-dashboard-go/internal/updater"
)

type UpdateAction string

const (
	ActionUpdateHeader UpdateAction = "update"
	UpdateCmdCheck     UpdateAction = "check"
	UpdateCmdApply     UpdateAction = "apply"
)

func toUpdateGetRes(st updater.Status) *v1.UpdateGetRes {
	return &v1.UpdateGetRes{
		CurrentVersion:      st.CurrentVersion,
		LatestVersion:       st.LatestVersion,
		HasUpdate:           st.HasUpdate,
		IsDev:               st.IsDev,
		CanSelfUpdate:       st.CanSelfUpdate,
		BakedPrivateWarning: st.BakedPrivateWarning,
		ReleaseURL:          st.ReleaseURL,
		ReleaseNotes:        st.ReleaseNotes,
		PublishedAt:         st.PublishedAt,
		AssetName:           st.AssetName,
		AssetSize:           st.AssetSize,
		State:               string(st.State),
		Progress:            st.Progress,
		Error:               st.Error,
		CheckedAt:           st.CheckedAt,
		UpdateEnabled:       st.UpdateEnabled,
		UpdateRepo:          st.UpdateRepo,
	}
}

func toUpdatePostRes(st updater.Status) *v1.UpdatePostRes {
	return &v1.UpdatePostRes{
		CurrentVersion:      st.CurrentVersion,
		LatestVersion:       st.LatestVersion,
		HasUpdate:           st.HasUpdate,
		IsDev:               st.IsDev,
		CanSelfUpdate:       st.CanSelfUpdate,
		BakedPrivateWarning: st.BakedPrivateWarning,
		ReleaseURL:          st.ReleaseURL,
		ReleaseNotes:        st.ReleaseNotes,
		PublishedAt:         st.PublishedAt,
		AssetName:           st.AssetName,
		AssetSize:           st.AssetSize,
		State:               string(st.State),
		Progress:            st.Progress,
		Error:               st.Error,
		CheckedAt:           st.CheckedAt,
		UpdateEnabled:       st.UpdateEnabled,
		UpdateRepo:          st.UpdateRepo,
	}
}

func (c *ControllerV1) UpdateGet(ctx context.Context, req *v1.UpdateGetReq) (res *v1.UpdateGetRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionUpdateHeader), false) {
		return nil, nil
	}
	return toUpdateGetRes(c.upd.Status()), nil
}
