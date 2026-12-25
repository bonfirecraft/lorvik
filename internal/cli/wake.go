package cli

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/cli/cmdutil"
)

func newWake(a *app) *cobra.Command {
	var (
		timeout time.Duration
		limit   int
	)
	cmd := &cobra.Command{
		Use:   "wake",
		Short: "Wait on SSE until a board event concerns this chat",
		Long: `Block without polling until an event arrives on the board that concerns
this chat (an answer to your question, a reply on your card, a decision
settled, or work assigned to you), then print the events and exit 0.

When --timeout elapses with no event, prints a still-waiting status and exits 0
so an agent can decide whether to wait again or pick other work.

Examples:
  lorvik wake
  lorvik wake --timeout 2m --json`,
		Annotations: map[string]string{annotationNoNotice: "1"},
		Args:        usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			var cancel context.CancelFunc
			if timeout > 0 {
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
			a.ctx = ctx
			c, err := a.followClient(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return a.emitStillWaiting()
				}
				return err
			}
			c.Listener = true
			var woken []apitypes.Event
			f := &follower{
				c: c, now: a.f.Time, project: a.optSlug(), limit: limit, once: true, errOut: a.errOut(),
				renew:   func() error { return a.renewToken(ctx, c) },
				minWait: followMinBackoff, maxWait: followMaxBackoff, stable: followStable,
				print: func(pctx context.Context, wake []apitypes.Event) error {
					woken = append(woken, wake...)
					return a.printWake(pctx, wake)
				},
				held: a.printHeld,
			}
			if err := f.run(ctx); err != nil {
				return err
			}
			if len(woken) == 0 && timeout > 0 && ctx.Err() == context.DeadlineExceeded {
				return a.emitStillWaiting()
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.DurationVar(&timeout, "timeout", 0, "Optional maximum time to wait, e.g. 2m (0 waits until interrupted)")
	f.IntVarP(&limit, "limit", "L", defaultLimit, "Maximum events per wake batch")
	return cmd
}

func (a *app) emitStillWaiting() error {
	return a.emit(map[string]any{"status": "still_waiting", "events": []apitypes.Event{}}, func(p *cmdutil.Printer) {
		p.Line("still waiting: no new wake events before timeout")
	})
}
