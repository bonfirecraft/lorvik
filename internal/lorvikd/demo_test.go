package lorvikd

import (
	"bytes"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/bonfirecraft/lorvik/internal/client"
	"github.com/bonfirecraft/lorvik/internal/config"
	"github.com/bonfirecraft/lorvik/internal/logging"
	"github.com/bonfirecraft/lorvik/internal/server"
	"github.com/bonfirecraft/lorvik/internal/store"
	"github.com/bonfirecraft/lorvik/web"
)

func TestSeedDemoPopulatesShowcaseWorkspace(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "demo.db")
	st, err := store.Open(ctx, "sqlite:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	ui, err := web.FS()
	if err != nil {
		t.Fatal(err)
	}
	clock := newDemoClock(time.Now())
	srv, err := server.New(server.Deps{
		Config: config.Server{
			HTTPAddr:        "127.0.0.1:0",
			DatabaseURL:     "sqlite:" + dbPath,
			LogLevel:        "error",
			LogFormat:       "text",
			ShutdownTimeout: 5 * time.Second,
			AuthPassword:    true,
		},
		Logger: logging.New(&bytes.Buffer{}, "error", "text"),
		UI:     ui,
		Store:  serverStore{st},
		Now:    clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}

	token, seeded, err := seedDemo(ctx, st, srv.HTTP.Handler, clock, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("seedDemo failed: %v", err)
	}
	if !seeded || token == "" {
		t.Fatalf("seeded=%v token=%q, want true and non-empty token", seeded, token)
	}

	// Second call on the same database must be a no-op.
	_, seededAgain, err := seedDemo(ctx, st, srv.HTTP.Handler, clock, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("second seedDemo failed: %v", err)
	}
	if seededAgain {
		t.Fatalf("expected existing database to skip reseeding")
	}

	orgs, err := st.ListOrgs(ctx)
	if err != nil || len(orgs) != 1 || orgs[0].Name != demoOrgName {
		t.Fatalf("orgs = %+v, err=%v; want %q", orgs, err, demoOrgName)
	}

	// Confirm the seeded history produces real Pulse metrics, stalled claims, and thrashing signals.
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: srv.HTTP.Handler, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	defer hs.Close()
	c, err := client.New("http://"+ln.Addr().String(), token)
	if err != nil {
		t.Fatal(err)
	}
	pulse, err := c.GetPulse(ctx, demoProjectSlug, "7d")
	if err != nil {
		t.Fatalf("GetPulse failed: %v", err)
	}
	if pulse.Summary.MedianCycleHours <= 0 || pulse.Summary.MedianQuestionHours <= 0 {
		t.Errorf("want non-zero cycle/question medians, got %+v", pulse.Summary)
	}
	if len(pulse.ThrashingCards) == 0 {
		t.Errorf("want at least one thrashing card in demo workspace")
	}
	if len(pulse.StalledClaimCards) < 2 {
		t.Errorf("want 2 stalled claims (active task and post-delivery bug), got %+v", pulse.StalledClaimCards)
	}
	var sumDone int
	for _, d := range pulse.DailyActivity {
		sumDone += d.Completed
	}
	if sumDone != pulse.Summary.CardsCompleted {
		t.Errorf("daily completed sum %d != summary %d", sumDone, pulse.Summary.CardsCompleted)
	}
	// Verify isolation story's doneTask did not collapse to 0s cycle time.
	var isolationWorkingHours float64
	for _, tl := range pulse.StoryTimelines {
		if tl.HasVerify && tl.DoneChildren == 1 {
			for _, seg := range tl.Segments {
				if seg.State == "working" {
					isolationWorkingHours += seg.Hours
				}
			}
		}
	}
	if isolationWorkingHours < 2.0 {
		t.Errorf("want isolation story working duration >= 2h (monotonic clock), got %.2fh", isolationWorkingHours)
	}
}

func TestDemoFlagValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"rejects postgres url", []string{"--db", "postgres://user:pass@localhost/db"}, "only supports SQLite"},
		{"rejects zero port", []string{"--addr", "127.0.0.1:0"}, "fixed port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := newDemo(&bytes.Buffer{}, &bytes.Buffer{})
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if err == nil || !bytes.Contains([]byte(err.Error()), []byte(tc.want)) {
				t.Fatalf("args=%v err=%v, want substring %q", tc.args, err, tc.want)
			}
		})
	}
}
