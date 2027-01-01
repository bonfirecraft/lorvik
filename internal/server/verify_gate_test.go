package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func TestStoryVerifyGateLifecycle(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// Verify outside a story is rejected.
	e.problem(agentSecret, http.MethodPost, "/projects/lorvik/cards",
		apitypes.CreateCard{Title: "bad verify", Status: "ready", Verify: true}, http.StatusUnprocessableEntity)

	s := e.story("Checkout")
	t1 := e.child(s.Number, "implement checkout")
	t2 := e.child(s.Number, "add tests")
	v := e.newCard(agentSecret, apitypes.CreateCard{Title: "Verify Checkout", Parent: &s.Number, Status: "ready", Verify: true})
	if !v.Verify {
		t.Fatalf("verify card = %+v, want Verify=true", v)
	}

	// Only one open verify task per story.
	e.problem(agentSecret, http.MethodPost, "/projects/lorvik/cards",
		apitypes.CreateCard{Title: "second verify", Parent: &s.Number, Status: "ready", Verify: true}, http.StatusConflict)

	// Cannot claim or start verify while siblings are open.
	prob := e.problem(agentSecret, http.MethodPost, cardPathOf(v.Number, "/claim"), apitypes.ClaimCard{}, http.StatusConflict)
	if !strings.Contains(prob.Detail, "#") {
		t.Errorf("verify claim conflict = %q, want sibling card numbers", prob.Detail)
	}

	// NextReady returns regular siblings, never the gated verify task.
	next1 := call[apitypes.Card](e, agentSecret, http.MethodGet, "/projects/lorvik/cards/next", nil, http.StatusOK)
	if next1.Number == v.Number {
		t.Fatalf("next returned verify task #%d while siblings are open", v.Number)
	}

	// Finish both siblings; now next offers the verify gate and claiming it succeeds.
	e.finish(t1.Number)
	e.finish(t2.Number)

	nextGate := call[apitypes.Card](e, agentSecret, http.MethodGet, "/projects/lorvik/cards/next", nil, http.StatusOK)
	if nextGate.Number != v.Number {
		t.Fatalf("next after siblings closed = #%d, want verify gate #%d", nextGate.Number, v.Number)
	}
	claimed := e.claim(agentSecret, v.Number)
	if claimed.Status != "working" || !claimed.Verify {
		t.Fatalf("claimed verify gate = %+v", claimed)
	}
	e.move(agentSecret, v.Number, apitypes.TransitionCard{Status: "done"})

	// Add a replacement open verify task; reopening the closed one must fail with 409.
	v2 := e.newCard(agentSecret, apitypes.CreateCard{Title: "Verify Checkout 2", Parent: &s.Number, Status: "ready", Verify: true})
	vClosed := call[apitypes.Card](e, userSecret, http.MethodGet, cardPathOf(v.Number, ""), nil, http.StatusOK)
	e.problem(userSecret, http.MethodPost, cardPathOf(v.Number, "/transition"),
		apitypes.TransitionCard{Version: vClosed.Version, Status: "ready"}, http.StatusConflict)

	// Moving an open verify task from another story into s (which already has open v2) must fail with 409.
	s2 := e.story("Other Story")
	vOther := e.newCard(agentSecret, apitypes.CreateCard{Title: "Verify Other", Parent: &s2.Number, Status: "ready", Verify: true})
	e.problem(userSecret, http.MethodPatch, cardPathOf(vOther.Number, ""),
		apitypes.UpdateCard{Version: vOther.Version, Parent: &s.Number}, http.StatusConflict)
	_ = v2
}
