package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"text/template"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/domain"
)

const (
	maxWebhookBodyBytes = 64 << 10
	maxWebhookFailures  = 10
)

// notificationContext is passed to webhook formatters and custom Go templates.
type notificationContext struct {
	Trigger    string    `json:"trigger"`
	EventID    string    `json:"event_id"`
	EventType  string    `json:"event_type"`
	OrgID      string    `json:"org_id"`
	Project    string    `json:"project,omitempty"`
	CardNumber int64     `json:"card_number,omitempty"`
	Title      string    `json:"title"`
	Summary    string    `json:"summary"`
	URL        string    `json:"url,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
}

// notificationTriggerFor maps a domain event to its semantic notification
// trigger, or "" when the event does not fire webhooks or Web Push.
func notificationTriggerFor(ev domain.Event) string {
	if ev.Type.Limited() {
		return ""
	}
	var pl map[string]any
	if len(ev.Payload) > 0 {
		_ = json.Unmarshal(ev.Payload, &pl)
	}
	str := func(k string) string {
		if pl == nil {
			return ""
		}
		v, _ := pl[k].(string)
		return v
	}
	switch ev.Type {
	case domain.EventCardCreated:
		switch str("kind") {
		case "question":
			return "question.asked"
		case "decision":
			if str("status") == "ready" {
				return "decision.proposed"
			}
		}
	case domain.EventCardAnswered:
		return "card.answered"
	case domain.EventCardStatusChanged:
		to := str("to")
		if str("kind") == "decision" && (to == "done" || to == "dropped") {
			return "decision.settled"
		}
		if str("kind") != "decision" && to == "done" {
			return "card.done"
		}
	case domain.EventCardClaimExpired:
		return "claim.expired"
	case domain.EventAgentJoinRequested:
		return "agent.join_requested"
	}
	return ""
}

func (s *Service) buildNotificationContext(ctx context.Context, ev domain.Event, trigger string) notificationContext {
	var pl map[string]any
	if len(ev.Payload) > 0 {
		_ = json.Unmarshal(ev.Payload, &pl)
	}
	title, _ := pl["title"].(string)
	var projSlug string
	if ev.ProjectID != nil {
		if pr, err := s.store.GetProject(ctx, *ev.ProjectID); err == nil {
			projSlug = pr.Slug
		}
	}
	base := strings.TrimRight(s.publicURL, "/")
	var link string
	if base != "" {
		if projSlug != "" && ev.Subject.Type == domain.SubjectCard && ev.Subject.Number > 0 {
			link = fmt.Sprintf("%s/p/%s/cards/%d", base, url.PathEscape(projSlug), ev.Subject.Number)
		} else {
			link = base + "/"
		}
	}
	nc := notificationContext{
		Trigger:    trigger,
		EventID:    ev.ID.String(),
		EventType:  ev.Type.String(),
		OrgID:      ev.OrgID.String(),
		Project:    projSlug,
		CardNumber: ev.Subject.Number,
		Title:      title,
		URL:        link,
		Timestamp:  ev.CreatedAt(),
	}
	nc.Summary = notificationSummary(nc)
	return nc
}

func notificationSummary(nc notificationContext) string {
	ref := ""
	if nc.Project != "" && nc.CardNumber > 0 {
		ref = fmt.Sprintf("%s #%d", nc.Project, nc.CardNumber)
	} else if nc.Project != "" {
		ref = nc.Project
	}
	switch nc.Trigger {
	case "question.asked":
		return fmt.Sprintf("Question asked (%s): %s", ref, nc.Title)
	case "decision.proposed":
		return fmt.Sprintf("Decision proposed (%s): %s", ref, nc.Title)
	case "card.answered":
		return fmt.Sprintf("Question answered (%s): %s", ref, nc.Title)
	case "decision.settled":
		return fmt.Sprintf("Decision settled (%s): %s", ref, nc.Title)
	case "card.done":
		return fmt.Sprintf("Card done (%s): %s", ref, nc.Title)
	case "claim.expired":
		return fmt.Sprintf("Claim expired (%s): %s", ref, nc.Title)
	case "agent.join_requested":
		return fmt.Sprintf("Agent requested to join %s", nc.Project)
	case "webhook.test":
		return "Lorvik test webhook delivery"
	default:
		if ref != "" {
			return fmt.Sprintf("%s (%s): %s", nc.Trigger, ref, nc.Title)
		}
		return nc.Trigger
	}
}

// dispatchNotifications delivers matching webhooks and Web Push notifications
// for ev. It always runs outside the caller's request and recovers panics.
func (s *Service) dispatchNotifications(ev domain.Event, trigger string) {
	defer func() {
		if r := recover(); r != nil && s.logger != nil {
			s.logger.Error("notification dispatch panic", "panic", r, "trigger", trigger)
		}
	}()
	ctx, cancel := context.WithTimeout(s.getNotifyContext(), 20*time.Second)
	defer cancel()

	webhooks, werr := s.store.ListActiveWebhooks(ctx, ev.OrgID)
	subs, serr := s.store.ListOrgPushSubscriptions(ctx, ev.OrgID)
	if (werr != nil || len(webhooks) == 0) && (serr != nil || len(subs) == 0) {
		return
	}

	nc := s.buildNotificationContext(ctx, ev, trigger)

	for _, w := range webhooks {
		if !w.MatchesTrigger(trigger) {
			continue
		}
		if w.ProjectID != nil && (ev.ProjectID == nil || *w.ProjectID != *ev.ProjectID) {
			continue
		}
		statusCode, derr := s.deliverWebhook(ctx, w, nc)
		now := s.now()
		failures := 0
		errMsg := ""
		status := w.Status
		if derr != nil || statusCode >= 400 {
			failures = w.FailureCount + 1
			if derr != nil {
				errMsg = truncateStr(derr.Error(), 400)
			} else {
				errMsg = fmt.Sprintf("HTTP %d", statusCode)
			}
			if failures >= maxWebhookFailures {
				status = domain.RecordSuspended
			}
		}
		_ = s.store.RecordWebhookDelivery(ctx, w.OrgID, w.ID, failures, statusCode, now, errMsg, status, now)
	}

	if serr == nil && len(subs) > 0 {
		s.dispatchPush(ctx, ev, nc, subs)
	}
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

// formatWebhook renders the HTTP body, content type and extra headers for w.
func formatWebhook(w domain.Webhook, nc notificationContext) (body []byte, contentType string, headers map[string]string, err error) {
	switch w.Preset {
	case domain.PresetSlack:
		msg := nc.Summary
		if nc.URL != "" {
			msg = fmt.Sprintf("%s\n<%s|Open in Lorvik>", nc.Summary, nc.URL)
		}
		b, err := json.Marshal(map[string]any{
			"text": nc.Summary,
			"blocks": []map[string]any{
				{"type": "section", "text": map[string]string{"type": "mrkdwn", "text": msg}},
			},
		})
		return b, "application/json", nil, err
	case domain.PresetDiscord:
		embed := map[string]any{"title": nc.Title, "description": nc.Summary}
		if nc.URL != "" {
			embed["url"] = nc.URL
		}
		b, err := json.Marshal(map[string]any{"content": nc.Summary, "embeds": []any{embed}})
		return b, "application/json", nil, err
	case domain.PresetTelegram:
		msg := nc.Summary
		if nc.URL != "" {
			msg += "\n" + nc.URL
		}
		b, err := json.Marshal(map[string]any{"text": msg, "disable_web_page_preview": true})
		return b, "application/json", nil, err
	case domain.PresetNtfy:
		hdrs := map[string]string{"Title": "Lorvik: " + nc.Trigger}
		if nc.URL != "" {
			hdrs["Click"] = nc.URL
		}
		return []byte(nc.Summary), "text/plain; charset=utf-8", hdrs, nil
	case domain.PresetCustom:
		b, err := renderCustomWebhookTemplate(w.Template, nc)
		if err != nil {
			return nil, "", nil, err
		}
		ct := "text/plain; charset=utf-8"
		if trimmed := bytes.TrimSpace(b); len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
			ct = "application/json"
		}
		return b, ct, nil, nil
	default:
		b, err := json.Marshal(nc)
		return b, "application/json", nil, err
	}
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, errors.New("rendered webhook body exceeds 64 KiB")
	}
	return l.buf.Write(p)
}

func renderCustomWebhookTemplate(tmplText string, nc notificationContext) ([]byte, error) {
	funcs := template.FuncMap{
		"json": func(v any) (string, error) {
			b, err := json.Marshal(v)
			return string(b), err
		},
	}
	t, err := template.New("webhook").Funcs(funcs).Option("missingkey=zero").Parse(tmplText)
	if err != nil {
		return nil, fmt.Errorf("parse template: %w", err)
	}
	out := &limitedBuffer{max: maxWebhookBodyBytes}
	if err := t.Execute(out, nc); err != nil {
		return nil, fmt.Errorf("execute template: %w", err)
	}
	return out.buf.Bytes(), nil
}

func (s *Service) deliverWebhook(ctx context.Context, w domain.Webhook, nc notificationContext) (int, error) {
	if err := checkOutboundURL(w.URL, s.allowInsecureWebhooks); err != nil {
		return 0, err
	}
	body, ct, extraHeaders, err := formatWebhook(w, nc)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("User-Agent", "Lorvik-Webhook/1.0")
	req.Header.Set("X-Lorvik-Event", nc.Trigger)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	if w.Secret != "" {
		mac := hmac.New(sha256.New, []byte(w.Secret))
		mac.Write(body)
		req.Header.Set("X-Lorvik-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	client := s.outboundClient
	if client == nil {
		client = outboundHTTPClient(10*time.Second, s.allowInsecureWebhooks)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, nil
}

func (s *Service) toWireWebhook(ctx context.Context, st Store, w domain.Webhook) (apitypes.Webhook, error) {
	var projSlug string
	if w.ProjectID != nil {
		if pr, err := st.GetProject(ctx, *w.ProjectID); err == nil {
			projSlug = pr.Slug
		}
	}
	return apitypes.Webhook{
		ID: w.ID.String(), Name: w.Name, URL: w.URL, Project: projSlug,
		Preset: w.Preset.String(), Events: w.Events, Template: w.Template,
		Status: recordStatus(w.Status, "deleted"), HasSecret: w.Secret != "",
		FailureCount: w.FailureCount, LastStatus: w.LastStatus, LastFiredAt: w.LastFiredAt,
		LastError: w.LastError, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}, nil
}

// CreateWebhook creates a new org webhook (admin only).
func (s *Service) CreateWebhook(ctx context.Context, in apitypes.CreateWebhook) (apitypes.Webhook, error) {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return apitypes.Webhook{}, err
	}
	if err := p.requireOrg(domain.PermOrgManage); err != nil {
		return apitypes.Webhook{}, err
	}
	preset, err := domain.ParseWebhookPreset(in.Preset)
	if err != nil {
		return apitypes.Webhook{}, invalidField("preset", err.Error())
	}
	if err := checkOutboundURL(in.URL, s.allowInsecureWebhooks); err != nil {
		return apitypes.Webhook{}, err
	}
	if preset == domain.PresetCustom {
		if _, err := renderCustomWebhookTemplate(in.Template, notificationContext{Trigger: "webhook.test", Title: "test"}); err != nil {
			return apitypes.Webhook{}, invalidField("template", err.Error())
		}
	}
	var out domain.Webhook
	err = s.withTx(ctx, func(tx Store) error {
		existing, lerr := tx.ListWebhooks(ctx, p.OrgID)
		if lerr != nil {
			return fmt.Errorf("list webhooks: %w", lerr)
		}
		if len(existing) >= domain.MaxWebhooksPerOrg {
			return conflict(fmt.Sprintf("org already has %d webhooks", domain.MaxWebhooksPerOrg),
				"remove an unused webhook before adding another")
		}
		var projID *domain.ID
		if strings.TrimSpace(in.Project) != "" {
			pr, _, perr := s.project(ctx, tx, p, strings.TrimSpace(in.Project))
			if perr != nil {
				return invalidField("project", fmt.Sprintf("no project %q", in.Project))
			}
			projID = &pr.ID
		}
		now := s.now()
		w := domain.Webhook{
			ID: s.ids.New(), OrgID: p.OrgID, ProjectID: projID, CreatedBy: p.Actor.ID,
			Name: strings.TrimSpace(in.Name), URL: strings.TrimSpace(in.URL), Secret: in.Secret,
			Preset: preset, Events: in.Events, Template: in.Template,
			Status: domain.RecordActive, CreatedAt: now, UpdatedAt: now,
		}
		if verr := w.Validate(); verr != nil {
			return verr
		}
		created, cerr := tx.CreateWebhook(ctx, w)
		if cerr != nil {
			return fmt.Errorf("create webhook: %w", cerr)
		}
		out = created
		return s.emit(ctx, tx, p.Actor, p.OrgID, domain.EventWebhookCreated, webhookSubject(out.ID), payload(out.Name, "preset", out.Preset.String()))
	})
	if err != nil {
		return apitypes.Webhook{}, err
	}
	return s.toWireWebhook(ctx, s.store, out)
}

// ListWebhooks returns all non-deleted webhooks in the org (admin only).
func (s *Service) ListWebhooks(ctx context.Context) (apitypes.WebhookList, error) {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return apitypes.WebhookList{}, err
	}
	if err := p.requireOrg(domain.PermOrgManage); err != nil {
		return apitypes.WebhookList{}, err
	}
	rows, err := s.store.ListWebhooks(ctx, p.OrgID)
	if err != nil {
		return apitypes.WebhookList{}, fmt.Errorf("list webhooks: %w", err)
	}
	items := make([]apitypes.Webhook, 0, len(rows))
	for _, w := range rows {
		ww, cerr := s.toWireWebhook(ctx, s.store, w)
		if cerr != nil {
			return apitypes.WebhookList{}, cerr
		}
		items = append(items, ww)
	}
	return apitypes.WebhookList{Items: items}, nil
}

// UpdateWebhook edits a webhook's fields (admin only).
func (s *Service) UpdateWebhook(ctx context.Context, rawID string, in apitypes.UpdateWebhook) (apitypes.Webhook, error) {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return apitypes.Webhook{}, err
	}
	if err := p.requireOrg(domain.PermOrgManage); err != nil {
		return apitypes.Webhook{}, err
	}
	id, err := domain.ParseID(rawID)
	if err != nil {
		return apitypes.Webhook{}, invalidField("id", err.Error())
	}
	var out domain.Webhook
	err = s.withTx(ctx, func(tx Store) error {
		w, gerr := tx.GetWebhook(ctx, p.OrgID, id)
		if gerr != nil {
			if errors.Is(gerr, domain.ErrNotFound) {
				return fmt.Errorf("webhook %s: %w", rawID, domain.ErrNotFound)
			}
			return fmt.Errorf("get webhook: %w", gerr)
		}
		if w.Status <= domain.RecordDeleted {
			return fmt.Errorf("webhook %s: %w", rawID, domain.ErrNotFound)
		}
		prevStatus := w.Status
		prevURL := w.URL
		if in.Name != nil {
			w.Name = strings.TrimSpace(*in.Name)
		}
		if in.URL != nil {
			w.URL = strings.TrimSpace(*in.URL)
			if err := checkOutboundURL(w.URL, s.allowInsecureWebhooks); err != nil {
				return err
			}
		}
		if in.Secret != nil {
			w.Secret = *in.Secret
		}
		if in.Preset != nil && *in.Preset != "" {
			pr, perr := domain.ParseWebhookPreset(*in.Preset)
			if perr != nil {
				return invalidField("preset", perr.Error())
			}
			w.Preset = pr
		}
		if in.Project != nil {
			slug := strings.TrimSpace(*in.Project)
			if slug == "" {
				w.ProjectID = nil
			} else {
				pr, _, perr := s.project(ctx, tx, p, slug)
				if perr != nil {
					return invalidField("project", fmt.Sprintf("no project %q", slug))
				}
				w.ProjectID = &pr.ID
			}
		}
		if in.Events != nil {
			w.Events = in.Events
		}
		if in.Template != nil {
			w.Template = *in.Template
		}
		if in.Status != nil && *in.Status != "" {
			switch *in.Status {
			case "active":
				w.Status = domain.RecordActive
			case "suspended":
				w.Status = domain.RecordSuspended
			default:
				return invalidField("status", "must be active or suspended")
			}
		}
		if (prevStatus != domain.RecordActive && w.Status == domain.RecordActive) || w.URL != prevURL {
			w.FailureCount = 0
			w.LastError = ""
		}
		if verr := w.Validate(); verr != nil {
			return verr
		}
		if w.Preset == domain.PresetCustom {
			if _, err := renderCustomWebhookTemplate(w.Template, notificationContext{Trigger: "webhook.test", Title: "test"}); err != nil {
				return invalidField("template", err.Error())
			}
		}
		w.UpdatedAt = s.now()
		updated, uerr := tx.UpdateWebhook(ctx, w)
		if uerr != nil {
			return fmt.Errorf("update webhook: %w", uerr)
		}
		out = updated
		return s.emit(ctx, tx, p.Actor, p.OrgID, domain.EventWebhookUpdated, webhookSubject(out.ID), payload(out.Name, "preset", out.Preset.String()))
	})
	if err != nil {
		return apitypes.Webhook{}, err
	}
	return s.toWireWebhook(ctx, s.store, out)
}

// DeleteWebhook soft-deletes a webhook (admin only).
func (s *Service) DeleteWebhook(ctx context.Context, rawID string) error {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return err
	}
	if err := p.requireOrg(domain.PermOrgManage); err != nil {
		return err
	}
	id, err := domain.ParseID(rawID)
	if err != nil {
		return invalidField("id", err.Error())
	}
	return s.withTx(ctx, func(tx Store) error {
		w, gerr := tx.GetWebhook(ctx, p.OrgID, id)
		if gerr != nil {
			if errors.Is(gerr, domain.ErrNotFound) {
				return fmt.Errorf("webhook %s: %w", rawID, domain.ErrNotFound)
			}
			return fmt.Errorf("get webhook: %w", gerr)
		}
		if w.Status <= domain.RecordDeleted {
			return fmt.Errorf("webhook %s: %w", rawID, domain.ErrNotFound)
		}
		w.Status = domain.RecordDeleted
		w.UpdatedAt = s.now()
		if _, uerr := tx.UpdateWebhook(ctx, w); uerr != nil {
			return fmt.Errorf("delete webhook: %w", uerr)
		}
		return s.emit(ctx, tx, p.Actor, p.OrgID, domain.EventWebhookDeleted, webhookSubject(w.ID), payload(w.Name, "preset", w.Preset.String()))
	})
}

// TestWebhook fires a synthetic test payload to w and returns the delivery result.
func (s *Service) TestWebhook(ctx context.Context, rawID string) (apitypes.WebhookTestResult, error) {
	p, err := s.userPrincipal(ctx)
	if err != nil {
		return apitypes.WebhookTestResult{}, err
	}
	if err := p.requireOrg(domain.PermOrgManage); err != nil {
		return apitypes.WebhookTestResult{}, err
	}
	id, err := domain.ParseID(rawID)
	if err != nil {
		return apitypes.WebhookTestResult{}, invalidField("id", err.Error())
	}
	w, err := s.store.GetWebhook(ctx, p.OrgID, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return apitypes.WebhookTestResult{}, fmt.Errorf("webhook %s: %w", rawID, domain.ErrNotFound)
		}
		return apitypes.WebhookTestResult{}, fmt.Errorf("get webhook: %w", err)
	}
	if w.Status <= domain.RecordDeleted {
		return apitypes.WebhookTestResult{}, fmt.Errorf("webhook %s: %w", rawID, domain.ErrNotFound)
	}
	nc := notificationContext{
		Trigger:   "webhook.test",
		EventID:   s.ids.New().String(),
		EventType: "webhook.test",
		OrgID:     p.OrgID.String(),
		Title:     "Test webhook from Lorvik",
		Summary:   "Lorvik test webhook delivery",
		URL:       strings.TrimRight(s.publicURL, "/"),
		Timestamp: s.now(),
	}
	start := time.Now()
	statusCode, derr := s.deliverWebhook(ctx, w, nc)
	res := apitypes.WebhookTestResult{
		OK:         derr == nil && statusCode >= 200 && statusCode < 300,
		StatusCode: statusCode,
		DurationMs: time.Since(start).Milliseconds(),
	}
	if derr != nil {
		res.Error = derr.Error()
	}
	return res, nil
}
