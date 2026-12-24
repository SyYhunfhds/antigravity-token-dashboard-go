package dashboard

import (
	"context"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) UpdateGet(ctx context.Context, req *v1.UpdateGetReq) (res *v1.UpdateGetRes, err error) {
	if !c.checkDashboardAction(ctx, "update", false) {
		return nil, nil
	}
	return &v1.UpdateGetRes{
		Available: false,
		Current:   30,
		Instance:  "goframe-embed",
		Request:   nil,
		Phase:     "idle",
		Message:   "GoFrame 单文件版暂不启用 Python ZIP 热更新",
	}, nil
}
