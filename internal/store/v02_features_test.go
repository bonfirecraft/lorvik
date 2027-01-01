//go:build integration

package store

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/bonfirecraft/lorvik/internal/domain"
	"github.com/bonfirecraft/lorvik/internal/query"
)

func TestCardVerifyGitAndListRoundTrip(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	story := e.card(t, func(c *domain.Card) {
		c.Kind = domain.KindStory
		c.Title = "Git & Verify Story"
	})

	gitIn := &domain.GitInfo{
		BaseCommit:   "111111111111",
		HeadCommit:   "222222222222",
		CommitCount:  3,
		Additions:    42,
		Deletions:    7,
		FilesTouched: []string{"internal/server/auth.go", "internal/store/cards.go"},
		Links: []domain.ExternalLink{
			{Kind: "review", URL: "https://example.com/pr/9", Label: "PR #9"},
			{Kind: "ci", URL: "https://ci.example.com/run/4"},
		},
	}

	task := e.card(t, func(c *domain.Card) {
		c.ParentID = &story.ID
		c.Title = "Verify gate"
		c.Verify = true
		c.AttachmentCount = 2
		c.Git = gitIn
	})

	got, err := e.st.GetCard(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if !got.Verify || got.AttachmentCount != 2 || got.Git == nil {
		t.Fatalf("GetCard fields = verify:%v atts:%d git:%+v", got.Verify, got.AttachmentCount, got.Git)
	}
	if got.Git.BaseCommit != gitIn.BaseCommit || got.Git.HeadCommit != gitIn.HeadCommit ||
		got.Git.CommitCount != 3 || got.Git.Additions != 42 || got.Git.Deletions != 7 ||
		!slices.Equal(got.Git.FilesTouched, gitIn.FilesTouched) || len(got.Git.Links) != 2 {
		t.Fatalf("GetCard git mismatch: got=%+v want=%+v", got.Git, gitIn)
	}

	// GetCards uses the SQLite override column list; verify all new columns scan cleanly.
	batch, err := e.st.GetCards(ctx, []domain.ID{task.ID})
	if err != nil {
		t.Fatalf("GetCards: %v", err)
	}
	if len(batch) != 1 || !batch[0].Verify || batch[0].AttachmentCount != 2 || batch[0].Git == nil || batch[0].Git.HeadCommit != gitIn.HeadCommit {
		t.Fatalf("GetCards = %+v", batch)
	}

	// ListCards (unranked and FTS-ranked) uses pgx.RowToStructByNameLax[sqlcgen.Card]; verify all new columns scan cleanly.
	listed, _, err := e.st.ListCards(ctx, e.project.ID, query.CardFilter{ParentID: &story.ID, Page: query.Page{Limit: 10}})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	if len(listed) != 1 || !listed[0].Verify || listed[0].AttachmentCount != 2 || listed[0].Git == nil {
		t.Fatalf("ListCards = %+v", listed)
	}
	ranked, _, err := e.st.ListCards(ctx, e.project.ID, query.CardFilter{ParentID: &story.ID, Query: "Verify gate", Page: query.Page{Limit: 10}})
	if err != nil {
		t.Fatalf("ListCards FTS: %v", err)
	}
	if len(ranked) != 1 || !ranked[0].Verify || ranked[0].AttachmentCount != 2 || ranked[0].Git == nil {
		t.Fatalf("ListCards FTS = %+v", ranked)
	}

	// Clearing Git writes NULL and reads back nil.
	got.Git = nil
	got.UpdatedAt = t0.Add(time.Minute)
	updated, err := e.st.UpdateCard(ctx, got, got.Version)
	if err != nil {
		t.Fatalf("UpdateCard clear git: %v", err)
	}
	if updated.Git != nil {
		t.Fatalf("expected nil git after clear, got %+v", updated.Git)
	}
}

func TestVerifySiblingBarrierSQL(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	story := e.card(t, func(c *domain.Card) {
		c.Kind = domain.KindStory
		c.Title = "Story with verify gate"
	})

	t1 := e.card(t, func(c *domain.Card) {
		c.ParentID = &story.ID
		c.Title = "Sibling task"
		c.Lane = "db"
		c.Priority = domain.PriorityNormal
	})
	verify := e.card(t, func(c *domain.Card) {
		c.ParentID = &story.ID
		c.Title = "Verify gate"
		c.Lane = "db"
		c.Priority = domain.PriorityUrgent
		c.Verify = true
	})

	// NextReady must skip urgent verify task while non-verify sibling is open.
	next, err := e.st.NextReady(ctx, e.project.ID, e.agent, t0)
	if err != nil {
		t.Fatalf("NextReady with open sibling: %v", err)
	}
	if next.ID != t1.ID {
		t.Fatalf("NextReady returned #%d (verify=%v), want sibling #%d", next.Number, next.Verify, t1.Number)
	}

	// CountOnBusyLanes must also exclude verify while sibling is open.
	if err := e.st.InsertLock(ctx, domain.Lock{
		ID: gen.New(), OrgID: e.org.ID, Name: "db", Holder: e.user,
		Purpose: "migration", AcquiredAt: t0, ExpiresAt: t0.Add(10 * time.Minute),
	}); err != nil {
		t.Fatalf("InsertLock: %v", err)
	}
	busyCounts, err := e.st.CountOnBusyLanes(ctx, e.project.ID, e.agent, t0)
	if err != nil {
		t.Fatalf("CountOnBusyLanes: %v", err)
	}
	if len(busyCounts) != 1 || busyCounts[0].Lane != "db" || busyCounts[0].Cards != 1 {
		t.Fatalf("CountOnBusyLanes with open sibling = %+v, want [{db 1}] (verify excluded)", busyCounts)
	}

	// Close sibling; verify now counts on busy lane and becomes NextReady once lock expires.
	closedAt := t0.Add(time.Minute)
	t1.Status = domain.StatusDone
	t1.ClosedAt = &closedAt
	t1.UpdatedAt = closedAt
	if _, err := e.st.UpdateCard(ctx, t1, t1.Version); err != nil {
		t.Fatalf("close sibling: %v", err)
	}
	nextAfter, err := e.st.NextReady(ctx, e.project.ID, e.agent, t0.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("NextReady after sibling done: %v", err)
	}
	if nextAfter.ID != verify.ID {
		t.Fatalf("NextReady after sibling done = #%d, want verify gate #%d", nextAfter.Number, verify.Number)
	}
}

func TestFixesLinkSQL(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	story := e.card(t, func(c *domain.Card) {
		c.Kind = domain.KindStory
		c.Status = domain.StatusDone
		closed := t0
		c.ClosedAt = &closed
	})
	bug := e.card(t, func(c *domain.Card) {
		c.Title = "Post-delivery regression"
	})

	if err := e.st.AddCardLink(ctx, domain.CardLink{
		FromCardID: bug.ID, ToCardID: story.ID, Kind: domain.LinkFixes,
		CreatedBy: e.user, CreatedAt: t0,
	}); err != nil {
		t.Fatalf("AddCardLink fixes: %v", err)
	}

	links, err := e.st.ListCardLinks(ctx, story.ID)
	if err != nil {
		t.Fatalf("ListCardLinks: %v", err)
	}
	if len(links) != 1 || links[0].Kind != domain.LinkFixes || links[0].FromCardID != bug.ID {
		t.Fatalf("ListCardLinks = %+v", links)
	}

	projLinks, _, err := e.st.ListProjectLinks(ctx, e.project.ID, []domain.ID{e.project.ID}, 10, nil)
	if err != nil {
		t.Fatalf("ListProjectLinks: %v", err)
	}
	if len(projLinks) != 1 || projLinks[0].Kind != domain.LinkFixes {
		t.Fatalf("ListProjectLinks = %+v", projLinks)
	}

	if err := e.st.RemoveCardLink(ctx, bug.ID, story.ID, domain.LinkFixes); err != nil {
		t.Fatalf("RemoveCardLink fixes: %v", err)
	}
}

func TestAttachmentsStoreCRUD(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	card := e.card(t, nil)
	payload := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}

	meta, err := e.st.CreateAttachment(ctx, domain.Attachment{
		ID: gen.New(), OrgID: e.org.ID, ProjectID: e.project.ID, CardID: card.ID,
		CreatedBy: e.agent, FileName: "screen.png", MimeType: "image/png",
		ByteSize: len(payload), Data: payload, CreatedAt: t0,
	})
	if err != nil {
		t.Fatalf("CreateAttachment: %v", err)
	}
	if len(meta.Data) != 0 || meta.FileName != "screen.png" || meta.MimeType != "image/png" {
		t.Fatalf("CreateAttachment meta = %+v", meta)
	}

	count, err := e.st.CountAttachments(ctx, card.ID)
	if err != nil || count != 1 {
		t.Fatalf("CountAttachments = %d, err=%v", count, err)
	}

	list, err := e.st.ListAttachmentsMeta(ctx, card.ID)
	if err != nil || len(list) != 1 || len(list[0].Data) != 0 {
		t.Fatalf("ListAttachmentsMeta = %+v, err=%v", list, err)
	}

	full, err := e.st.GetAttachment(ctx, card.ID, meta.ID)
	if err != nil {
		t.Fatalf("GetAttachment: %v", err)
	}
	if !bytes.Equal(full.Data, payload) {
		t.Fatalf("GetAttachment bytes mismatch: got %x want %x", full.Data, payload)
	}

	if err := e.st.DeleteAttachment(ctx, card.ID, meta.ID); err != nil {
		t.Fatalf("DeleteAttachment: %v", err)
	}
	if _, err := e.st.GetAttachment(ctx, card.ID, meta.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetAttachment after delete = %v, want ErrNotFound", err)
	}
}

