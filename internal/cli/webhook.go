package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/cli/cmdutil"
)

func newWebhook(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "webhook",
		Short: "Manage outbound notification webhooks (admins)",
		Long: `Configure outbound webhooks for Slack, Discord, Telegram, ntfy, generic
signed JSON, or custom Go text/templates.

Examples:
  lorvik webhook ls
  lorvik webhook create --name slack --url https://hooks.slack.com/... --preset slack --event question.asked --event decision.proposed
  lorvik webhook test 106666050296328901
  lorvik webhook rm 106666050296328901`,
	}
	cmd.AddCommand(
		newWebhookLs(a),
		newWebhookCreate(a),
		newWebhookTest(a),
		newWebhookRm(a),
	)
	return cmd
}

func newWebhookLs(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "ls",
		Short: "List configured webhooks",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			list, err := c.ListWebhooks(cmd.Context())
			if err != nil {
				return err
			}
			return a.emit(list, func(p *cmdutil.Printer) {
				if len(list.Items) == 0 {
					p.Line("no webhooks configured")
					return
				}
				for _, w := range list.Items {
					proj := "all"
					if w.Project != "" {
						proj = w.Project
					}
					p.Line("%s  %-16s  %-8s  %-9s  proj=%s  events=%s  fails=%d",
						w.ID, w.Name, w.Preset, w.Status, proj, strings.Join(w.Events, ","), w.FailureCount)
				}
			})
		},
	}
}

func newWebhookCreate(a *app) *cobra.Command {
	var (
		name, targetURL, secret, preset, project, tmpl string
		events                                         []string
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an outbound webhook",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if name == "" || targetURL == "" {
				return cmdutil.Usagef("--name and --url are required")
			}
			if preset == "" {
				preset = "generic"
			}
			if len(events) == 0 {
				events = []string{"question.asked", "decision.proposed"}
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			w, err := c.CreateWebhook(cmd.Context(), apitypes.CreateWebhook{
				Name:     name,
				URL:      targetURL,
				Secret:   secret,
				Project:  project,
				Preset:   preset,
				Events:   events,
				Template: tmpl,
			})
			if err != nil {
				return err
			}
			return a.emit(w, func(p *cmdutil.Printer) {
				p.Line("created webhook %s  %s (%s) -> %s", w.ID, w.Name, w.Preset, w.URL)
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "Webhook name (required)")
	f.StringVar(&targetURL, "url", "", "Target HTTP(S) URL (required)")
	f.StringVar(&secret, "secret", "", "Optional HMAC-SHA256 signing secret")
	f.StringVar(&preset, "preset", "generic", "generic, slack, discord, telegram, ntfy, or custom")
	f.StringVar(&project, "scope-project", "", "Limit to one project slug (omit for all projects)")
	f.StringArrayVar(&events, "event", nil, "Trigger event (repeatable; default question.asked, decision.proposed)")
	f.StringVar(&tmpl, "template", "", "Go text/template body (required when --preset custom)")
	return cmd
}

func newWebhookTest(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "test <id>",
		Short: "Send a test delivery to a webhook",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			res, err := c.TestWebhook(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.emit(res, func(p *cmdutil.Printer) {
				status := "OK"
				if !res.OK {
					status = "FAILED"
				}
				extra := ""
				if res.Error != "" {
					extra = "  error=" + res.Error
				}
				p.Line("%s  http=%d  %dms%s", status, res.StatusCode, res.DurationMs, extra)
			})
		},
	}
}

func newWebhookRm(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "rm <id>",
		Short: "Delete a webhook",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			if err := c.DeleteWebhook(cmd.Context(), args[0]); err != nil {
				return err
			}
			return a.emit(map[string]any{"id": args[0], "deleted": true}, func(p *cmdutil.Printer) {
				p.Line("deleted webhook %s", fmt.Sprint(args[0]))
			})
		},
	}
}
