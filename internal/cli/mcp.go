package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/build"
	"github.com/bonfirecraft/lorvik/internal/cli/cmdutil"
)

const (
	mcpProtocolVersion = "2026-07-28"
	mcpProgressTick    = 25 * time.Second
)

func newMCP(a *app) *cobra.Command {
	var channel bool
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the ultra-lean stdio MCP server for desktop and IDE agents",
		Long: `Start a stdio JSON-RPC 2.0 MCP server exposing 5 workflow tools
(board_context, card_work, card_comment, ask_or_decide, wait_for_wake) with
minimal schema overhead (<1,000 tokens).

Supports 3-tier live session wake over outbound SSE:
  1. --channel pushes notifications/claude/channel while the session is idle.
  2. MCP Tasks (tasks/get, tasks/list, tasks/result, tasks/cancel) for async wait_for_wake.
  3. Universal fallback with 25s notifications/progress heartbeats and clean still_waiting return.

Examples:
  lorvik mcp
  lorvik mcp --channel`,
		Annotations: map[string]string{annotationNoNotice: "1"},
		Args:        usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			srv := newMCPServer(a, a.f.IOStreams.In, a.out(), a.errOut(), channel)
			return srv.serve(cmd.Context())
		},
	}
	cmd.Flags().BoolVar(&channel, "channel", false, "Push live SSE wake events as notifications/claude/channel while idle")
	return cmd
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTask struct {
	TaskID        string    `json:"taskId"`
	Status        string    `json:"status"`
	StatusMessage string    `json:"statusMessage,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	LastUpdatedAt time.Time `json:"lastUpdatedAt"`

	cancel context.CancelFunc
	result any
	done   chan struct{}
}

type mcpServer struct {
	app          *app
	in           io.Reader
	out          io.Writer
	errOut       io.Writer
	channelMode  bool
	progressTick time.Duration

	writeMu  sync.Mutex
	clientMu sync.Mutex
	bg       sync.WaitGroup

	tasksMu sync.Mutex
	tasks   map[string]*mcpTask
	taskSeq atomic.Int64

	channelOnce sync.Once
}

func newMCPServer(a *app, in io.Reader, out, errOut io.Writer, channel bool) *mcpServer {
	return &mcpServer{
		app:          a,
		in:           in,
		out:          out,
		errOut:       errOut,
		channelMode:  channel,
		progressTick: mcpProgressTick,
		tasks:        map[string]*mcpTask{},
	}
}

func (s *mcpServer) send(v any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.out, "%s\n", b)
	return err
}

func (s *mcpServer) notify(method string, params any) {
	_ = s.send(rpcNotification{JSONRPC: "2.0", Method: method, Params: params})
}

func (s *mcpServer) serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer s.bg.Wait()
	defer cancel()

	scanner := bufio.NewScanner(s.in)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return nil
		}
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = s.send(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
			continue
		}
		s.handleRequest(ctx, req)
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (s *mcpServer) handleRequest(ctx context.Context, req rpcRequest) {
	isNotif := len(req.ID) == 0 || string(req.ID) == "null"
	reply := func(res any, err *rpcError) {
		if isNotif {
			return
		}
		_ = s.send(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: res, Error: err})
	}

	switch req.Method {
	case "initialize":
		caps := map[string]any{
			"tools": map[string]any{"listChanged": false},
			"tasks": map[string]any{"list": map[string]any{}, "cancel": map[string]any{}},
		}
		if s.channelMode {
			caps["experimental"] = map[string]any{"claude/channel": map[string]any{}}
		}
		reply(map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    caps,
			"serverInfo":      map[string]any{"name": "lorvik", "version": build.Current().Version},
		}, nil)
		if s.channelMode {
			s.startChannelPush(ctx)
		}

	case "notifications/initialized":
		// Nothing to answer.

	case "ping":
		reply(map[string]any{}, nil)

	case "tools/list":
		reply(map[string]any{"tools": mcpToolDefinitions()}, nil)

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Task      *struct {
				TTL int `json:"ttl,omitempty"`
			} `json:"task,omitempty"`
			Meta *struct {
				ProgressToken any `json:"progressToken,omitempty"`
			} `json:"_meta,omitempty"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			reply(nil, &rpcError{Code: -32602, Message: "invalid params"})
			return
		}
		var progressTok any
		if params.Meta != nil {
			progressTok = params.Meta.ProgressToken
		}
		if params.Task != nil {
			snap := s.startAsyncToolTask(ctx, params.Name, params.Arguments, progressTok)
			reply(map[string]any{"task": snap}, nil)
			return
		}
		res, toolErr := s.callTool(ctx, params.Name, params.Arguments, progressTok)
		reply(toolCallResult(res, toolErr), nil)

	case "tasks/list":
		s.tasksMu.Lock()
		items := make([]map[string]any, 0, len(s.tasks))
		for _, t := range s.tasks {
			items = append(items, taskSnapshot(t))
		}
		s.tasksMu.Unlock()
		reply(map[string]any{"tasks": items}, nil)

	case "tasks/get":
		var p struct {
			TaskID string `json:"taskId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.TaskID == "" {
			reply(nil, &rpcError{Code: -32602, Message: "taskId required"})
			return
		}
		snap, ok := s.getTaskSnapshot(p.TaskID)
		if !ok {
			reply(nil, &rpcError{Code: -32602, Message: "unknown taskId"})
			return
		}
		reply(snap, nil)

	case "tasks/result":
		var p struct {
			TaskID string `json:"taskId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.TaskID == "" {
			reply(nil, &rpcError{Code: -32602, Message: "taskId required"})
			return
		}
		t, ok := s.getTaskRef(p.TaskID)
		if !ok {
			reply(nil, &rpcError{Code: -32602, Message: "unknown taskId"})
			return
		}
		s.bg.Go(func() {
			select {
			case <-t.done:
			case <-ctx.Done():
				return
			}
			s.tasksMu.Lock()
			res := t.result
			s.tasksMu.Unlock()
			reply(res, nil)
		})

	case "tasks/cancel":
		var p struct {
			TaskID string `json:"taskId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.TaskID == "" {
			reply(nil, &rpcError{Code: -32602, Message: "taskId required"})
			return
		}
		s.tasksMu.Lock()
		t, ok := s.tasks[p.TaskID]
		if ok && t.Status == "working" {
			t.Status = "cancelled"
			t.StatusMessage = "cancelled by client"
			t.LastUpdatedAt = time.Now().UTC()
			if t.cancel != nil {
				t.cancel()
			}
		}
		var snap map[string]any
		if ok {
			snap = taskSnapshot(t)
		}
		s.tasksMu.Unlock()
		if !ok {
			reply(nil, &rpcError{Code: -32602, Message: "unknown taskId"})
			return
		}
		s.notify("notifications/tasks/status", snap)
		reply(snap, nil)

	default:
		reply(nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
	}
}

func (s *mcpServer) getTaskRef(id string) (*mcpTask, bool) {
	s.tasksMu.Lock()
	defer s.tasksMu.Unlock()
	t, ok := s.tasks[id]
	return t, ok
}

func (s *mcpServer) getTaskSnapshot(id string) (map[string]any, bool) {
	s.tasksMu.Lock()
	defer s.tasksMu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return nil, false
	}
	return taskSnapshot(t), true
}

func taskSnapshot(t *mcpTask) map[string]any {
	return map[string]any{
		"taskId":        t.TaskID,
		"status":        t.Status,
		"statusMessage": t.StatusMessage,
		"createdAt":     t.CreatedAt.Format(time.RFC3339),
		"lastUpdatedAt": t.LastUpdatedAt.Format(time.RFC3339),
	}
}

func (s *mcpServer) startAsyncToolTask(parentCtx context.Context, name string, rawArgs json.RawMessage, progressTok any) map[string]any {
	tctx, cancel := context.WithCancel(parentCtx)
	now := time.Now().UTC()
	id := fmt.Sprintf("task-%d", s.taskSeq.Add(1))
	t := &mcpTask{
		TaskID:        id,
		Status:        "working",
		StatusMessage: "running " + name,
		CreatedAt:     now,
		LastUpdatedAt: now,
		cancel:        cancel,
		done:          make(chan struct{}),
	}
	s.tasksMu.Lock()
	s.tasks[id] = t
	initialSnap := taskSnapshot(t)
	s.tasksMu.Unlock()

	s.bg.Go(func() {
		defer close(t.done)
		res, err := s.callTool(tctx, name, rawArgs, progressTok)
		s.tasksMu.Lock()
		if t.Status == "working" {
			if err != nil {
				t.Status = "failed"
				t.StatusMessage = err.Error()
			} else {
				t.Status = "completed"
				t.StatusMessage = "done"
			}
			t.LastUpdatedAt = time.Now().UTC()
		}
		t.result = toolCallResult(res, err)
		snap := taskSnapshot(t)
		s.tasksMu.Unlock()
		s.notify("notifications/tasks/status", snap)
	})
	return initialSnap
}

func (s *mcpServer) startChannelPush(ctx context.Context) {
	s.channelOnce.Do(func() {
		s.clientMu.Lock()
		chApp := &app{f: s.app.f, project: s.app.project, apiURL: s.app.apiURL, sessionFlag: s.app.sessionFlag, ctx: ctx}
		s.clientMu.Unlock()
		s.bg.Go(func() {
			c, err := chApp.followClient(ctx)
			if err != nil {
				return
			}
			c.Listener = true
			f := &follower{
				c: c, now: chApp.f.Time, project: chApp.optSlug(), limit: 20, once: false, errOut: s.errOut,
				renew:   func() error { return chApp.renewToken(ctx, c) },
				minWait: followMinBackoff, maxWait: followMaxBackoff, stable: followStable,
				print: func(_ context.Context, wake []apitypes.Event) error {
					for _, ev := range wake {
						s.notify("notifications/claude/channel", map[string]any{
							"content": fmt.Sprintf("Lorvik event %s on %s #%d", ev.Type, ev.Subject.Type, ev.Subject.Number),
							"meta": map[string]any{
								"event_id":   ev.ID,
								"event_type": ev.Type,
								"project":    ev.Project,
								"card":       ev.Subject.Number,
							},
						})
					}
					return nil
				},
			}
			_ = f.run(ctx)
		})
	})
}

func toolCallResult(v any, err error) map[string]any {
	if err != nil {
		return map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": cmdutil.Clean(err.Error())}},
		}
	}
	b, _ := json.Marshal(v)
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(b)}},
	}
}
