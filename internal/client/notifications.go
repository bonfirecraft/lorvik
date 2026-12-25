package client

import (
	"context"
	"net/http"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

// ListWebhooks calls GET /webhooks.
func (c *Client) ListWebhooks(ctx context.Context) (apitypes.WebhookList, error) {
	return call[apitypes.WebhookList](ctx, c, http.MethodGet, "/webhooks", nil)
}

// CreateWebhook calls POST /webhooks.
func (c *Client) CreateWebhook(ctx context.Context, in apitypes.CreateWebhook) (apitypes.Webhook, error) {
	return call[apitypes.Webhook](ctx, c, http.MethodPost, "/webhooks", in)
}

// UpdateWebhook calls PATCH /webhooks/{id}.
func (c *Client) UpdateWebhook(ctx context.Context, id string, in apitypes.UpdateWebhook) (apitypes.Webhook, error) {
	return call[apitypes.Webhook](ctx, c, http.MethodPatch, "/webhooks/"+seg(id), in)
}

// DeleteWebhook calls DELETE /webhooks/{id}.
func (c *Client) DeleteWebhook(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/webhooks/"+seg(id), nil, nil)
}

// TestWebhook calls POST /webhooks/{id}/test.
func (c *Client) TestWebhook(ctx context.Context, id string) (apitypes.WebhookTestResult, error) {
	return call[apitypes.WebhookTestResult](ctx, c, http.MethodPost, "/webhooks/"+seg(id)+"/test", nil)
}

// GetVAPIDPublicKey calls GET /push/vapid-public-key.
func (c *Client) GetVAPIDPublicKey(ctx context.Context) (apitypes.VAPIDPublicKey, error) {
	return call[apitypes.VAPIDPublicKey](ctx, c, http.MethodGet, "/push/vapid-public-key", nil)
}

// ListPushSubscriptions calls GET /push/subscriptions.
func (c *Client) ListPushSubscriptions(ctx context.Context) (apitypes.PushSubscriptionList, error) {
	return call[apitypes.PushSubscriptionList](ctx, c, http.MethodGet, "/push/subscriptions", nil)
}

// CreatePushSubscription calls POST /push/subscriptions.
func (c *Client) CreatePushSubscription(ctx context.Context, in apitypes.CreatePushSubscription) (apitypes.PushSubscription, error) {
	return call[apitypes.PushSubscription](ctx, c, http.MethodPost, "/push/subscriptions", in)
}

// DeletePushSubscription calls DELETE /push/subscriptions/{id}.
func (c *Client) DeletePushSubscription(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/push/subscriptions/"+seg(id), nil, nil)
}
