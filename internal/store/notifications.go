package store

import (
	"context"
	"time"

	"github.com/bonfirecraft/lorvik/internal/domain"
	"github.com/bonfirecraft/lorvik/internal/store/sqlcgen"
)

func webhookFromRow(r sqlcgen.Webhook) domain.Webhook {
	events := r.Events
	if events == nil {
		events = []string{}
	}
	return domain.Webhook{
		ID: domain.ID(r.ID), OrgID: domain.ID(r.OrgID), ProjectID: domainIDPtr(r.ProjectID),
		CreatedBy: domain.ID(r.CreatedByID), Name: r.Name, URL: r.Url, Secret: r.Secret,
		Preset: domain.WebhookPreset(r.Preset), Events: events, Template: r.Template,
		Status: domain.RecordStatus(r.Status), FailureCount: int(r.FailureCount),
		LastStatus: int(r.LastStatus), LastFiredAt: r.LastFiredAt, LastError: deref(r.LastError),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func serverKeyFromRow(r sqlcgen.ServerKey) domain.ServerKey {
	return domain.ServerKey{
		Name: r.Name, PublicKey: r.PublicKey, PrivateKey: r.PrivateKey, CreatedAt: r.CreatedAt,
	}
}

func pushSubFromRow(r sqlcgen.PushSubscription) domain.PushSubscription {
	return domain.PushSubscription{
		ID: domain.ID(r.ID), OrgID: domain.ID(r.OrgID), UserID: domain.ID(r.UserID),
		Endpoint: r.Endpoint, P256DH: r.P256dh, Auth: r.Auth, CreatedAt: r.CreatedAt,
	}
}

// CreateWebhook inserts a webhook and returns the stored row.
func (s *Store) CreateWebhook(ctx context.Context, w domain.Webhook) (domain.Webhook, error) {
	events := w.Events
	if events == nil {
		events = []string{}
	}
	row, err := s.q.InsertWebhook(ctx, sqlcgen.InsertWebhookParams{
		ID: int64(w.ID), OrgID: int64(w.OrgID), ProjectID: idPtr(w.ProjectID),
		CreatedByID: int64(w.CreatedBy), Preset: int16(w.Preset), Status: int16(w.Status),
		CreatedAt: w.CreatedAt, Name: w.Name, Url: w.URL, Secret: w.Secret,
		Events: events, Template: w.Template,
	})
	if err != nil {
		return domain.Webhook{}, wrap("create webhook", err)
	}
	return webhookFromRow(row), nil
}

// GetWebhook returns one webhook in orgID.
func (s *Store) GetWebhook(ctx context.Context, orgID, id domain.ID) (domain.Webhook, error) {
	row, err := s.q.GetWebhook(ctx, sqlcgen.GetWebhookParams{ID: int64(id), OrgID: int64(orgID)})
	if err != nil {
		return domain.Webhook{}, wrap("get webhook", err)
	}
	return webhookFromRow(row), nil
}

// ListWebhooks returns all non-deleted webhooks in orgID.
func (s *Store) ListWebhooks(ctx context.Context, orgID domain.ID) ([]domain.Webhook, error) {
	rows, err := s.q.ListWebhooks(ctx, int64(orgID))
	if err != nil {
		return nil, wrap("list webhooks", err)
	}
	return mapRows(rows, webhookFromRow), nil
}

// ListActiveWebhooks returns all active webhooks in orgID.
func (s *Store) ListActiveWebhooks(ctx context.Context, orgID domain.ID) ([]domain.Webhook, error) {
	rows, err := s.q.ListActiveWebhooks(ctx, int64(orgID))
	if err != nil {
		return nil, wrap("list active webhooks", err)
	}
	return mapRows(rows, webhookFromRow), nil
}

// UpdateWebhook updates a webhook's mutable fields.
func (s *Store) UpdateWebhook(ctx context.Context, w domain.Webhook) (domain.Webhook, error) {
	events := w.Events
	if events == nil {
		events = []string{}
	}
	row, err := s.q.UpdateWebhook(ctx, sqlcgen.UpdateWebhookParams{
		Name: w.Name, Url: w.URL, Secret: w.Secret, Preset: int16(w.Preset), Status: int16(w.Status),
		FailureCount: int32(w.FailureCount), LastError: optText(w.LastError),
		ProjectID: idPtr(w.ProjectID), Events: events, Template: w.Template, UpdatedAt: w.UpdatedAt,
		ID: int64(w.ID), OrgID: int64(w.OrgID),
	})
	if err != nil {
		return domain.Webhook{}, wrap("update webhook", err)
	}
	return webhookFromRow(row), nil
}

// RecordWebhookDelivery records the outcome of one webhook attempt.
func (s *Store) RecordWebhookDelivery(ctx context.Context, orgID, id domain.ID, failures, statusCode int, firedAt time.Time, errMsg string, status domain.RecordStatus, updatedAt time.Time) error {
	return wrap("record webhook delivery", s.q.RecordWebhookDelivery(ctx, sqlcgen.RecordWebhookDeliveryParams{
		FailureCount: int32(failures), LastStatus: int32(statusCode), LastFiredAt: &firedAt,
		LastError: optText(errMsg), Status: int16(status), UpdatedAt: updatedAt,
		ID: int64(id), OrgID: int64(orgID),
	}))
}

// GetOrPutServerKey loads the named key, or atomically stores k if absent.
func (s *Store) GetOrPutServerKey(ctx context.Context, k domain.ServerKey) (domain.ServerKey, error) {
	if row, err := s.q.GetServerKey(ctx, k.Name); err == nil {
		return serverKeyFromRow(row), nil
	} else if !isNoRows(err) {
		return domain.ServerKey{}, wrap("get server key", err)
	}
	row, err := s.q.PutServerKey(ctx, sqlcgen.PutServerKeyParams{
		Name: k.Name, PublicKey: k.PublicKey, PrivateKey: k.PrivateKey, CreatedAt: k.CreatedAt,
	})
	if err == nil {
		return serverKeyFromRow(row), nil
	}
	if !isNoRows(err) {
		return domain.ServerKey{}, wrap("put server key", err)
	}
	row, err = s.q.GetServerKey(ctx, k.Name)
	if err != nil {
		return domain.ServerKey{}, wrap("get server key after conflict", err)
	}
	return serverKeyFromRow(row), nil
}

// CreatePushSubscription stores a browser Web Push subscription.
func (s *Store) CreatePushSubscription(ctx context.Context, p domain.PushSubscription) (domain.PushSubscription, error) {
	row, err := s.q.InsertPushSubscription(ctx, sqlcgen.InsertPushSubscriptionParams{
		ID: int64(p.ID), OrgID: int64(p.OrgID), UserID: int64(p.UserID),
		CreatedAt: p.CreatedAt, Endpoint: p.Endpoint, P256dh: p.P256DH, Auth: p.Auth,
	})
	if err != nil {
		return domain.PushSubscription{}, wrap("create push subscription", err)
	}
	return pushSubFromRow(row), nil
}

// ListUserPushSubscriptions returns the push subscriptions of one user in orgID.
func (s *Store) ListUserPushSubscriptions(ctx context.Context, orgID, userID domain.ID) ([]domain.PushSubscription, error) {
	rows, err := s.q.ListUserPushSubscriptions(ctx, sqlcgen.ListUserPushSubscriptionsParams{
		OrgID: int64(orgID), UserID: int64(userID),
	})
	if err != nil {
		return nil, wrap("list user push subscriptions", err)
	}
	return mapRows(rows, pushSubFromRow), nil
}

// ListOrgPushSubscriptions returns all push subscriptions in orgID.
func (s *Store) ListOrgPushSubscriptions(ctx context.Context, orgID domain.ID) ([]domain.PushSubscription, error) {
	rows, err := s.q.ListOrgPushSubscriptions(ctx, int64(orgID))
	if err != nil {
		return nil, wrap("list org push subscriptions", err)
	}
	return mapRows(rows, pushSubFromRow), nil
}

// DeletePushSubscription removes a user's subscription by id.
func (s *Store) DeletePushSubscription(ctx context.Context, orgID, userID, id domain.ID) error {
	n, err := s.q.DeletePushSubscription(ctx, sqlcgen.DeletePushSubscriptionParams{
		ID: int64(id), OrgID: int64(orgID), UserID: int64(userID),
	})
	if err != nil {
		return wrap("delete push subscription", err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeletePushSubscriptionByEndpoint prunes an expired or revoked endpoint.
func (s *Store) DeletePushSubscriptionByEndpoint(ctx context.Context, orgID domain.ID, endpoint string) error {
	return wrap("delete push subscription by endpoint", s.q.DeletePushSubscriptionByEndpoint(ctx, sqlcgen.DeletePushSubscriptionByEndpointParams{
		OrgID: int64(orgID), Endpoint: endpoint,
	}))
}
