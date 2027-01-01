package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/domain"
)

func TestPulseAnalytics(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	s := e.story("Analytics Story")
	t1 := e.child(s.Number, "task one")
	e.newCard(agentSecret, apitypes.CreateCard{Title: "verify", Parent: &s.Number, Status: "ready", Verify: true})

	// Claim and finish task one after advancing clock.
	e.claim(agentSecret, t1.Number)
	e.advance(2 * time.Hour)
	e.move(agentSecret, t1.Number, apitypes.TransitionCard{Status: "done"})

	// Ask and answer a question.
	q := e.newCard(agentSecret, apitypes.CreateCard{Kind: "question", Title: "Which metric?"})
	e.advance(30 * time.Minute)
	call[apitypes.Card](e, userSecret, http.MethodPost, cardPathOf(q.Number, "/answer"),
		apitypes.AnswerCard{Version: q.Version, Answer: "Cycle time"}, http.StatusOK)

	// Reopen task one twice to trigger thrashing radar.
	e.move(userSecret, t1.Number, apitypes.TransitionCard{Status: "ready"})
	e.claim(agentSecret, t1.Number)
	e.move(agentSecret, t1.Number, apitypes.TransitionCard{Status: "done"})
	e.move(userSecret, t1.Number, apitypes.TransitionCard{Status: "ready"})

	pulse := call[apitypes.Pulse](e, userSecret, http.MethodGet, "/pulse?project=lorvik&window=7d", nil, http.StatusOK)
	if pulse.Window != "7d" || pulse.Project != "lorvik" {
		t.Fatalf("pulse header = %+v", pulse)
	}
	if pulse.Summary.CardsCompleted < 2 || pulse.Summary.ReopenCount < 2 {
		t.Errorf("summary = %+v, want >=2 completed and >=2 reopens", pulse.Summary)
	}
	if len(pulse.DailyActivity) != 7 {
		t.Errorf("len(DailyActivity) = %d, want 7", len(pulse.DailyActivity))
	}
	if len(pulse.Projects) != 1 || pulse.Projects[0].Slug != "lorvik" {
		t.Errorf("Projects = %+v, want lorvik row", pulse.Projects)
	}
	if len(pulse.ThrashingCards) == 0 || pulse.ThrashingCards[0].Number != t1.Number {
		t.Errorf("thrashing = %+v, want #%d", pulse.ThrashingCards, t1.Number)
	}
	if len(pulse.ActorScorecard) == 0 {
		t.Errorf("expected non-empty actor scorecard")
	}
	if len(pulse.StoryTimelines) == 0 || !pulse.StoryTimelines[0].HasVerify {
		t.Errorf("story timelines = %+v, want timeline with HasVerify=true", pulse.StoryTimelines)
	}
	if pulse.StoryTimelines[0].TotalChildren != 1 {
		t.Errorf("story TotalChildren = %d, want 1 (excluding verify)", pulse.StoryTimelines[0].TotalChildren)
	}
}

