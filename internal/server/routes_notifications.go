package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func (r *routes) registerNotifications() {
	type IDPath struct {
		ID string `path:"id"`
	}

	huma.Register(r.api, operation("list-webhooks", http.MethodGet, "/webhooks", "notifications", "List configured outbound webhooks (admins only)", http.StatusOK),
		handle(r, func(ctx context.Context, _ *struct{}) (apitypes.WebhookList, error) {
			return r.svc.ListWebhooks(ctx)
		}))

	huma.Register(r.api, operation("create-webhook", http.MethodPost, "/webhooks", "notifications", "Create an outbound webhook (admins only)", http.StatusCreated),
		handle(r, func(ctx context.Context, in *struct{ Body apitypes.CreateWebhook }) (apitypes.Webhook, error) {
			return r.svc.CreateWebhook(ctx, in.Body)
		}))

	huma.Register(r.api, operation("update-webhook", http.MethodPatch, "/webhooks/{id}", "notifications", "Update an outbound webhook (admins only)", http.StatusOK),
		handle(r, func(ctx context.Context, in *struct {
			IDPath
			Body apitypes.UpdateWebhook
		}) (apitypes.Webhook, error) {
			return r.svc.UpdateWebhook(ctx, in.ID, in.Body)
		}))

	huma.Register(r.api, operation("delete-webhook", http.MethodDelete, "/webhooks/{id}", "notifications", "Delete an outbound webhook (admins only)", http.StatusNoContent),
		handleEmpty(r, func(ctx context.Context, in *IDPath) error {
			return r.svc.DeleteWebhook(ctx, in.ID)
		}))

	huma.Register(r.api, operation("test-webhook", http.MethodPost, "/webhooks/{id}/test", "notifications", "Send a test delivery to a webhook (admins only)", http.StatusOK),
		handle(r, func(ctx context.Context, in *IDPath) (apitypes.WebhookTestResult, error) {
			return r.svc.TestWebhook(ctx, in.ID)
		}))

	huma.Register(r.api, operation("get-vapid-public-key", http.MethodGet, "/push/vapid-public-key", "notifications", "Get the server's VAPID public key for Web Push", http.StatusOK),
		handle(r, func(ctx context.Context, _ *struct{}) (apitypes.VAPIDPublicKey, error) {
			return r.svc.GetVAPIDPublicKey(ctx)
		}))

	huma.Register(r.api, operation("list-push-subscriptions", http.MethodGet, "/push/subscriptions", "notifications", "List your browser Web Push subscriptions", http.StatusOK),
		handle(r, func(ctx context.Context, _ *struct{}) (apitypes.PushSubscriptionList, error) {
			return r.svc.ListPushSubscriptions(ctx)
		}))

	huma.Register(r.api, operation("create-push-subscription", http.MethodPost, "/push/subscriptions", "notifications", "Register a browser Web Push subscription", http.StatusCreated),
		handle(r, func(ctx context.Context, in *struct {
			Body apitypes.CreatePushSubscription
		}) (apitypes.PushSubscription, error) {
			return r.svc.CreatePushSubscription(ctx, in.Body)
		}))

	huma.Register(r.api, operation("delete-push-subscription", http.MethodDelete, "/push/subscriptions/{id}", "notifications", "Remove a browser Web Push subscription", http.StatusNoContent),
		handleEmpty(r, func(ctx context.Context, in *IDPath) error {
			return r.svc.DeletePushSubscription(ctx, in.ID)
		}))
}
