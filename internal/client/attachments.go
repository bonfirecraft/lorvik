package client

import (
	"context"
	"io"
	"net/http"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

// CreateAttachment calls POST /projects/{slug}/cards/{number}/attachments.
func (c *Client) CreateAttachment(ctx context.Context, slug string, n int64, in apitypes.CreateAttachment) (apitypes.Attachment, error) {
	return call[apitypes.Attachment](ctx, c, http.MethodPost, cardPath(slug, n, "/attachments"), in)
}

// GetAttachment downloads the raw image bytes and content-type of one attachment.
func (c *Client) GetAttachment(ctx context.Context, slug string, n int64, id string) ([]byte, string, error) {
	path := cardPath(slug, n, "/attachments/"+seg(id))
	data, ct, err := c.getRawOnce(ctx, path)
	if retry, rerr := c.renewAfter(ctx, err); rerr != nil {
		return nil, "", rerr
	} else if retry {
		return c.getRawOnce(ctx, path)
	}
	return data, ct, err
}

func (c *Client) getRawOnce(ctx context.Context, path string) ([]byte, string, error) {
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", c.connErr(err)
	}
	defer resp.Body.Close()
	c.capture(resp.Header)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
		return nil, "", parseAPIError(resp.StatusCode, raw)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", c.connErr(err)
	}
	return raw, resp.Header.Get("Content-Type"), nil
}

// DeleteAttachment calls DELETE /projects/{slug}/cards/{number}/attachments/{id}.
func (c *Client) DeleteAttachment(ctx context.Context, slug string, n int64, id string) error {
	return c.do(ctx, http.MethodDelete, cardPath(slug, n, "/attachments/"+seg(id)), nil, nil)
}