func TestPulseFlowAccuracyReopenCreditAndStalledClaims(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// Parked backlog card must not inflate WaitingSharePct.
	e.newCard(agentSecret, apitypes.CreateCard{Title: "Parked idea", Status: "backlog"})
	e.advance(24 * time.Hour)

	// Ready question accumulates into BlockedSharePct (awaiting human), not WaitingSharePct.
	q := e.newCard(agentSecret, apitypes.CreateCard{Kind: "question", Title: "Needs owner"})
	e.advance(2 * time.Hour)
	call[apitypes.Card](e, userSecret, http.MethodPost, cardPathOf(q.Number, "/answer"),
		apitypes.AnswerCard{Version: q.Version, Answer: "Go ahead"}, http.StatusOK)

	// Check flow shares before any task sits in ready: 24h backlog must add 0, 2h question must be 100% blocked.
	early := call[apitypes.Pulse](e, userSecret, http.MethodGet, "/pulse?project=lorvik&window=7d", nil, http.StatusOK)
	if early.Summary.WaitingSharePct != 0 {
		t.Errorf("early WaitingSharePct = %.1f, want 0 (backlog excluded and question is blocked)", early.Summary.WaitingSharePct)
	}
	if early.Summary.BlockedSharePct != 100 {
		t.Errorf("early BlockedSharePct = %.1f, want 100 from awaiting-human question", early.Summary.BlockedSharePct)
	}

	// Task completed by agent and reopened by human reviewer credits the agent.
	t1 := e.newCard(agentSecret, apitypes.CreateCard{Title: "Implement parser", Status: "ready"})
	e.claim(agentSecret, t1.Number)
	e.advance(1 * time.Hour)
	e.move(agentSecret, t1.Number, apitypes.TransitionCard{Status: "done"})
	e.move(userSecret, t1.Number, apitypes.TransitionCard{Status: "ready"})

	// Live claim held longer than 2h appears in StalledClaimCards.
	t2 := e.newCard(agentSecret, apitypes.CreateCard{Title: "Stalled refactor", Status: "ready"})
	call[apitypes.Card](e, agentSecret, http.MethodPost, cardPathOf(t2.Number, "/claim"),
		apitypes.ClaimCard{Version: t2.Version, Lease: "6h"}, http.StatusOK)
	e.advance(3 * time.Hour)

	pulse := call[apitypes.Pulse](e, userSecret, http.MethodGet, "/pulse?project=lorvik&window=7d", nil, http.StatusOK)
	if len(pulse.StalledClaimCards) != 1 || pulse.StalledClaimCards[0].Number != t2.Number {
		t.Fatalf("StalledClaimCards = %+v, want #%d", pulse.StalledClaimCards, t2.Number)
	}
	var agentReopened, userReopened int
	for _, ac := range pulse.ActorScorecard {
		if ac.Actor.Kind == "agent" {
			agentReopened = ac.Reopened
		}
		if ac.Actor.Kind == "user" {
			userReopened = ac.Reopened
		}
	}
	if agentReopened != 1 || userReopened != 0 {
		t.Errorf("reopened credit agent=%d user=%d, want agent=1 user=0", agentReopened, userReopened)
	}
}

func TestPulsePaginatesBackwardsPastOldOrgEvents(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// Seed >2,000 old events before advancing 10 days (>7d window, <30d token TTL) so forward pagination would miss recent work.
	for range 2100 {
		ev, err := domain.NewEvent(e.ids.New(), e.org.ID, &e.proj.ID, domain.EventCardComment, e.agent,
			domain.Subject{Type: domain.SubjectCard, ID: 1, Number: 1}, map[string]any{"title": "old"})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.fs.AppendEvent(t.Context(), ev); err != nil {
			t.Fatal(err)
		}
	}
	e.advance(10 * 24 * time.Hour)

	c := e.newCard(agentSecret, apitypes.CreateCard{Title: "Recent task", Status: "ready"})
	e.claim(agentSecret, c.Number)
	e.advance(time.Hour)
	e.move(agentSecret, c.Number, apitypes.TransitionCard{Status: "done"})

	pulse := call[apitypes.Pulse](e, userSecret, http.MethodGet, "/pulse?project=lorvik&window=7d", nil, http.StatusOK)
	if pulse.Summary.CardsCompleted != 1 {
		t.Fatalf("CardsCompleted = %d after >2,000 old events, want 1", pulse.Summary.CardsCompleted)
	}
}

