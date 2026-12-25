package server

import (
	"net/http"
	"slices"
	"testing"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func TestGitMetadataAndFileOverlaps(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	c1 := e.newCard(agentSecret, apitypes.CreateCard{
		Title:  "Auth refactor",
		Status: "ready",
		Git: &apitypes.GitInfo{
			BaseCommit:   "1111111",
			HeadCommit:   "2222222",
			CommitCount:  2,
			Additions:    45,
			Deletions:    12,
			FilesTouched: []string{"internal/server/auth.go", "internal/server/api.go"},
			Links:        []apitypes.ExternalLink{{Kind: "review", URL: "https://example.com/pr/1", Label: "PR #1"}},
		},
	})
	if c1.Git == nil || c1.Git.CommitCount != 2 || len(c1.Git.Links) != 1 {
		t.Fatalf("created card git = %+v", c1.Git)
	}

	// A second open card touching auth.go triggers file_overlaps on GET /cards/{n}.
	c2 := e.newCard(agentSecret, apitypes.CreateCard{
		Title:  "Token audit",
		Status: "ready",
		Git: &apitypes.GitInfo{
			FilesTouched: []string{"internal/server/auth.go", "internal/server/svc_tokens.go"},
		},
	})
	detail := e.show(agentSecret, c1.Number)
	if len(detail.FileOverlaps) != 1 || detail.FileOverlaps[0].Card != c2.Number || !slices.Equal(detail.FileOverlaps[0].Files, []string{"internal/server/auth.go"}) {
		t.Fatalf("file_overlaps = %+v, want overlap with #%d on internal/server/auth.go", detail.FileOverlaps, c2.Number)
	}

	// Transition can update git metadata, and empty GitInfo on PATCH clears it.
	e.claim(agentSecret, c1.Number)
	done := e.move(agentSecret, c1.Number, apitypes.TransitionCard{
		Status: "done",
		Git: &apitypes.GitInfo{
			HeadCommit:  "3333333",
			CommitCount: 3,
			Additions:   60,
			Deletions:   15,
		},
	})
	if done.Git == nil || done.Git.HeadCommit != "3333333" || done.Git.CommitCount != 3 {
		t.Fatalf("done card git = %+v", done.Git)
	}

	cleared := call[apitypes.Card](e, userSecret, http.MethodPatch, cardPathOf(c2.Number, ""),
		apitypes.UpdateCard{Version: c2.Version, Git: &apitypes.GitInfo{}}, http.StatusOK)
	if cleared.Git != nil {
		t.Fatalf("expected cleared git, got %+v", cleared.Git)
	}
}

func TestFixesLinkToClosedStory(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	s := e.story("Shipped Feature")
	ch := e.child(s.Number, "build it")
	e.finish(ch.Number)
	e.move(userSecret, s.Number, apitypes.TransitionCard{Status: "done", Fold: &apitypes.Fold{None: true}})

	bug := e.readyCard(agentSecret, "Fix edge case in shipped feature")
	linked := call[apitypes.Card](e, agentSecret, http.MethodPost, cardPathOf(bug.Number, "/links"),
		apitypes.LinkCards{Kind: "fixes", To: s.Number}, http.StatusOK)

	if len(linked.Links) != 1 || linked.Links[0].Kind != "fixes" || linked.Links[0].Number != s.Number || linked.Links[0].Direction != "out" {
		t.Fatalf("bug links = %+v", linked.Links)
	}
	// Closed story stays done and sees the incoming fixes link.
	storyAfter := e.show(userSecret, s.Number)
	if storyAfter.Status != "done" {
		t.Fatalf("story status = %s, want done", storyAfter.Status)
	}
	if len(storyAfter.Links) != 1 || storyAfter.Links[0].Kind != "fixes" || storyAfter.Links[0].Direction != "in" {
		t.Fatalf("story links = %+v", storyAfter.Links)
	}

	// Unlinking fixes works cleanly.
	if rec := e.do(agentSecret, http.MethodDelete, cardPathOf(bug.Number, "/links/fixes/1"), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE fixes link = %d: %s", rec.Code, rec.Body)
	}
	if after := e.show(agentSecret, bug.Number); len(after.Links) != 0 {
		t.Fatalf("links after unlink = %+v", after.Links)
	}
}
