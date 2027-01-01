package cli

import (
	"github.com/spf13/cobra"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/cli/cmdutil"
)

func newPulse(a *app) *cobra.Command {
	var (
		window string
		all    bool
	)
	cmd := &cobra.Command{
		Use:   "pulse",
		Short: "Show operational health and flow metrics",
		Long: `Print operational flow analytics: cards completed, median cycle and wait
times, question answer latency, active vs waiting vs blocked shares, thrashing
cards, actor scorecard, and story timelines.

Examples:
  lorvik pulse
  lorvik pulse --window 30d
  lorvik pulse --all --json`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := oneOf("window", window, "24h", "7d", "30d", "90d"); err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			proj := "all"
			if !all {
				if slug := a.optSlug(); slug != "" {
					proj = slug
				}
			}
			pulse, err := c.GetPulse(cmd.Context(), proj, window)
			if err != nil {
				return err
			}
			return a.emit(pulse, func(p *cmdutil.Printer) { printPulse(p, pulse) })
		},
	}
	cmd.Flags().StringVar(&window, "window", "7d", "Rolling window: 24h, 7d, 30d or 90d")
	cmd.Flags().BoolVar(&all, "all", false, "Aggregate across all visible projects")
	return cmd
}

func printPulse(p *cmdutil.Printer, pl apitypes.Pulse) {
	s := pl.Summary
	p.Line("Pulse (%s, project=%s)", pl.Window, pl.Project)
	p.Line("  completed: %d cards (%d stories)  cycle: %.1fh  wait: %.1fh  q-answer: %.1fh",
		s.CardsCompleted, s.StoriesCompleted, s.MedianCycleHours, s.MedianWaitHours, s.MedianQuestionHours)
	p.Line("  flow: %.1f%% active  %.1f%% waiting  %.1f%% blocked  |  expiry: %.1f%%  reopens: %d  bugs: %d",
		s.ActiveSharePct, s.WaitingSharePct, s.BlockedSharePct, s.ClaimExpiryRatePct, s.ReopenCount, s.BugsFiled)
	p.Line("  live: %d open questions  %d open decisions  %d stalled claims",
		pl.OpenQuestions, pl.DecisionsOpen, pl.StalledClaims)
	if len(pl.StalledClaimCards) > 0 {
		p.Line("")
		p.Line("Stalled claims (>2h):")
		for _, sc := range pl.StalledClaimCards {
			p.Line("  #%d  %.1fh  %s  (%s:%s)", sc.Number, sc.Hours, sc.Title, sc.Holder.Kind, sc.Holder.ID)
		}
	}
	if len(pl.ThrashingCards) > 0 {
		p.Line("")
		p.Line("Thrashing cards:")
		for _, tc := range pl.ThrashingCards {
			p.Line("  #%d  %-10s  %s  (%s)", tc.Number, tc.Status, tc.Title, tc.Reason)
		}
	}
	if len(pl.ActorScorecard) > 0 {
		p.Line("")
		p.Line("Actor scorecard:")
		for _, ac := range pl.ActorScorecard {
			h := ac.Actor.Kind + ":" + ac.Actor.ID
			if ac.Harness != "" {
				h += " (" + ac.Harness + ")"
			}
			p.Line("  %-26s  done=%d  q=%d  expired=%d  reopened=%d  cycle=%.1fh",
				h, ac.Completed, ac.QuestionsAsked, ac.ExpiredClaims, ac.Reopened, ac.MedianCycleHours)
		}
	}
}