func TestPulseLeadingEdgeBucketsAndReopenAttribution(t *testing.T) {
	t.Parallel()

	t.Run("leading edge events stay in daily_activity sums", func(t *testing.T) {
		t.Parallel()
		for _, win := range []struct {
			name string
			dur  time.Duration
			want int
		}{
			{"24h", 24 * time.Hour, 12},
			{"7d", 7 * 24 * time.Hour, 7},
			{"30d", 30 * 24 * time.Hour, 30},
			{"90d", 90 * 24 * time.Hour, 13},
		} {
			e := newEnv(t)
			userTok := "lvk_u_pulse_long"
			e.seedToken(userTok, e.user, domain.ScopeWrite, t0.Add(365*24*time.Hour))
			t1 := e.newCard(agentSecret, apitypes.CreateCard{Title: "Edge task", Status: "ready"})
			e.claim(agentSecret, t1.Number)
			e.move(agentSecret, t1.Number, apitypes.TransitionCard{Status: "done"})
			e.newCard(agentSecret, apitypes.CreateCard{Kind: "question", Title: "Edge question"})

			// Move near the very start of the rolling window (10m inside since).
			e.advance(win.dur - 10*time.Minute)
			pulse := call[apitypes.Pulse](e, userTok, http.MethodGet, "/pulse?project=lorvik&window="+win.name, nil, http.StatusOK)
			if len(pulse.DailyActivity) != win.want {
				t.Fatalf("window=%s len(DailyActivity)=%d, want %d", win.name, len(pulse.DailyActivity), win.want)
			}
			var sumDone, sumAsks int
			for _, d := range pulse.DailyActivity {
				sumDone += d.Completed
				sumAsks += d.HumanAsks
			}
			if sumDone != pulse.Summary.CardsCompleted || sumDone != 1 {
				t.Errorf("window=%s sumDone=%d summary=%d, want 1", win.name, sumDone, pulse.Summary.CardsCompleted)
			}
			if sumAsks != pulse.Summary.HumanAttentionEvents || sumAsks != 1 {
				t.Errorf("window=%s sumAsks=%d summary=%d, want 1", win.name, sumAsks, pulse.Summary.HumanAttentionEvents)
			}
		}
	})

	t.Run("reopen credits last closer only and skips unknown prior closer", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		// Tie event snowflake timestamps to e.clock so events after e.advance(8d)
		// fall inside the 7d window while earlier closes remain outside it.
		clockIDs, err := domain.NewIDGen(2, e.clock)
		if err != nil {
			t.Fatal(err)
		}
		e.svc.ids = clockIDs

		// Card closed by agent outside the 7d window, reopened inside it.
		oldCard := e.newCard(userSecret, apitypes.CreateCard{Title: "Old closed task", Status: "ready"})
		e.claim(agentSecret, oldCard.Number)
		e.move(agentSecret, oldCard.Number, apitypes.TransitionCard{Status: "done"})
		e.advance(8 * 24 * time.Hour)
		e.move(userSecret, oldCard.Number, apitypes.TransitionCard{Status: "ready"})

		// Agent claims and releases, user drops, user reopens: agent must not be blamed.
		dropped := e.newCard(agentSecret, apitypes.CreateCard{Title: "Abandoned task", Status: "ready"})
		e.claim(agentSecret, dropped.Number)
		call[apitypes.Card](e, agentSecret, http.MethodPost, cardPathOf(dropped.Number, "/release"), map[string]any{}, http.StatusOK)
		e.move(userSecret, dropped.Number, apitypes.TransitionCard{Status: "dropped", DropReason: "obsolete"})
		e.move(userSecret, dropped.Number, apitypes.TransitionCard{Status: "ready"})

		pulse := call[apitypes.Pulse](e, userSecret, http.MethodGet, "/pulse?project=lorvik&window=7d", nil, http.StatusOK)
		if pulse.Summary.ReopenCount != 2 {
			t.Fatalf("ReopenCount = %d, want 2", pulse.Summary.ReopenCount)
		}
		var agentReopened, userReopened int
		for _, ac := range pulse.ActorScorecard {
			if ac.Actor.Kind == "agent" {
				agentReopened = ac.Reopened
			}
			if ac.Actor.Kind == "user" {
				userReopened = ac.Reopened
			}
		}
		if agentReopened != 0 || userReopened != 1 {
			t.Errorf("reopened agent=%d user=%d, want agent=0 user=1", agentReopened, userReopened)
		}
	})
}