func TestNotificationsStoreCRUD(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	// Webhooks CRUD + RecordWebhookDelivery auto-suspend visibility.
	w, err := e.st.CreateWebhook(ctx, domain.Webhook{
		ID: gen.New(), OrgID: e.org.ID, ProjectID: &e.project.ID, CreatedBy: e.user.ID,
		Name: "slack-ops", URL: "https://hooks.slack.com/services/a/b/c", Secret: "s3cr3t",
		Preset: domain.PresetSlack, Events: []string{"question.asked", "decision.proposed"},
		Template: "", Status: domain.RecordActive, CreatedAt: t0, UpdatedAt: t0,
	})
	if err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}
	gotW, err := e.st.GetWebhook(ctx, e.org.ID, w.ID)
	if err != nil || gotW.Name != "slack-ops" || gotW.Preset != domain.PresetSlack || len(gotW.Events) != 2 {
		t.Fatalf("GetWebhook = %+v, err=%v", gotW, err)
	}
	gotW.Name = "slack-updated"
	gotW.UpdatedAt = t0.Add(time.Minute)
	if _, err := e.st.UpdateWebhook(ctx, gotW); err != nil {
		t.Fatalf("UpdateWebhook: %v", err)
	}
	if err := e.st.RecordWebhookDelivery(ctx, e.org.ID, w.ID, 10, 502, t0.Add(2*time.Minute), "HTTP 502", domain.RecordSuspended, t0.Add(2*time.Minute)); err != nil {
		t.Fatalf("RecordWebhookDelivery: %v", err)
	}
	active, err := e.st.ListActiveWebhooks(ctx, e.org.ID)
	if err != nil || len(active) != 0 {
		t.Fatalf("ListActiveWebhooks after suspend = %+v, err=%v", active, err)
	}
	all, err := e.st.ListWebhooks(ctx, e.org.ID)
	if err != nil || len(all) != 1 || all[0].FailureCount != 10 || all[0].LastError != "HTTP 502" {
		t.Fatalf("ListWebhooks = %+v, err=%v", all, err)
	}

	// Server keys ON CONFLICT DO NOTHING idempotency (unique name per test via org id).
	keyName := "vapid-" + e.org.ID.String()
	k1, err := e.st.GetOrPutServerKey(ctx, domain.ServerKey{Name: keyName, PublicKey: "pub1", PrivateKey: "priv1", CreatedAt: t0})
	if err != nil || k1.PublicKey != "pub1" {
		t.Fatalf("GetOrPutServerKey first = %+v, err=%v", k1, err)
	}
	k2, err := e.st.GetOrPutServerKey(ctx, domain.ServerKey{Name: keyName, PublicKey: "pub2", PrivateKey: "priv2", CreatedAt: t0.Add(time.Minute)})
	if err != nil || k2.PublicKey != "pub1" || k2.PrivateKey != "priv1" {
		t.Fatalf("GetOrPutServerKey conflict = %+v, err=%v (want pub1/priv1)", k2, err)
	}

	// Push subscriptions CRUD + prune by endpoint.
	sub1, err := e.st.CreatePushSubscription(ctx, domain.PushSubscription{
		ID: gen.New(), OrgID: e.org.ID, UserID: e.user.ID,
		Endpoint: "https://push.example.com/sub1", P256DH: "p256dh-1", Auth: "auth-1", CreatedAt: t0,
	})
	if err != nil {
		t.Fatalf("CreatePushSubscription 1: %v", err)
	}
	sub2, err := e.st.CreatePushSubscription(ctx, domain.PushSubscription{
		ID: gen.New(), OrgID: e.org.ID, UserID: e.user.ID,
		Endpoint: "https://push.example.com/sub2", P256DH: "p256dh-2", Auth: "auth-2", CreatedAt: t0,
	})
	if err != nil {
		t.Fatalf("CreatePushSubscription 2: %v", err)
	}
	userSubs, err := e.st.ListUserPushSubscriptions(ctx, e.org.ID, e.user.ID)
	if err != nil || len(userSubs) != 2 {
		t.Fatalf("ListUserPushSubscriptions = %+v, err=%v", userSubs, err)
	}
	orgSubs, err := e.st.ListOrgPushSubscriptions(ctx, e.org.ID)
	if err != nil || len(orgSubs) != 2 {
		t.Fatalf("ListOrgPushSubscriptions = %+v, err=%v", orgSubs, err)
	}
	if err := e.st.DeletePushSubscriptionByEndpoint(ctx, e.org.ID, sub1.Endpoint); err != nil {
		t.Fatalf("DeletePushSubscriptionByEndpoint: %v", err)
	}
	if err := e.st.DeletePushSubscription(ctx, e.org.ID, e.user.ID, sub2.ID); err != nil {
		t.Fatalf("DeletePushSubscription: %v", err)
	}
	after, err := e.st.ListUserPushSubscriptions(ctx, e.org.ID, e.user.ID)
	if err != nil || len(after) != 0 {
		t.Fatalf("ListUserPushSubscriptions after delete = %+v, err=%v", after, err)
	}
}
