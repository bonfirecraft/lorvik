package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/client"
)

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// mcpToolDefinitions returns the 5 ultra-lean Lorvik MCP tools. The entire
// serialized definitions list stays well under 1,000 tokens.
func mcpToolDefinitions() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "board_context",
			Description: "Read board status, ready cards, open questions, inbox events, or one card in full.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{"type": "string", "description": "Project slug (optional)"},
					"card":    map[string]any{"type": "integer", "description": "Card number to inspect in full"},
					"view":    map[string]any{"type": "string", "enum": []string{"status", "ready", "questions", "inbox"}},
				},
			},
		},
		{
			Name:        "card_work",
			Description: "Pull next card, start/claim, mark done, release, create, or update a card.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"action"},
				"properties": map[string]any{
					"action":  map[string]any{"type": "string", "enum": []string{"next", "start", "done", "release", "create", "update"}},
					"project": map[string]any{"type": "string"},
					"card":    map[string]any{"type": "integer"},
					"title":   map[string]any{"type": "string"},
					"body":    map[string]any{"type": "string"},
					"note":    map[string]any{"type": "string"},
					"parent":  map[string]any{"type": "integer"},
					"verify":  map[string]any{"type": "boolean"},
					"fixes":   map[string]any{"type": "integer"},
					"ready":   map[string]any{"type": "boolean"},
					"into":    map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "card_comment",
			Description: "Post a progress comment or handoff note on a card.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"card", "body"},
				"properties": map[string]any{
					"project": map[string]any{"type": "string"},
					"card":    map[string]any{"type": "integer"},
					"body":    map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "ask_or_decide",
			Description: "Ask a human a question (blocking optional cards) or propose a decision, optionally with a visual HTML page.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"kind", "title"},
				"properties": map[string]any{
					"kind":       map[string]any{"type": "string", "enum": []string{"question", "decision"}},
					"project":    map[string]any{"type": "string"},
					"title":      map[string]any{"type": "string"},
					"body":       map[string]any{"type": "string"},
					"choices":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"blocks":     map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
					"parent":     map[string]any{"type": "integer"},
					"page_html":  map[string]any{"type": "string"},
					"for_person": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "wait_for_wake",
			Description: "Wait over SSE until a board event concerns this chat (answer, reply, decision). Never polls.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project":         map[string]any{"type": "string"},
					"timeout_seconds": map[string]any{"type": "integer", "description": "Max seconds to wait (default 120, max 600)"},
				},
			},
		},
	}
}

