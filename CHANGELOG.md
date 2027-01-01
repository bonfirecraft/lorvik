# Changelog

Every release has one section here, titled `## [X.Y.Z] - YYYY-MM-DD`. The release workflow publishes that section as the release notes and refuses a release without it (docs/requirements/release.md, section 2.5).

## [Unreleased]

- First public release: the `lorvikd` server with its embedded Vue 3 dashboard, the `lorvik` CLI, and the `skills/lorvik` agent skill.
- SQLite is the default database (WAL mode and FTS5). Set `LORVIK_DATABASE_URL` to a PostgreSQL connection string to run against PostgreSQL 15+ (tested on Percona Distribution for PostgreSQL 19).
- Review Deck (`/review`) and Visual Kit: keyboard-driven triage queue for open questions and proposed decisions, sandboxed HTML pages (`--page-file` across cards, decisions, and notes) with Wayfind light/dark styling, `[data-lorvik-choice]` staging, and per-clause flagging on atomic decisions (capped at 5 coupled clauses per decision).
- Auto-organized Markdown rendering with callout alerts, side-by-side option grids with `Good:`/`Bad:` badges, decision section cards, comment status pills, and collapsible older comments.
- Lean stdio MCP server (`lorvik mcp`) exposing 5 tools (`board_context`, `card_work`, `card_comment`, `ask_or_decide`, `wait_for_wake`) under 1,000 schema tokens, with `--channel` push, MCP Tasks (`2026-07-28`) async handles, and 25s progress heartbeats over SSE.
- Live session wake without polling via `lorvik wake` and `lorvik watch`.
- Forge-agnostic Git metadata captured on `lorvik start` and `lorvik done` (`--no-git` to opt out), typed external links (`review`, `commit`, `ci`, `preview`), and active file-overlap warnings.
- Docked CI-style story verification gates (`--verify` implicitly waits on non-verify siblings), post-delivery bug links (`--fixes`), inline image attachments (`lorvik attach`, paste, drag-and-drop), and live Map card creation.
- Operational Pulse analytics (`/pulse`, `lorvik pulse`) with task-scoped median cycle time, ready-only question/decision counts, daily throughput vs human asks, stalled claims (`>2h`), thrashing cards, reopen attribution, actor scorecards, per-project breakdown, and horizontal story timelines.
- Built-in RFC 8291/8292 VAPID Web Push and HMAC-signed outbound webhooks (`lorvik webhook`) supporting `generic`, `slack`, `discord`, `telegram`, `ntfy`, and Go `text/template` `custom` presets with SSRF checks.
- First-run ergonomics: `lorvikd demo` pre-seeded showcase workspace (`Acme Cloud` / `Signal Engine`), `install.sh --all` / `--server` (`LORVIK_INSTALL_SERVER=1`), Wayfind SVG favicon, and Open Graph/Twitter meta tags.
- Antigravity harness detection (`ANTIGRAVITY_CONVERSATION_ID`) and admin-agent project creation via `lorvik init --create`.
- Bumped dashboard package manager pin to `bun@1.5.0`.

## [0.1.0-rc.2] - 2026-12-20

- Updated Go module path, container image (`ghcr.io/bonfirecraft/lorvikd`), and repository references to `bonfirecraft`.
- Pinned shared GitHub Actions workflows to `bonfirecraft/.github@v2.0.0`.

## [0.1.0-rc.1] - 2026-12-06

- Trial prerelease of the first release: the `lorvikd` server with its embedded dashboard, the `lorvik` CLI, and the agent skill.
- Not for production: the database schema may still change before 0.1.0, and an upgrade may then need a fresh database.
