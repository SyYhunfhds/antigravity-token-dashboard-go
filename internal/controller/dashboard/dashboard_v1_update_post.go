package dashboard

import (
	"context"
	"net/http"
	"strings"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

type UpdateErrText string

const (
	ErrInvalidAction UpdateErrText = "不支持的更新操作，仅支持 check 或 apply"
)

func (c *ControllerV1) UpdatePost(ctx context.Context, req *v1.UpdatePostReq) (res *v1.UpdatePostRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionUpdateHeader), true) {
		return nil, nil
	}

	var (
		action = UpdateAction(strings.ToLower(strings.TrimSpace(req.Action)))
	)
	if action == "" {
		action = UpdateCmdCheck
	}

	switch action {
	case UpdateCmdCheck:
		return toUpdatePostRes(c.upd.Check(ctx)), nil
	case UpdateCmdApply:
		st, applyErr := c.upd.Apply(ctx)
		if applyErr != nil {
			c.writeJSON(ctx, http.StatusConflict, errRes{Error: applyErr.Error()})
			return nil, nil
		}
		return toUpdatePostRes(st), nil
	default:
		c.writeJSON(ctx, http.StatusBadRequest, errRes{Error: string(ErrInvalidAction)})
		return nil, nil
	}
}
