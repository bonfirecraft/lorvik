package cli

import (
	"net/http"
	"strings"
	"testing"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func TestPulseAndWebhookCommands(t *testing.T) {
	t.Parallel()
	srv := serve(t, map[string]http.HandlerFunc{
		"GET /api/v1/pulse": reply(200, apitypes.Pulse{
			Window:  "7d",
			Project: "demo",
			Summary: apitypes.PulseSummary{CardsCompleted: 8, StoriesCompleted: 2, MedianCycleHours: 3.5, ActiveSharePct: 60, WaitingSharePct: 25, BlockedSharePct: 15},
			ThrashingCards: []apitypes.ThrashingCard{
				{Project: "demo", Number: 12, Title: "Flaky test", Status: "working", Reason: "2 reopen(s)"},
			},
		}),
		"POST /api/v1/webhooks":           reply(201, apitypes.Webhook{ID: "7001", Name: "ops", Preset: "slack", Status: "active", URL: "https://hooks.slack.com/x", Events: []string{"question.asked"}}),
		"GET /api/v1/webhooks":            reply(200, apitypes.WebhookList{Items: []apitypes.Webhook{{ID: "7001", Name: "ops", Preset: "slack", Status: "active", Events: []string{"question.asked"}}}}),
		"POST /api/v1/webhooks/7001/test": reply(200, apitypes.WebhookTestResult{OK: true, StatusCode: 200, DurationMs: 42}),
		"DELETE /api/v1/webhooks/7001":    reply(204, nil),
	})
	h := newHarness(t, srv)

	if err := h.run(t, "-p", "demo", "pulse", "--window", "7d"); err != nil {
		t.Fatalf("pulse: %v", err)
	}
	if !strings.Contains(h.out.String(), "completed: 8 cards") || !strings.Contains(h.out.String(), "#12") {
		t.Errorf("pulse out = %q", h.out.String())
	}

	if err := h.run(t, "webhook", "create", "--name", "ops", "--url", "https://hooks.slack.com/x", "--preset", "slack"); err != nil {
		t.Fatalf("webhook create: %v", err)
	}
	if err := h.run(t, "webhook", "ls"); err != nil {
		t.Fatalf("webhook ls: %v", err)
	}
	if err := h.run(t, "webhook", "test", "7001"); err != nil {
		t.Fatalf("webhook test: %v", err)
	}
	if !strings.Contains(h.out.String(), "OK  http=200") {
		t.Errorf("webhook test out = %q", h.out.String())
	}
	if err := h.run(t, "webhook", "rm", "7001"); err != nil {
		t.Fatalf("webhook rm: %v", err)
	}
}
