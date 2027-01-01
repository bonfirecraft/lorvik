package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

// GetPulse calls GET /pulse.
func (c *Client) GetPulse(ctx context.Context, project, window string) (apitypes.Pulse, error) {
	v := url.Values{}
	setIf(v, "project", project)
	setIf(v, "window", window)
	return call[apitypes.Pulse](ctx, c, http.MethodGet, withQuery("/pulse", v), nil)
}
