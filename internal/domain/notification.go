package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Notification limits.
const (
	MaxWebhooksPerOrg       = 50
	MaxWebhookTemplateBytes = 16 << 10
	MaxPushSubsPerUser      = 10
)

// ValidWebhookTriggers lists the semantic event triggers a webhook can subscribe to.
var ValidWebhookTriggers = []string{
	"question.asked",
	"decision.proposed",
	"card.answered",
	"decision.settled",
	"card.done",
	"claim.expired",
	"agent.join_requested",
	"*",
}

// Webhook is an outbound HTTP notification target configured by an org admin.
type Webhook struct {
	ID           ID
	OrgID        ID
	ProjectID    *ID
	CreatedBy    ID
	Name         string
	URL          string
	Secret       string
	Preset       WebhookPreset
	Events       []string
	Template     string
	Status       RecordStatus
	FailureCount int
	LastStatus   int
	LastFiredAt  *time.Time
	LastError    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Validate checks a webhook's fields.
func (w Webhook) Validate() error {
	var errs []error
	if strings.TrimSpace(w.Name) == "" || len(w.Name) > 120 {
		errs = append(errs, invalid("name", "must be 1 to 120 characters"))
	}
	if err := validateHTTPURL("url", w.URL, 1000); err != nil {
		errs = append(errs, err)
	}
	if !webhookPresets.valid(w.Preset) {
		errs = append(errs, invalid("preset", "must be one of: "+joinLabels(webhookPresets.labels)))
	}
	if len(w.Events) == 0 {
		errs = append(errs, invalid("events", "at least one trigger is required"))
	}
	for _, ev := range w.Events {
		if !slices.Contains(ValidWebhookTriggers, ev) {
			errs = append(errs, invalid("events", "unknown trigger "+ev))
			break
		}
	}
	if w.Preset == PresetCustom && strings.TrimSpace(w.Template) == "" {
		errs = append(errs, invalid("template", "required for custom preset"))
	}
	if len(w.Template) > MaxWebhookTemplateBytes {
		errs = append(errs, invalid("template", "at most 16 KiB"))
	}
	return errors.Join(errs...)
}

// MatchesTrigger reports whether w subscribes to trigger.
func (w Webhook) MatchesTrigger(trigger string) bool {
	return slices.Contains(w.Events, "*") || slices.Contains(w.Events, trigger)
}

// ServerKey is a named keypair persisted in server_keys (such as the VAPID key).
type ServerKey struct {
	Name       string
	PublicKey  string
	PrivateKey string
	CreatedAt  time.Time
}

// PushSubscription is a browser Web Push registration (RFC 8291/8292).
type PushSubscription struct {
	ID        ID
	OrgID     ID
	UserID    ID
	Endpoint  string
	P256DH    string
	Auth      string
	CreatedAt time.Time
}

// Validate checks a push subscription's endpoint and key material.
func (p PushSubscription) Validate() error {
	var errs []error
	if err := validateHTTPURL("endpoint", p.Endpoint, 2000); err != nil {
		errs = append(errs, err)
	}
	if strings.TrimSpace(p.P256DH) == "" || len(p.P256DH) > 300 {
		errs = append(errs, invalid("p256dh", "required"))
	}
	if strings.TrimSpace(p.Auth) == "" || len(p.Auth) > 120 {
		errs = append(errs, invalid("auth", "required"))
	}
	return errors.Join(errs...)
}
