package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func (r *routes) registerPulse() {
	type pulseIn struct {
		Project string `query:"project" doc:"all (default) or a project slug"`
		Window  string `query:"window" enum:",24h,7d,30d,90d" doc:"rolling window (default 7d)"`
	}
	huma.Register(r.api, operation("get-pulse", http.MethodGet, "/pulse", "analytics", "Operational health and flow metrics", http.StatusOK),
		handle(r, func(ctx context.Context, in *pulseIn) (apitypes.Pulse, error) {
			return r.svc.GetPulse(ctx, in.Project, in.Window)
		}))
}
