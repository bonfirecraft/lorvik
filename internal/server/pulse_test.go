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
	if len(pulse.ThrashingCards) == 0 || pulse.ThrashingCards[0].Number != t1.Number {
		t.Errorf("thrashing = %+v, want #%d", pulse.ThrashingCards, t1.Number)
	}
	if len(pulse.ActorScorecard) == 0 {
		t.Errorf("expected non-empty actor scorecard")
	}
	if len(pulse.StoryTimelines) == 0 || !pulse.StoryTimelines[0].HasVerify {
		t.Errorf("story timelines = %+v, want timeline with HasVerify=true", pulse.StoryTimelines)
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
