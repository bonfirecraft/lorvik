package lorvikd

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/client"
	"github.com/bonfirecraft/lorvik/internal/config"
	"github.com/bonfirecraft/lorvik/internal/domain"
	"github.com/bonfirecraft/lorvik/internal/logging"
	"github.com/bonfirecraft/lorvik/internal/server"
	"github.com/bonfirecraft/lorvik/internal/store"
	"github.com/bonfirecraft/lorvik/web"
)

const (
	demoOrgName     = "Acme Cloud"
	demoLogin       = "demo"
	demoDisplayName = "Demo Owner"
	demoPassword    = "demo-password"
	demoProjectSlug = "signal-engine"
	demoProjectName = "Signal Engine"
)

func newDemo(stdout, stderr io.Writer) *cobra.Command {
	var (
		addr   string
		dbPath string
	)
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Run a local showcase workspace pre-seeded with realistic cards and visual pages",
		Long: `Start lorvikd against a local SQLite database pre-populated with a realistic
multi-agent project ("Signal Engine") including stories, verify gates, Git
metadata, a post-delivery bug link, visual Review Deck questions and decisions,
a note, and Pulse metrics.

By default a temporary database is created and removed when the process exits.
Pass --db to persist the demo workspace across restarts.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			var cleanup func()
			targetDB := dbPath
			if targetDB == "" {
				dir, err := os.MkdirTemp("", "lorvik-demo-*")
				if err != nil {
					return fmt.Errorf("create temp demo directory: %w", err)
				}
				cleanup = func() { _ = os.RemoveAll(dir) }
				targetDB = filepath.Join(dir, "demo.db")
			}
			if cleanup != nil {
				defer cleanup()
			}
			if strings.Contains(targetDB, "://") && !strings.HasPrefix(targetDB, "sqlite:") {
				return fmt.Errorf("--db only supports SQLite paths or sqlite: URLs, got %q", targetDB)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return fmt.Errorf("invalid --addr %q: %w", addr, err)
			}
			if port == "0" {
				return fmt.Errorf("--addr %q must specify a fixed port", addr)
			}
			if host == "" || host == "0.0.0.0" || host == "::" {
				fmt.Fprintf(stderr, "warning: lorvikd demo is binding all interfaces (%s) with public demo/demo-password credentials\n", addr)
			} else if ip := net.ParseIP(host); (ip != nil && !ip.IsLoopback()) || (ip == nil && !strings.EqualFold(host, "localhost")) {
				fmt.Fprintf(stderr, "warning: lorvikd demo is binding non-loopback address (%s) with public demo/demo-password credentials\n", addr)
			}
			dbURL := targetDB
			if !strings.HasPrefix(dbURL, "sqlite:") {
				dbURL = "sqlite:" + dbURL
			}

			cfg := config.Server{
				HTTPAddr:        addr,
				DatabaseURL:     dbURL,
				LogLevel:        "info",
				LogFormat:       "text",
				AutoMigrate:     true,
				ShutdownTimeout: 10 * time.Second,
				AuthPassword:    true,
			}
			logger := logging.New(stderr, cfg.LogLevel, cfg.LogFormat)
			ui, err := web.FS()
			if err != nil {
				return fmt.Errorf("embedded ui: %w", err)
			}
			st, err := store.Open(ctx, cfg.DatabaseURL)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer st.Close()
			if err := st.Migrate(ctx); err != nil {
				return fmt.Errorf("migrate demo database: %w", err)
			}
			clock := newDemoClock(time.Now())
			srv, err := server.New(server.Deps{Config: cfg, Logger: logger, UI: ui, Store: serverStore{st}, Now: clock.Now})
			if err != nil {
				return err
			}
			token, seeded, err := seedDemo(ctx, st, srv.HTTP.Handler, clock, stderr)
			if err != nil {
				return err
			}
			clock.setLive()

			displayHost := addr
			if strings.HasPrefix(displayHost, ":") {
				displayHost = "127.0.0.1" + displayHost
			}
			baseURL := "http://" + displayHost
			fmt.Fprintf(stdout, "\nLorvik demo workspace ready\n")
			fmt.Fprintf(stdout, "  URL:          %s\n", baseURL)
			fmt.Fprintf(stdout, "  Review Deck:  %s/review\n", baseURL)
			fmt.Fprintf(stdout, "  Map view:     %s/p/%s/map\n", baseURL, demoProjectSlug)
			fmt.Fprintf(stdout, "  Pulse view:   %s/pulse\n", baseURL)
			if seeded {
				fmt.Fprintf(stdout, "  Sign in:      login=%s  password=%s\n", demoLogin, demoPassword)
				fmt.Fprintf(stdout, "  API token:    %s\n", token)
			} else {
				fmt.Fprintf(stdout, "  Database:     %s (existing workspace preserved)\n", targetDB)
			}
			fmt.Fprintf(stdout, "\nPress Ctrl+C to stop.\n\n")
			return srv.Run(ctx)
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:8080", "HTTP listen address")
	cmd.Flags().StringVar(&dbPath, "db", "", "SQLite file path (default: temporary file removed on exit)")
	return cmd
}

// demoClock lets seedDemo place historical events across recent days so Pulse
// renders realistic multi-day trends, cycle times, and stalled claims.
type demoClock struct {
	mu   sync.RWMutex
	cur  time.Time
	live bool
}

func newDemoClock(start time.Time) *demoClock {
	return &demoClock{cur: start, live: true}
}

// Now returns the current demo time (real time once live mode is enabled).
func (c *demoClock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.live {
		return time.Now()
	}
	return c.cur
}

func (c *demoClock) set(t time.Time) {
	c.mu.Lock()
	c.cur = t
	c.live = false
	c.mu.Unlock()
}

func (c *demoClock) advance(d time.Duration) {
	c.mu.Lock()
	c.cur = c.cur.Add(d)
	c.mu.Unlock()
}

func (c *demoClock) setLive() {
	c.mu.Lock()
	c.live = true
	c.mu.Unlock()
}

// seedDemo initializes an empty database with the Acme Cloud / Signal Engine
// showcase workspace via an ephemeral loopback listener.
func seedDemo(ctx context.Context, st *store.Store, handler http.Handler, clock *demoClock, stderr io.Writer) (string, bool, error) {
	orgs, err := st.ListOrgs(ctx)
	if err != nil {
		return "", false, fmt.Errorf("check demo orgs: %w", err)
	}
	if len(orgs) > 0 {
		return "", false, nil
	}
	if clock == nil {
		clock = newDemoClock(time.Now())
	}
	// Start history 102 hours ago so every subsequent set/advance moves strictly
	// forward and stays monotonic with domain.IDGen snowflake timestamps.
	clock.set(time.Now().Add(-102 * time.Hour))
	defer clock.setLive()

	ids, err := domain.NewIDGen(-1, clock.Now)
	if err != nil {
		return "", false, err
	}
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	token, err := bootstrap(cmd, serverStore{st}, ids, bootstrapOpts{
		OrgName:  demoOrgName,
		Login:    demoLogin,
		Name:     demoDisplayName,
		Password: demoPassword,
	}, stderr)
	if err != nil {
		return "", false, fmt.Errorf("bootstrap demo: %w", err)
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", false, fmt.Errorf("listen seed socket: %w", err)
	}
	seedSrv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = seedSrv.Serve(ln)
	}()
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = seedSrv.Shutdown(shutCtx)
		<-serveDone
	}()

	baseURL := "http://" + ln.Addr().String()
	owner, err := client.New(baseURL, token)
	if err != nil {
		return "", false, err
	}
	if err := populateDemoWorkspace(ctx, baseURL, owner, clock); err != nil {
		return "", false, err
	}
	return token, true, nil
}

func populateDemoWorkspace(ctx context.Context, baseURL string, owner *client.Client, clock *demoClock) error {
	if _, err := owner.CreateProject(ctx, apitypes.CreateProject{
		Slug:        demoProjectSlug,
		Name:        demoProjectName,
		Description: "Real-time alert triage, tenant isolation, and streaming webhook delivery.",
		Visibility:  "org",
	}); err != nil {
		return fmt.Errorf("create demo project: %w", err)
	}

	claudeRes, err := owner.CreateAgent(ctx, apitypes.CreateAgent{
		Name:     "claude-code@workstation",
		Harness:  "claude-code",
		Machine:  "workstation",
		Rights:   []string{"work", "ready"},
		Projects: []string{demoProjectSlug},
	})
	if err != nil {
		return fmt.Errorf("register claude demo agent: %w", err)
	}
	codexRes, err := owner.CreateAgent(ctx, apitypes.CreateAgent{
		Name:     "codex@ci-runner",
		Harness:  "codex",
		Machine:  "ci-runner",
		Rights:   []string{"work", "ready"},
		Projects: []string{demoProjectSlug},
	})
	if err != nil {
		return fmt.Errorf("register codex demo agent: %w", err)
	}

	claude, err := client.New(baseURL, claudeRes.Token)
	if err != nil {
		return err
	}
	claude.Session = "triage-pipeline"
	claude.SessionName = "triage pipeline"

	codex, err := client.New(baseURL, codexRes.Token)
	if err != nil {
		return err
	}
	codex.Session = "retry-worker"
	codex.SessionName = "webhook retry fix"

	refreshClaude := func() error {
		tok, terr := owner.CreateToken(ctx, apitypes.CreateToken{
			Name:      "demo-seed",
			Agent:     claudeRes.Agent.ID,
			ExpiresIn: "1h",
		})
		if terr != nil {
			return fmt.Errorf("refresh claude demo token: %w", terr)
		}
		claude.SetToken(tok.Secret)
		return nil
	}
	refreshCodex := func() error {
		tok, terr := owner.CreateToken(ctx, apitypes.CreateToken{
			Name:      "demo-seed",
			Agent:     codexRes.Agent.ID,
			ExpiresIn: "1h",
		})
		if terr != nil {
			return fmt.Errorf("refresh codex demo token: %w", terr)
		}
		codex.SetToken(tok.Secret)
		return nil
	}

	webhookStoryNum, err := seedWebhooksStory(ctx, owner, claude, clock, refreshClaude)
	if err != nil {
		return err
	}
	if err := seedIsolationStory(ctx, owner, claude, clock, refreshClaude); err != nil {
		return err
	}
	if err := seedPostDeliveryBug(ctx, codex, clock, refreshCodex, webhookStoryNum); err != nil {
		return err
	}
	if err := refreshClaude(); err != nil {
		return err
	}
	if _, err := owner.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:   "decision",
		Status: "done",
		Title:  "Use keyset pagination on all list endpoints",
		Body:   "## Context\n\nOffset pagination degrades and skips rows when live agent updates insert events concurrently.\n\n## Decision\n\n1. All list endpoints paginate with opaque keyset cursors and a capped remaining count.\n\n## Consequences\n\nConsistent paging under concurrent writes without expensive `OFFSET` scans.",
	}); err != nil {
		return fmt.Errorf("seed accepted decision: %w", err)
	}
	if _, err := claude.CreateNote(ctx, apitypes.CreateNote{
		Project: demoProjectSlug,
		Slug:    "webhook-retry-runbook",
		Title:   "Webhook retry and circuit-breaker runbook",
		Body:    "## Backoff schedule\n\nOutbound deliveries retry after `5s`, `30s`, and `5m` on HTTP 5xx or timeout.\n\n## Dead-letter replay\n\nInspect stalled destinations before replaying queued events so slow receivers do not trip global workers.",
	}); err != nil {
		return fmt.Errorf("seed demo note: %w", err)
	}
	return nil
}

func seedWebhooksStory(ctx context.Context, owner, claude *client.Client, clock *demoClock, refreshClaude func() error) (int64, error) {
	story, err := owner.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "story",
		Status:   "ready",
		Priority: "high",
		Lane:     "webhooks",
		Title:    "Streaming webhook delivery and retry pipeline",
		Body:     "Deliver signed event payloads with exponential backoff, per-destination concurrency limits, and a verified gate before release.\n\n**Done when:** retry worker, signing headers, and verify gate pass.",
	})
	if err != nil {
		return 0, fmt.Errorf("seed webhooks story: %w", err)
	}

	t1, err := claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "task",
		Status:   "ready",
		Parent:   &story.Number,
		Priority: "high",
		Lane:     "webhooks",
		Title:    "Sign webhook payloads with HMAC-SHA256 and timestamp headers",
		Body:     "Attach `X-Signal-Signature` and `X-Signal-Timestamp` headers to every outbound delivery.\n\n**Done when:** constant-time signature tests pass.",
		Git: &apitypes.GitInfo{
			BaseCommit:   "a1b2c3d",
			HeadCommit:   "d4e5f6a",
			CommitCount:  2,
			Additions:    184,
			Deletions:    22,
			FilesTouched: []string{"internal/webhooks/sign.go", "internal/webhooks/sign_test.go"},
			Links: []apitypes.ExternalLink{
				{Kind: "review", URL: "https://github.com/bonfirecraft/lorvik", Label: "Review PR #41"},
				{Kind: "ci", URL: "https://github.com/bonfirecraft/lorvik", Label: "CI green"},
			},
		},
	})
	if err != nil {
		return 0, fmt.Errorf("seed webhook task 1: %w", err)
	}
	t1, err = claude.ClaimCard(ctx, demoProjectSlug, t1.Number, apitypes.ClaimCard{Version: t1.Version})
	if err != nil {
		return 0, err
	}
	clock.advance(3 * time.Hour)
	if err = refreshClaude(); err != nil {
		return 0, err
	}
	if _, err = claude.TransitionCard(ctx, demoProjectSlug, t1.Number, apitypes.TransitionCard{Version: t1.Version, Status: "done"}); err != nil {
		return 0, err
	}
	clock.advance(21 * time.Hour)
	if err = refreshClaude(); err != nil {
		return 0, err
	}

	t2, err := claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "task",
		Status:   "ready",
		Parent:   &story.Number,
		Priority: "normal",
		Lane:     "webhooks",
		Title:    "Add exponential backoff queue and dead-letter cap",
		Body:     "Retry failed deliveries three times (`5s`, `30s`, `5m`) and pause endpoints after 20 consecutive failures.\n\n**Done when:** retry scheduling and circuit-break unit tests pass.",
		Git: &apitypes.GitInfo{
			BaseCommit:   "d4e5f6a",
			HeadCommit:   "e7f8a9b",
			CommitCount:  3,
			Additions:    312,
			Deletions:    45,
			FilesTouched: []string{"internal/webhooks/worker.go", "internal/webhooks/worker_test.go"},
		},
	})
	if err != nil {
		return 0, fmt.Errorf("seed webhook task 2: %w", err)
	}
	t2, err = claude.ClaimCard(ctx, demoProjectSlug, t2.Number, apitypes.ClaimCard{Version: t2.Version})
	if err != nil {
		return 0, err
	}
	clock.advance(4 * time.Hour)
	if err = refreshClaude(); err != nil {
		return 0, err
	}
	if _, err = claude.TransitionCard(ctx, demoProjectSlug, t2.Number, apitypes.TransitionCard{Version: t2.Version, Status: "done"}); err != nil {
		return 0, err
	}
	// Reopen once so the Thrashing radar surfaces a realistic rework signal, then re-close.
	t2, err = owner.GetCard(ctx, demoProjectSlug, t2.Number)
	if err != nil {
		return 0, err
	}
	t2, err = owner.TransitionCard(ctx, demoProjectSlug, t2.Number, apitypes.TransitionCard{Version: t2.Version, Status: "ready"})
	if err != nil {
		return 0, err
	}
	clock.advance(2 * time.Hour)
	if err = refreshClaude(); err != nil {
		return 0, err
	}
	t2, err = claude.ClaimCard(ctx, demoProjectSlug, t2.Number, apitypes.ClaimCard{Version: t2.Version})
	if err != nil {
		return 0, err
	}
	clock.advance(90 * time.Minute)
	if err = refreshClaude(); err != nil {
		return 0, err
	}
	if _, err = claude.TransitionCard(ctx, demoProjectSlug, t2.Number, apitypes.TransitionCard{Version: t2.Version, Status: "done"}); err != nil {
		return 0, err
	}
	clock.advance(18 * time.Hour)
	if err = refreshClaude(); err != nil {
		return 0, err
	}
	if _, err = claude.CreateComment(ctx, demoProjectSlug, t2.Number,
		"Done: implemented exponential backoff retries (5s, 30s, 5m) with per-endpoint failure counters.\n\nChecks: ran webhook worker race tests and verified deterministic backoff boundaries across clock jumps.\n\nNotes for follow-up: slow receivers sharing an org currently share one worker pool. If one tenant stalls for several minutes, adding a per-destination semaphore will prevent queue starvation under burst traffic.\n\nVerification: tested 502 responses, connection resets, DNS timeouts, and graceful shutdown draining pending retry timers without losing queued deliveries or firing duplicate callbacks on restart."); err != nil {
		return 0, err
	}

	v1, err := claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:   "task",
		Status: "ready",
		Parent: &story.Number,
		Verify: true,
		Title:  "Verify story: webhook signing and retry race tests",
		Body:   "Run webhook package tests with `-race` and validate header signing against test vectors.",
	})
	if err != nil {
		return 0, fmt.Errorf("seed webhook verify gate: %w", err)
	}
	v1, err = claude.ClaimCard(ctx, demoProjectSlug, v1.Number, apitypes.ClaimCard{Version: v1.Version})
	if err != nil {
		return 0, err
	}
	clock.advance(45 * time.Minute)
	if err = refreshClaude(); err != nil {
		return 0, err
	}
	if _, err = claude.TransitionCard(ctx, demoProjectSlug, v1.Number, apitypes.TransitionCard{Version: v1.Version, Status: "done"}); err != nil {
		return 0, err
	}
	clock.advance(20 * time.Hour)
	if err = refreshClaude(); err != nil {
		return 0, err
	}

	story, err = owner.GetCard(ctx, demoProjectSlug, story.Number)
	if err != nil {
		return 0, err
	}
	if _, err = owner.TransitionCard(ctx, demoProjectSlug, story.Number, apitypes.TransitionCard{
		Version: story.Version,
		Status:  "done",
		Fold:    &apitypes.Fold{Into: "docs/requirements/webhooks.md"},
	}); err != nil {
		return 0, fmt.Errorf("close webhooks story: %w", err)
	}

	// Seed an answered question so Pulse shows real question-answer latency.
	answeredQ, err := claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:    "question",
		Title:   "Retry HTTP 429 webhook responses with Retry-After?",
		Choices: []string{"A: Respect Retry-After up to 5m", "B: Fixed backoff only"},
		Body:    "Should outbound deliveries honour the receiver's `Retry-After` header on HTTP 429 responses?",
	})
	if err != nil {
		return 0, fmt.Errorf("seed answered question: %w", err)
	}
	clock.advance(50 * time.Minute)
	if _, err = owner.AnswerCard(ctx, demoProjectSlug, answeredQ.Number, apitypes.AnswerCard{
		Version: answeredQ.Version,
		Answer:  "A: Respect Retry-After up to 5m",
	}); err != nil {
		return 0, fmt.Errorf("answer demo question: %w", err)
	}
	return story.Number, nil
}

func seedPostDeliveryBug(ctx context.Context, codex *client.Client, clock *demoClock, refreshCodex func() error, storyNum int64) error {
	// Post-delivery bug linked via `fixes` to the closed story (held 3h ago -> shows in Stalled radar).
	clock.set(time.Now().Add(-3 * time.Hour))
	if err := refreshCodex(); err != nil {
		return err
	}
	bug, err := codex.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "task",
		Status:   "ready",
		Priority: "high",
		Lane:     "webhooks",
		Title:    "Cap redirect hops on webhook test ping",
		Body:     "Webhook test pings should refuse 30x redirects to avoid following endpoints onto internal addresses.\n\n**Done when:** redirect test asserts 0 hops followed.",
		Git: &apitypes.GitInfo{
			BaseCommit:   "e7f8a9b",
			HeadCommit:   "f1c2d3e",
			CommitCount:  1,
			Additions:    48,
			Deletions:    9,
			FilesTouched: []string{"internal/webhooks/worker.go"},
		},
	})
	if err != nil {
		return fmt.Errorf("seed post-delivery bug: %w", err)
	}
	if _, err = codex.LinkCards(ctx, demoProjectSlug, bug.Number, apitypes.LinkCards{
		Kind: "fixes",
		To:   storyNum,
	}); err != nil {
		return fmt.Errorf("link bug to closed story: %w", err)
	}
	if _, err = codex.ClaimCard(ctx, demoProjectSlug, bug.Number, apitypes.ClaimCard{Version: bug.Version, Lease: "6h"}); err != nil {
		return err
	}
	return nil
}

func seedIsolationStory(ctx context.Context, owner, claude *client.Client, clock *demoClock, refreshClaude func() error) error {
	clock.set(time.Now().Add(-26 * time.Hour))
	if err := refreshClaude(); err != nil {
		return err
	}
	story, err := owner.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "story",
		Status:   "ready",
		Priority: "high",
		Lane:     "platform",
		Title:    "Tenant database isolation and alert triage",
		Body:     "Roll out isolated tenant storage and AI-assisted alert triage with explicit human approval for data boundaries and timeout contracts.\n\n**Done when:** LLM consent gate, isolation model, and alert-close lock contract are approved and verified.",
		Page:     demoStoryPage,
	})
	if err != nil {
		return fmt.Errorf("seed isolation story: %w", err)
	}

	doneTask, err := claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:   "task",
		Status: "ready",
		Parent: &story.Number,
		Lane:   "platform",
		Title:  "Benchmark tenant pool memory across 50 active schemas",
		Body:   "Measure baseline Postgres memory and connection fan-out across 50 synthetic tenants.",
		Git: &apitypes.GitInfo{
			BaseCommit:   "f1c2d3e",
			HeadCommit:   "b4a9e12",
			CommitCount:  1,
			Additions:    142,
			Deletions:    6,
			FilesTouched: []string{"internal/bench/tenant_pool_test.go"},
		},
	})
	if err != nil {
		return err
	}
	doneTask, err = claude.ClaimCard(ctx, demoProjectSlug, doneTask.Number, apitypes.ClaimCard{Version: doneTask.Version})
	if err != nil {
		return err
	}
	clock.advance(2*time.Hour + 15*time.Minute)
	if err = refreshClaude(); err != nil {
		return err
	}
	if _, err = claude.TransitionCard(ctx, demoProjectSlug, doneTask.Number, apitypes.TransitionCard{Version: doneTask.Version, Status: "done"}); err != nil {
		return err
	}
	clock.advance(19*time.Hour + 30*time.Minute)
	if err = refreshClaude(); err != nil {
		return err
	}

	activeTask, err := claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "task",
		Status:   "ready",
		Parent:   &story.Number,
		Priority: "high",
		Lane:     "platform",
		Title:    "Wire alert-close timeout guard and health probe",
		Body:     "Return `QUERY_TIMEOUT` cleanly after the statement limit and run a 2s probe before tripping the circuit breaker.",
		Git: &apitypes.GitInfo{
			BaseCommit:   "b4a9e12",
			HeadCommit:   "c9d8e7f",
			CommitCount:  2,
			Additions:    196,
			Deletions:    34,
			FilesTouched: []string{"internal/triage/close.go", "internal/webhooks/worker.go"},
		},
	})
	if err != nil {
		return err
	}
	if _, err = claude.ClaimCard(ctx, demoProjectSlug, activeTask.Number, apitypes.ClaimCard{Version: activeTask.Version, Lease: "6h"}); err != nil {
		return err
	}
	clock.advance(1 * time.Hour)
	if err = refreshClaude(); err != nil {
		return err
	}

	waitingTask, err := claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:   "task",
		Status: "ready",
		Parent: &story.Number,
		Lane:   "platform",
		Title:  "Enable live tenant alert triage runner",
		Body:   "Connect the selected LLM endpoint behind the tenant consent check once data-boundary approval lands.",
	})
	if err != nil {
		return err
	}

	if _, err = claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:   "task",
		Status: "ready",
		Parent: &story.Number,
		Lane:   "platform",
		Title:  "Document per-tenant snapshot restore runbook",
		Body:   "Write operator steps for single-tenant dump, clone, and PITR restore drills.",
	}); err != nil {
		return err
	}

	if _, err = claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:   "task",
		Status: "ready",
		Parent: &story.Number,
		Verify: true,
		Title:  "Verify story: isolation tests, load probe, and full gate",
		Body:   "Runs automatically once all non-verify tasks in the story close.",
	}); err != nil {
		return err
	}

	// Review Deck Card 1: Trust-boundary SVG Question (blocks waitingTask).
	if _, err = claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:      "question",
		Parent:    &story.Number,
		Priority:  "urgent",
		ForPerson: true,
		Blocks:    []int64{waitingTask.Number},
		Title:     "Which LLM providers may receive customer alert data?",
		Choices: []string{
			"A: Zero-retention API with written tenant consent",
			"B: Self-hosted open-weight GPUs inside each cell",
		},
		Body: "Pilot tenant triage is blocked until an approved inference boundary is chosen.\n\n**Recommendation:** A, because it delivers the strongest triage quality with zero GPU ops while gating egress behind written consent.",
		Page: demoTrustBoundaryPage,
	}); err != nil {
		return fmt.Errorf("seed trust boundary question: %w", err)
	}

	// Review Deck Card 2: Interactive Trade-off Matrix Question.
	if _, err = claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "question",
		Parent:   &story.Number,
		Priority: "high",
		Title:    "Which tenant database isolation model should we commit to?",
		Choices: []string{
			"A: Shared schema + RLS",
			"B: Schema per tenant",
			"C: Database per tenant",
		},
		Body: "Compare blast radius, idle memory cost, migration fan-out, backup isolation, and exit cost before scaffolding migrations.\n\n**Recommendation:** C for regulated customers requiring hard isolation and single-tenant snapshots.",
		Page: demoMatrixPage,
	}); err != nil {
		return fmt.Errorf("seed trade-off matrix question: %w", err)
	}

	// Review Deck Card 3: Atomic 4-clause Proposed Decision with flaggable HTML clauses.
	if _, err = claude.CreateCard(ctx, demoProjectSlug, apitypes.CreateCard{
		Kind:     "decision",
		Parent:   &story.Number,
		Priority: "high",
		Title:    "Query timeout and threat-intel lock contract for alert closes",
		Body:     "## Context\n\nAlert close latency spiked during 200k-row threat-intel imports and single slow tenant ClickHouse queries.\n\n## Decision\n\n1. Recheck threat intel after the final alert lock without locking imports.\n2. Mark AI-closed alerts reopened by a human as missed until triaged.\n3. Return QUERY_TIMEOUT 5s after the 15s PostgreSQL statement limit.\n4. Probe ClickHouse with a 2s SELECT 1 after a tenant query timeout.\n\n## Consequences\n\nKeeps alert closes responsive without stalling background imports or falsely tripping cluster-wide circuit breakers.",
		Page:     demoClausesPage,
	}); err != nil {
		return fmt.Errorf("seed atomic decision: %w", err)
	}

	return nil
}

const demoStoryPage = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Tenant isolation and alert triage</title></head>
<body>
  <p class="lvk-lead"><strong>Goal:</strong> ship isolated tenant storage and consented alert triage with explicit human gates before real customer payloads leave a cell.</p>
  <div class="lvk-flow">
    <div class="lvk-step">1. Alert ingest</div>
    <span class="lvk-arrow">&rarr;</span>
    <div class="lvk-step">2. Consent gate</div>
    <span class="lvk-arrow">&rarr;</span>
    <div class="lvk-step">3. Triage &amp; lock check</div>
    <span class="lvk-arrow">&rarr;</span>
    <div class="lvk-step">4. Close &amp; audit</div>
  </div>
  <div class="lvk-kpis">
    <div class="lvk-kpi"><span class="lvk-kpi-value">50</span><span class="lvk-kpi-label">Synthetic tenants benchmarked</span></div>
    <div class="lvk-kpi"><span class="lvk-kpi-value">15s</span><span class="lvk-kpi-label">Postgres statement cap</span></div>
    <div class="lvk-kpi"><span class="lvk-kpi-value">2s</span><span class="lvk-kpi-label">ClickHouse probe timeout</span></div>
  </div>
</body>
</html>`

const demoTrustBoundaryPage = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>LLM data boundary</title></head>
<body>
  <p class="lvk-lead"><strong>Recommendation: A</strong> — strongest triage accuracy immediately with zero GPU operations, gated behind written tenant opt-in.</p>
  <div class="lvk-options">
    <section class="lvk-option recommended">
      <h2>A: Zero-retention API + consent <span class="lvk-badge accent">Recommended</span></h2>
      <div class="lvk-diagram">
        <svg viewBox="0 0 460 176" role="img" aria-label="Option A data flow diagram showing alert data passing through a consent gate over TLS to a zero-retention LLM API">
          <defs>
            <marker id="arrAw" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
              <path d="M0,0 L8,4 L0,8 Z" fill="var(--warn)" />
            </marker>
            <marker id="arrAp" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
              <path d="M0,0 L8,4 L0,8 Z" fill="var(--accent)" />
            </marker>
          </defs>
          <rect x="10" y="16" width="244" height="128" rx="8" class="lvk-svg-zone" />
          <text x="22" y="36" class="lvk-svg-sub">Customer Cell (Private)</text>
          <rect x="22" y="56" width="90" height="62" rx="6" class="lvk-svg-box" />
          <text x="67" y="83" text-anchor="middle" class="lvk-svg-label">Alert Data</text>
          <text x="67" y="102" text-anchor="middle" class="lvk-svg-sub">Tenant logs</text>
          <rect x="142" y="56" width="100" height="62" rx="6" class="lvk-svg-box-accent" />
          <text x="192" y="83" text-anchor="middle" class="lvk-svg-label">Consent Gate</text>
          <text x="192" y="102" text-anchor="middle" class="lvk-svg-sub">Opt-in required</text>
          <line x1="112" y1="87" x2="138" y2="87" class="lvk-svg-arrow-accent" marker-end="url(#arrAp)" />
          <rect x="318" y="16" width="132" height="128" rx="8" class="lvk-svg-zone-warn" />
          <text x="384" y="36" text-anchor="middle" class="lvk-svg-sub">External Provider</text>
          <rect x="330" y="56" width="108" height="62" rx="6" class="lvk-svg-box-warn" />
          <text x="384" y="83" text-anchor="middle" class="lvk-svg-label">ZR LLM API</text>
          <text x="384" y="102" text-anchor="middle" class="lvk-svg-sub">0-day retention</text>
          <line x1="242" y1="87" x2="326" y2="87" class="lvk-svg-arrow-warn" marker-end="url(#arrAw)" />
          <text x="286" y="76" text-anchor="middle" class="lvk-svg-sub">TLS</text>
          <text x="286" y="164" text-anchor="middle" fill="var(--warn)" font-size="12" font-weight="600">Leaves private cell</text>
        </svg>
      </div>
      <p class="lvk-caption"><strong>What this shows:</strong> Only tenants who sign written opt-in send alert payloads over TLS out of their private cell to a zero-retention LLM vendor; unconsented tenants are skipped.</p>
      <div class="lvk-rationale">
        <p class="lvk-win"><strong>Why it wins:</strong> Strongest triage accuracy right away with zero GPU hardware to buy or maintain.</p>
        <p class="lvk-neutral"><strong>Neutral / condition:</strong> Requires written consent per pilot tenant before their alerts can use an external vendor.</p>
        <p class="lvk-hurt"><strong>Where it hurts:</strong> Alert payloads still cross the cell boundary, so unconsented tenants cannot be triaged automatically.</p>
      </div>
      <button type="button" data-lorvik-choice="A">Choose A</button>
    </section>

    <section class="lvk-option">
      <h2>B: Self-hosted open-weight GPUs <span class="lvk-badge good">Zero egress</span></h2>
      <div class="lvk-diagram">
        <svg viewBox="0 0 460 176" role="img" aria-label="Option B data flow diagram showing alert data staying inside the customer cell on self-hosted GPU nodes">
          <defs>
            <marker id="arrBg" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
              <path d="M0,0 L8,4 L0,8 Z" fill="var(--good)" />
            </marker>
          </defs>
          <rect x="10" y="16" width="440" height="128" rx="8" class="lvk-svg-zone" />
          <text x="22" y="36" class="lvk-svg-sub">Customer Cell (Data never exits)</text>
          <rect x="28" y="56" width="110" height="62" rx="6" class="lvk-svg-box" />
          <text x="83" y="83" text-anchor="middle" class="lvk-svg-label">Alert Data</text>
          <text x="83" y="102" text-anchor="middle" class="lvk-svg-sub">Tenant logs</text>
          <rect x="176" y="56" width="124" height="62" rx="6" class="lvk-svg-box-good" />
          <text x="238" y="83" text-anchor="middle" class="lvk-svg-label">Open-Weight LLM</text>
          <text x="238" y="102" text-anchor="middle" class="lvk-svg-sub">Quality unproven</text>
          <rect x="336" y="56" width="98" height="62" rx="6" class="lvk-svg-box-warn" />
          <text x="385" y="83" text-anchor="middle" class="lvk-svg-label">GPU Fleet</text>
          <text x="385" y="102" text-anchor="middle" class="lvk-svg-sub">New ops load</text>
          <line x1="138" y1="87" x2="172" y2="87" stroke="var(--good)" stroke-width="2" marker-end="url(#arrBg)" />
          <line x1="300" y1="87" x2="332" y2="87" class="lvk-svg-arrow" />
          <text x="230" y="164" text-anchor="middle" fill="var(--good)" font-size="12" font-weight="600">Stays inside private cell</text>
        </svg>
      </div>
      <p class="lvk-caption"><strong>What this shows:</strong> Alerts never leave the private cell boundary, but each cell must operate dedicated GPUs running open-weight models whose triage accuracy is not yet benchmarked.</p>
      <div class="lvk-rationale">
        <p class="lvk-win"><strong>Why it wins:</strong> Hard data residency — alerts never leave the private cell, so no external consent gate is needed.</p>
        <p class="lvk-neutral"><strong>Neutral / condition:</strong> Open-weight triage accuracy is unbenchmarked; quality may match or trail hosted models depending on fine-tuning.</p>
        <p class="lvk-hurt"><strong>Where it hurts:</strong> Adds dedicated GPU hosts, capacity planning, and ongoing model-ops burden inside every cell.</p>
      </div>
      <button type="button" data-lorvik-choice="B">Choose B</button>
    </section>
  </div>
  <details>
    <summary>Background context</summary>
    <p>Synthetic alerts were benchmarked during development only. No inference provider is approved for live customer alert payloads until this question is answered.</p>
  </details>
</body>
</html>`

const demoMatrixPage = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Tenant database isolation matrix</title></head>
<body>
  <p class="lvk-lead"><strong>Recommendation: C</strong> — click any cell in the matrix below to inspect why each score holds.</p>
  <div class="lvk-matrix">
    <table>
      <thead>
        <tr>
          <th>Dimension</th>
          <th>A: Shared + RLS</th>
          <th>B: Schema per tenant</th>
          <th>C: Database per tenant <span class="lvk-badge accent">Recommended</span></th>
        </tr>
      </thead>
      <tbody>
        <tr>
          <td><strong>Blast radius</strong></td>
          <td data-lorvik-why="A — Every table is shared; one missing WHERE clause or RLS bug can expose another tenant's rows.">Logical (40%)<div class="lvk-bar"><div class="lvk-bar-fill warn" style="width:40%"></div></div></td>
          <td data-lorvik-why="B — Separate schemas stop casual cross-tenant joins, while still sharing one Postgres memory pool and WAL.">Namespace (68%)<div class="lvk-bar"><div class="lvk-bar-fill accent" style="width:68%"></div></div></td>
          <td class="is-active" data-lorvik-why="C — Separate physical databases make cross-tenant queries impossible at the engine boundary.">Hard DB wall (98%)<div class="lvk-bar"><div class="lvk-bar-fill good" style="width:98%"></div></div></td>
        </tr>
        <tr>
          <td><strong>Per-tenant idle cost</strong></td>
          <td data-lorvik-why="A — Idle tenants consume no extra connection pools or catalog memory.">Near zero (95%)<div class="lvk-bar"><div class="lvk-bar-fill good" style="width:95%"></div></div></td>
          <td data-lorvik-why="B — Extra catalog tables add mild bloat, though connections stay pooled in one database.">Low overhead (76%)<div class="lvk-bar"><div class="lvk-bar-fill good" style="width:76%"></div></div></td>
          <td data-lorvik-why="C — Each active database needs pooled connections and cache warmup, raising baseline RAM.">Pool per DB (42%)<div class="lvk-bar"><div class="lvk-bar-fill warn" style="width:42%"></div></div></td>
        </tr>
        <tr>
          <td><strong>Migration fan-out</strong></td>
          <td data-lorvik-why="A — One schema migration upgrades every tenant atomically in seconds.">Single run (96%)<div class="lvk-bar"><div class="lvk-bar-fill good" style="width:96%"></div></div></td>
          <td data-lorvik-why="B — Runner loops across every schema; a midway failure leaves tenants on mixed versions.">Loop schemas (54%)<div class="lvk-bar"><div class="lvk-bar-fill warn" style="width:54%"></div></div></td>
          <td data-lorvik-why="C — Must orchestrate parallel migrations, retries, and per-DB version tracking across N databases.">Rolling runner (34%)<div class="lvk-bar"><div class="lvk-bar-fill bad" style="width:34%"></div></div></td>
        </tr>
        <tr>
          <td><strong>Backup &amp; restore</strong></td>
          <td data-lorvik-why="A — Postgres cannot restore one tenant from a shared backup without custom row-extraction scripts.">Custom export (25%)<div class="lvk-bar"><div class="lvk-bar-fill bad" style="width:25%"></div></div></td>
          <td data-lorvik-why="B — Single-schema dump and restore work cleanly, though PITR still rewinds the whole DB.">pg_dump schema (72%)<div class="lvk-bar"><div class="lvk-bar-fill accent" style="width:72%"></div></div></td>
          <td data-lorvik-why="C — Drop, clone, or restore a single customer database with standard Postgres tooling.">Native snapshot (98%)<div class="lvk-bar"><div class="lvk-bar-fill good" style="width:98%"></div></div></td>
        </tr>
        <tr>
          <td><strong>Reversibility</strong></td>
          <td data-lorvik-why="A — Moving a regulated customer to a dedicated region requires backfilling and rewriting row filters.">Hard to split (30%)<div class="lvk-bar"><div class="lvk-bar-fill bad" style="width:30%"></div></div></td>
          <td data-lorvik-why="B — A single schema exports cleanly into its own database when a customer outgrows shared infra.">Easy to extract (80%)<div class="lvk-bar"><div class="lvk-bar-fill good" style="width:80%"></div></div></td>
          <td data-lorvik-why="C — Moving one customer to dedicated hardware is just a database snapshot plus pool update.">Already split (95%)<div class="lvk-bar"><div class="lvk-bar-fill good" style="width:95%"></div></div></td>
        </tr>
      </tbody>
    </table>
    <div class="lvk-matrix-why">C — Separate physical databases make cross-tenant queries impossible at the engine boundary.</div>
  </div>
  <div class="lvk-options">
    <section class="lvk-option">
      <h2>A: Shared schema + RLS</h2>
      <div class="lvk-rationale">
        <p class="lvk-win"><strong>Why it wins:</strong> Lowest idle RAM and one fast atomic migration for hundreds of small accounts.</p>
        <p class="lvk-hurt"><strong>Where it hurts:</strong> One missed policy leaks cross-tenant data and single-tenant restore needs custom scripts.</p>
      </div>
      <button type="button" data-lorvik-choice="A">Choose A</button>
    </section>
    <section class="lvk-option">
      <h2>B: Schema per tenant</h2>
      <div class="lvk-rationale">
        <p class="lvk-win"><strong>Why it wins:</strong> Separates tenant tables and allows schema export without extra connection pools.</p>
        <p class="lvk-hurt"><strong>Where it hurts:</strong> Shares WAL and PITR across tenants while migrations loop over every schema.</p>
      </div>
      <button type="button" data-lorvik-choice="B">Choose B</button>
    </section>
    <section class="lvk-option recommended">
      <h2>C: Database per tenant</h2>
      <div class="lvk-rationale">
        <p class="lvk-win"><strong>Why it wins:</strong> Hard isolation satisfies regulated tenants and makes backup, restore, and cell moves trivial.</p>
        <p class="lvk-hurt"><strong>Where it hurts:</strong> Higher pooled connection memory and rolling migration orchestration.</p>
      </div>
      <button type="button" data-lorvik-choice="C">Choose C</button>
    </section>
  </div>
</body>
</html>`

const demoClausesPage = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Alert-close timeout and lock contract</title></head>
<body>
  <p class="lvk-lead"><strong>Alert-close critical path:</strong> four coupled timing and locking rules that stand or fall together. Flag individual clauses in the interactive review below if any guarantee needs rework.</p>
  <div class="lvk-flow">
    <div class="lvk-step">1. Alert lock <span class="lvk-badge bad">Race</span></div>
    <span class="lvk-arrow">&rarr;</span>
    <div class="lvk-step">2. Threat-intel recheck <span class="lvk-badge warn">Policy</span></div>
    <span class="lvk-arrow">&rarr;</span>
    <div class="lvk-step">3. 15s PG cap + 5s grace <span class="lvk-badge good">Timeout</span></div>
    <span class="lvk-arrow">&rarr;</span>
    <div class="lvk-step">4. 2s ClickHouse probe <span class="lvk-badge good">Circuit</span></div>
  </div>
  <div class="lvk-kpis">
    <div class="lvk-kpi"><span class="lvk-kpi-value">200k</span><span class="lvk-kpi-label">Threat-intel rows imported without global lock</span></div>
    <div class="lvk-kpi"><span class="lvk-kpi-value">15s / 20s</span><span class="lvk-kpi-label">Postgres cap vs QUERY_TIMEOUT reply</span></div>
    <div class="lvk-kpi"><span class="lvk-kpi-value">2s</span><span class="lvk-kpi-label">ClickHouse SELECT 1 health probe</span></div>
  </div>
  <details>
    <summary>Why these 4 clauses stay grouped in one atomic decision</summary>
    <p>All four clauses govern the alert-close critical path under concurrent imports and slow tenant queries; splitting them creates mismatched timeout, dispute, and retry guarantees.</p>
  </details>
</body>
</html>`
