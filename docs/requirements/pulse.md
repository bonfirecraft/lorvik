# Operational Pulse Analytics

`GET /api/v1/pulse?project=<all|slug>&window=<24h|7d|30d|90d>` (CLI: `lorvik pulse`, dashboard: `/pulse`) derives operational health and flow metrics from existing cards, claims, and events across the caller's visible projects:

- **Summary KPIs**: `cards_completed`, `stories_completed`, `median_cycle_hours`, `median_wait_hours`, `median_question_hours`, `active_share_pct` / `waiting_share_pct` / `blocked_share_pct`, `claim_expiry_rate_pct`, `reopen_count`, `bugs_filed` (`fixes` links), `human_attention_events`, plus live counts (`open_questions`, `decisions_open`, `stalled_claims`).
- **Thrashing & stalled radar**: top cards ranked by reopens, expired claims, waiting bounces, and high comment churn, with a human-readable reason.
- **Actor & harness scorecard**: per-actor throughput (`completed`), `questions_asked`, `expired_claims`, `reopened`, `median_cycle_hours`, and agent `harness`.
- **Visual story timelines**: up to 12 stories active or updated in the window, broken down into `ready`, `working`, `waiting`, `verify`, and `done` phase segments alongside each story's verification gate indicator (`.story-gate-pill`).
- **Dashboard integration** (`views/PulseView.vue`, `components/CommandPalette.vue`): uses the `.page` layout, `ScopeSelect` (`?scope=all` / selected project), `.cells` time-window toggles (`aria-pressed`), opens cards in `CardPanel` via `CardLink` (also supported from `CommandPalette` on `/pulse`), and refreshes live on `card.*` events via `useEventRefresh`.
