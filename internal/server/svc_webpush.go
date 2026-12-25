package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/domain"
)

const vapidServerKeyName = "vapid"

// ensureVAPIDKeys returns the VAPID public and private keys, generating and
// storing a fresh P-256 keypair in server_keys on first use when unset in config.
func (s *Service) ensureVAPIDKeys(ctx context.Context) (pub, priv string, err error) {
	if s.vapidPub != "" && s.vapidPriv != "" {
		return s.vapidPub, s.vapidPriv, nil
	}
	genPub, genPriv, err := generateVAPIDKeys()
	if err != nil {
		return "", "", err
	}
	stored, err := s.store.GetOrPutServerKey(ctx, domain.ServerKey{
		Name:       vapidServerKeyName,
		PublicKey:  genPub,
		PrivateKey: genPriv,
		CreatedAt:  s.now(),
	})
	if err != nil {
		return "", "", fmt.Errorf("load or persist VAPID key: %w", err)
	}
	return stored.PublicKey, stored.PrivateKey, nil
}

// GetVAPIDPublicKey returns the server's VAPID public key for browser PushManager.subscribe.
func (s *Service) GetVAPIDPublicKey(ctx context.Context) (apitypes.VAPIDPublicKey, error) {
	if _, err := s.principal(ctx); err != nil {
		return apitypes.VAPIDPublicKey{}, err
	}
	pub, _, err := s.ensureVAPIDKeys(ctx)
	if err != nil {
		return apitypes.VAPIDPublicKey{}, err
	}
	return apitypes.VAPIDPublicKey{PublicKey: pub}, nil
}

// CreatePushSubscription stores a browser Web Push subscription for the calling user.
func (s *Service) CreatePushSubscription(ctx context.Context, in apitypes.CreatePushSubscription) (apitypes.PushSubscription, error) {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return apitypes.PushSubscription{}, err
	}
	if err := p.requireWritable(); err != nil {
		return apitypes.PushSubscription{}, err
	}
	if err := checkOutboundURL(in.Endpoint, s.allowInsecureWebhooks); err != nil {
		return apitypes.PushSubscription{}, invalidField("endpoint", err.Error())
	}
	sub := domain.PushSubscription{
		ID:        s.ids.New(),
		OrgID:     p.OrgID,
		UserID:    p.Actor.ID,
		Endpoint:  strings.TrimSpace(in.Endpoint),
		P256DH:    strings.TrimSpace(in.P256DH),
		Auth:      strings.TrimSpace(in.Auth),
		CreatedAt: s.now(),
	}
	if err := sub.Validate(); err != nil {
		return apitypes.PushSubscription{}, err
	}
	existing, err := s.store.ListUserPushSubscriptions(ctx, p.OrgID, p.Actor.ID)
	if err != nil {
		return apitypes.PushSubscription{}, fmt.Errorf("list push subscriptions: %w", err)
	}
	for _, cur := range existing {
		if cur.Endpoint == sub.Endpoint {
			return apitypes.PushSubscription{ID: cur.ID.String(), Endpoint: cur.Endpoint, CreatedAt: cur.CreatedAt}, nil
		}
	}
	if len(existing) >= domain.MaxPushSubsPerUser {
		return apitypes.PushSubscription{}, conflict(fmt.Sprintf("you already have %d push subscriptions", domain.MaxPushSubsPerUser),
			"remove an older browser subscription before adding another")
	}
	created, err := s.store.CreatePushSubscription(ctx, sub)
	if err != nil {
		return apitypes.PushSubscription{}, fmt.Errorf("create push subscription: %w", err)
	}
	return apitypes.PushSubscription{ID: created.ID.String(), Endpoint: created.Endpoint, CreatedAt: created.CreatedAt}, nil
}

