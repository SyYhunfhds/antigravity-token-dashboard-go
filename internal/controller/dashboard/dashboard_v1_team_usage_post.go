package dashboard

import (
	"context"
	"encoding/json"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"antigravity-token-dashboard-go/internal/team"
	"github.com/gogf/gf/v2/frame/g"
)

type renameRes struct {
	Nickname string `json:"nickname"`
	Color    string `json:"color"`
}

func (c *ControllerV1) TeamUsagePost(ctx context.Context, req *v1.TeamUsagePostReq) (res *v1.TeamUsagePostRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionTeam), true) {
		return nil, nil
	}

	var (
		r    = g.RequestFromCtx(ctx)
		body v1.TeamUsagePostReq
	)
	if err := json.Unmarshal(r.GetBody(), &body); err != nil {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}

	if body.Group != nil && body.Nickname == nil && body.Color == nil {
		var (
			groupID = *body.Group
		)
		if !team.ValidGroupID(groupID) {
			r.Response.WriteStatus(http.StatusBadRequest)
			return nil, nil
		}
		_, switched := c.teamCli.SetGroup(groupID)
		if switched {
			c.sched.Request(true)
		}
		var (
			view = c.teamCli.ViewGroup(ctx, "", "", team.PullLocal)
		)
		c.writeJSON(ctx, http.StatusOK, toTeamRes(view))
		return nil, nil
	}

	if body.Nickname == nil || !team.ValidNickname(*body.Nickname) {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}
	if body.Color != nil && !team.ValidColor(*body.Color) {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}

	var (
		color = c.teamCli.Rename(*body.Nickname, body.Color)
	)
	c.writeJSON(ctx, http.StatusOK, renameRes{
		Nickname: *body.Nickname,
		Color:    color,
	})
	return nil, nil
}
