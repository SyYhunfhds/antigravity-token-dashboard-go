package dashboard

import (
	"context"
	"encoding/json"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"antigravity-token-dashboard-go/internal/team"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) TeamUsagePost(ctx context.Context, req *v1.TeamUsagePostReq) (res *v1.TeamUsagePostRes, err error) {
	if !c.checkDashboardAction(ctx, "team-usage", true) {
		return nil, nil
	}
	r := g.RequestFromCtx(ctx)
	var body map[string]any
	if err := json.Unmarshal(r.GetBody(), &body); err != nil {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}
	if len(body) == 1 {
		if gID, ok := body["group"].(string); ok {
			if !team.ValidGroupID(gID) {
				r.Response.WriteStatus(http.StatusBadRequest)
				return nil, nil
			}
			_, switched := c.teamCli.SetGroup(gID)
			if switched {
				c.sched.Request(true)
			}
			c.writeJSON(ctx, http.StatusOK, c.teamCli.View(""))
			return nil, nil
		}
	}
	nick, ok := body["nickname"].(string)
	if !ok || !team.ValidNickname(nick) {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}
	var colorPtr *string
	if rawC, exists := body["color"]; exists {
		cs, ok := rawC.(string)
		if !ok || !team.ValidColor(cs) {
			r.Response.WriteStatus(http.StatusBadRequest)
			return nil, nil
		}
		colorPtr = &cs
	}
	color := c.teamCli.Rename(nick, colorPtr)
	c.writeJSON(ctx, http.StatusOK, map[string]any{
		"nickname": nick,
		"color":    color,
	})
	return nil, nil
}
