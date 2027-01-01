package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func TestMCPLeanSchemaAndTools(t *testing.T) {
	t.Parallel()

	// Verify 5 tools and ultra-lean schema budget (< 4000 bytes ≈ < 1000 tokens).
	defs := mcpToolDefinitions()
	if len(defs) != 5 {
		t.Fatalf("len(mcpToolDefinitions) = %d, want 5", len(defs))
	}
	rawDefs, err := json.Marshal(defs)
	if err != nil {
		t.Fatal(err)
	}
	if len(rawDefs) >= 4000 {
		t.Errorf("MCP tool schemas = %d bytes, want < 4000 bytes (<1000 tokens)", len(rawDefs))
	}

	srv := serve(t, map[string]http.HandlerFunc{
		"GET /api/v1/projects/demo/cards/42":           reply(200, apitypes.Card{ID: "1", Project: "demo", Number: 42, Kind: "task", Status: "ready", Title: "Ship MCP"}),
		"POST /api/v1/projects/demo/cards/42/comments": reply(201, apitypes.Comment{ID: "2", Card: 42, Body: "working on it", CreatedAt: time.Now()}),
	})
	h := newHarness(t, srv)

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"board_context","arguments":{"project":"demo","card":42}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"card_comment","arguments":{"project":"demo","card":42,"body":"working on it"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"board_context","arguments":{"project":"demo","card":42},"task":{}}}`,
	}, "\n") + "\n"

	var out, errOut bytes.Buffer
	a := &app{f: h.f, project: "demo"}
	mcpSrv := newMCPServer(a, strings.NewReader(input), &out, &errOut, true)
	if err := mcpSrv.serve(t.Context()); err != nil {
		t.Fatalf("serve: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) < 5 {
		t.Fatalf("got %d response lines, want >= 5:\n%s", len(lines), out.String())
	}

	if !strings.Contains(lines[0], `"claude/channel"`) || !strings.Contains(lines[0], `"tasks"`) {
		t.Errorf("initialize response = %s", lines[0])
	}
	for _, name := range []string{"board_context", "card_work", "card_comment", "ask_or_decide", "wait_for_wake"} {
		if !strings.Contains(lines[1], `"`+name+`"`) {
			t.Errorf("tools/list missing %q", name)
		}
	}
	if !strings.Contains(lines[2], "Ship MCP") {
		t.Errorf("board_context response = %s", lines[2])
	}
	if !strings.Contains(lines[3], "working on it") {
		t.Errorf("card_comment response = %s", lines[3])
	}
	if !strings.Contains(lines[4], `"taskId":"task-1"`) {
		t.Errorf("async task response = %s", lines[4])
	}
}

func TestMCPAsyncTaskCancelWhileAwaitingResult(t *testing.T) {
	t.Parallel()

	// Exercise tasks/call + tasks/get + tasks/result + tasks/cancel concurrently under -race:
	// tasks/result must not block the stdio scanner from processing tasks/cancel.
	blocker := make(chan struct{})
	srv := serve(t, map[string]http.HandlerFunc{
		"GET /api/v1/projects/demo/cards/42": func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-blocker:
			case <-r.Context().Done():
			}
			reply(200, apitypes.Card{ID: "1", Project: "demo", Number: 42, Kind: "task", Status: "ready", Title: "Slow"})(w, r)
		},
	})
	defer close(blocker)
	h := newHarness(t, srv)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var errOut bytes.Buffer
	a := &app{f: h.f, project: "demo"}
	mcpSrv := newMCPServer(a, inR, outW, &errOut, false)

	serveErr := make(chan error, 1)
	go func() {
		err := mcpSrv.serve(t.Context())
		_ = outW.Close()
		serveErr <- err
	}()

	go func() {
		_, _ = io.WriteString(inW, strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"board_context","arguments":{"project":"demo","card":42},"task":{}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tasks/get","params":{"taskId":"task-1"}}`,
			`{"jsonrpc":"2.0","id":4,"method":"tasks/result","params":{"taskId":"task-1"}}`,
			`{"jsonrpc":"2.0","id":5,"method":"tasks/cancel","params":{"taskId":"task-1"}}`,
		}, "\n")+"\n")
	}()

	var lines []string
	var sawID4, sawID5, sawCancelled bool
	sc := bufio.NewScanner(outR)
	for sc.Scan() {
		line := sc.Text()
		lines = append(lines, line)
		if strings.Contains(line, `"id":4`) {
			sawID4 = true
		}
		if strings.Contains(line, `"id":5`) {
			sawID5 = true
		}
		if strings.Contains(line, `"status":"cancelled"`) {
			sawCancelled = true
		}
		if sawID4 && sawID5 && sawCancelled {
			_ = inW.Close()
		}
	}
	if err := <-serveErr; err != nil {
		t.Fatalf("serve: %v", err)
	}
	if !sawID4 || !sawID5 || !sawCancelled {
		t.Errorf("missing expected responses (id4=%v id5=%v cancelled=%v):\n%s", sawID4, sawID5, sawCancelled, strings.Join(lines, "\n"))
	}
}