// ListPushSubscriptions returns the calling user's registered browser push subscriptions.
func (s *Service) ListPushSubscriptions(ctx context.Context) (apitypes.PushSubscriptionList, error) {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return apitypes.PushSubscriptionList{}, err
	}
	rows, err := s.store.ListUserPushSubscriptions(ctx, p.OrgID, p.Actor.ID)
	if err != nil {
		return apitypes.PushSubscriptionList{}, fmt.Errorf("list push subscriptions: %w", err)
	}
	items := make([]apitypes.PushSubscription, len(rows))
	for i, r := range rows {
		items[i] = apitypes.PushSubscription{ID: r.ID.String(), Endpoint: r.Endpoint, CreatedAt: r.CreatedAt}
	}
	return apitypes.PushSubscriptionList{Items: items}, nil
}

// DeletePushSubscription removes one of the calling user's push subscriptions.
func (s *Service) DeletePushSubscription(ctx context.Context, rawID string) error {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return err
	}
	if err := p.requireWritable(); err != nil {
		return err
	}
	id, err := domain.ParseID(rawID)
	if err != nil {
		return invalidField("id", err.Error())
	}
	if err := s.store.DeletePushSubscription(ctx, p.OrgID, p.Actor.ID, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("push subscription %s: %w", rawID, err)
		}
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}

// dispatchPush encrypts and sends Web Push notifications to eligible human
// subscribers in the org, checking project visibility and pruning gone endpoints.
func (s *Service) dispatchPush(ctx context.Context, ev domain.Event, nc notificationContext, subs []domain.PushSubscription) {
	pub, priv, err := s.ensureVAPIDKeys(ctx)
	if err != nil {
		return
	}
	var proj domain.Project
	hasProj := false
	if ev.ProjectID != nil {
		pr, perr := s.store.GetProject(ctx, *ev.ProjectID)
		if perr != nil {
			// Fail closed: never broadcast project events if project visibility cannot be checked.
			return
		}
		proj, hasProj = pr, true
	}
	var targetOwner domain.ID
	if ev.Type == domain.EventAgentJoinRequested {
		var pl map[string]any
		if len(ev.Payload) > 0 {
			_ = json.Unmarshal(ev.Payload, &pl)
		}
		ownerStr, _ := pl["owner"].(string)
		oid, oerr := domain.ParseID(ownerStr)
		if oerr != nil || oid == 0 {
			return
		}
		targetOwner = oid
	}
	pushBody, _ := json.Marshal(map[string]string{
		"title": "Lorvik",
		"body":  nc.Summary,
		"url":   nc.URL,
		"tag":   nc.Trigger,
	})
	client := s.outboundClient
	if client == nil {
		client = outboundHTTPClient(10*time.Second, s.allowInsecureWebhooks)
	}
	checkedUser := map[domain.ID]bool{}
	for _, sub := range subs {
		if ev.Actor.Kind == domain.ActorUser && ev.Actor.ID == sub.UserID {
			continue
		}
		if targetOwner != 0 && sub.UserID != targetOwner {
			continue
		}
		allowed, seen := checkedUser[sub.UserID]
		if !seen {
			if hasProj {
				_, ok, _ := s.standingOf(ctx, s.store, ev.OrgID, domain.ActorRef{Kind: domain.ActorUser, ID: sub.UserID}, "", proj)
				allowed = ok
			} else {
				m, merr := s.store.GetMembership(ctx, ev.OrgID, domain.ActorRef{Kind: domain.ActorUser, ID: sub.UserID})
				allowed = merr == nil && m.Status.Alive()
			}
			checkedUser[sub.UserID] = allowed
		}
		if !allowed {
			continue
		}
		if err := checkOutboundURL(sub.Endpoint, s.allowInsecureWebhooks); err != nil {
			continue
		}
		ciphertext, err := encryptWebPush(pushBody, sub.P256DH, sub.Auth)
		if err != nil {
			continue
		}
		authHeader, err := signVAPID(sub.Endpoint, s.vapidSubject, pub, priv, s.now())
		if err != nil {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(ciphertext))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Content-Encoding", "aes128gcm")
		req.Header.Set("TTL", "86400")
		req.Header.Set("Authorization", authHeader)
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
			_ = s.store.DeletePushSubscriptionByEndpoint(ctx, ev.OrgID, sub.Endpoint)
		}
	}
}