func (s *mcpServer) callTool(ctx context.Context, name string, rawArgs json.RawMessage, progressTok any) (any, error) {
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage("{}")
	}
	switch name {
	case "board_context":
		return s.toolBoardContext(ctx, rawArgs)
	case "card_work":
		return s.toolCardWork(ctx, rawArgs)
	case "card_comment":
		return s.toolCardComment(ctx, rawArgs)
	case "ask_or_decide":
		return s.toolAskOrDecide(ctx, rawArgs)
	case "wait_for_wake":
		return s.toolWaitForWake(ctx, rawArgs, progressTok)
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func (s *mcpServer) resolveAPI(project string) (*client.Client, string, error) {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if project != "" {
		c, err := s.app.client()
		return c, project, err
	}
	return s.app.api()
}

func (s *mcpServer) toolBoardContext(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Project string `json:"project"`
		Card    int64  `json:"card"`
		View    string `json:"view"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	c, slug, err := s.resolveAPI(in.Project)
	if err != nil {
		return nil, err
	}
	if in.Card > 0 {
		return c.GetCard(ctx, slug, in.Card)
	}
	switch in.View {
	case "ready":
		return c.ListCards(ctx, slug, apitypes.ListCardsParams{Status: []string{"ready"}, Limit: 25})
	case "questions":
		return c.ListCards(ctx, slug, apitypes.ListCardsParams{Kind: "question", Open: true, Limit: 25})
	case "inbox":
		return c.Inbox(ctx, client.InboxParams{Project: slug, ChatProject: slug, Limit: 20})
	default:
		proj, err := c.GetProject(ctx, slug)
		if err != nil {
			return nil, err
		}
		ready, err := c.ListCards(ctx, slug, apitypes.ListCardsParams{Status: []string{"ready", "working"}, Limit: 20})
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": proj, "cards": ready.Items}, nil
	}
}

func (s *mcpServer) toolCardWork(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Action  string `json:"action"`
		Project string `json:"project"`
		Card    int64  `json:"card"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		Note    string `json:"note"`
		Parent  *int64 `json:"parent"`
		Verify  bool   `json:"verify"`
		Fixes   int64  `json:"fixes"`
		Ready   bool   `json:"ready"`
		Into    string `json:"into"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	c, slug, err := s.resolveAPI(in.Project)
	if err != nil {
		return nil, err
	}
	switch in.Action {
	case "next":
		return c.NextCard(ctx, slug)
	case "start":
		if in.Card <= 0 {
			return nil, fmt.Errorf("card number is required for start")
		}
		return c.ClaimCard(ctx, slug, in.Card, apitypes.ClaimCard{})
	case "release":
		if in.Card <= 0 {
			return nil, fmt.Errorf("card number is required for release")
		}
		return c.ReleaseCard(ctx, slug, in.Card, apitypes.ClaimCard{})
	case "done":
		if in.Card <= 0 {
			return nil, fmt.Errorf("card number is required for done")
		}
		var fold *apitypes.Fold
		if strings.TrimSpace(in.Into) != "" {
			if strings.EqualFold(strings.TrimSpace(in.Into), "none") {
				fold = &apitypes.Fold{None: true}
			} else {
				fold = &apitypes.Fold{Into: strings.TrimSpace(in.Into)}
			}
		}
		return s.app.doneCard(ctx, c, slug, in.Card, in.Note, fold, nil, newRequestKey(), s.app.session(), false)
	case "create":
		req := apitypes.CreateCard{
			Title:  in.Title,
			Body:   in.Body,
			Parent: in.Parent,
			Verify: in.Verify,
		}
		if in.Ready {
			req.Status = "ready"
		}
		card, err := c.CreateCard(ctx, slug, req)
		if err != nil {
			return nil, err
		}
		if in.Fixes > 0 {
			linked, lerr := c.LinkCards(ctx, slug, card.Number, apitypes.LinkCards{Kind: "fixes", To: in.Fixes})
			if lerr != nil {
				return nil, fmt.Errorf("created #%d, but linking fixes #%d failed: %w", card.Number, in.Fixes, lerr)
			}
			card = linked
		}
		return card, nil
	case "update":
		if in.Card <= 0 {
			return nil, fmt.Errorf("card number is required for update")
		}
		cur, err := c.GetCard(ctx, slug, in.Card)
		if err != nil {
			return nil, err
		}
		upd := apitypes.UpdateCard{Version: cur.Version}
		if in.Title != "" {
			upd.Title = &in.Title
		}
		if in.Body != "" {
			upd.Body = &in.Body
		}
		return c.UpdateCard(ctx, slug, in.Card, upd)
	default:
		return nil, fmt.Errorf("unknown action %q", in.Action)
	}
}

func (s *mcpServer) toolCardComment(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Project string `json:"project"`
		Card    int64  `json:"card"`
		Body    string `json:"body"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.Card <= 0 || strings.TrimSpace(in.Body) == "" {
		return nil, fmt.Errorf("card and body are required")
	}
	c, slug, err := s.resolveAPI(in.Project)
	if err != nil {
		return nil, err
	}
	return c.CreateComment(ctx, slug, in.Card, in.Body)
}

func (s *mcpServer) toolAskOrDecide(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Kind      string   `json:"kind"`
		Project   string   `json:"project"`
		Title     string   `json:"title"`
		Body      string   `json:"body"`
		Choices   []string `json:"choices"`
		Blocks    []int64  `json:"blocks"`
		Parent    *int64   `json:"parent"`
		PageHTML  string   `json:"page_html"`
		ForPerson bool     `json:"for_person"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.Kind != "question" && in.Kind != "decision" {
		return nil, fmt.Errorf("kind must be question or decision")
	}
	c, slug, err := s.resolveAPI(in.Project)
	if err != nil {
		return nil, err
	}
	return c.CreateCard(ctx, slug, apitypes.CreateCard{
		Kind:      in.Kind,
		Title:     in.Title,
		Body:      in.Body,
		Choices:   in.Choices,
		Blocks:    in.Blocks,
		Parent:    in.Parent,
		Page:      in.PageHTML,
		ForPerson: in.ForPerson,
	})
}

func (s *mcpServer) toolWaitForWake(ctx context.Context, raw json.RawMessage, progressTok any) (any, error) {
	var in struct {
		Project        string `json:"project"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.TimeoutSeconds <= 0 {
		in.TimeoutSeconds = 120
	}
	if in.TimeoutSeconds > 600 {
		in.TimeoutSeconds = 600
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(in.TimeoutSeconds)*time.Second)
	var hbWG sync.WaitGroup
	defer func() {
		cancel()
		hbWG.Wait()
	}()

	// Emit periodic progress heartbeats to keep MCP client tool calls alive.
	if progressTok != nil && s.progressTick > 0 {
		hbWG.Go(func() {
			tick := time.NewTicker(s.progressTick)
			defer tick.Stop()
			step := 0
			for {
				select {
				case <-waitCtx.Done():
					return
				case <-tick.C:
					step++
					s.notify("notifications/progress", map[string]any{
						"progressToken": progressTok,
						"progress":      step,
						"message":       "waiting for Lorvik SSE event",
					})
				}
			}
		})
	}

	s.clientMu.Lock()
	waitApp := &app{f: s.app.f, project: s.app.project, apiURL: s.app.apiURL, sessionFlag: s.app.sessionFlag, ctx: waitCtx}
	s.clientMu.Unlock()
	c, err := waitApp.followClient(waitCtx)
	if err != nil {
		if waitCtx.Err() != nil {
			return map[string]any{"status": "still_waiting", "events": []apitypes.Event{}}, nil
		}
		return nil, err
	}
	c.Listener = true
	proj := in.Project
	if proj == "" {
		proj = waitApp.optSlug()
	}
	var woken []apitypes.Event
	f := &follower{
		c: c, now: waitApp.f.Time, project: proj, limit: 20, once: true, errOut: s.errOut,
		renew:   func() error { return waitApp.renewToken(waitCtx, c) },
		minWait: followMinBackoff, maxWait: followMaxBackoff, stable: followStable,
		print: func(_ context.Context, wake []apitypes.Event) error {
			woken = append(woken, wake...)
			return nil
		},
	}
	if err := f.run(waitCtx); err != nil && waitCtx.Err() == nil {
		return nil, err
	}
	if len(woken) == 0 {
		return map[string]any{"status": "still_waiting", "events": []apitypes.Event{}}, nil
	}
	return map[string]any{"status": "woken", "events": woken}, nil
}
