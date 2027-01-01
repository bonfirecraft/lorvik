# Lorvik: v0.2+ Product Roadmap

Status: implemented on branch `visual-first-and-roadmap`, 2026-12-25. This document captures the five product stories beyond the initial four-phase build in [plan.md](plan.md).

## Guiding boundaries

- **Lorvik is the coordination board, never an agent harness.** Lorvik never spawns headless agent processes, manages local worktrees, or owns model loops. Harnesses and desktop clients connect outbound to `lorvikd`.
- **Visual-first for humans, structured for agents.** Humans scan; agents write. Spending extra tokens on visual HTML pages and structured layout beats walls of monochrome prose, while keeping full depth one click away so the reader chooses detail per card.
- **Forge-agnostic by design.** Git metadata comes from the local repo through the CLI and agent rather than coupling `lorvikd` to a single forge API.

---

## Story 1: Visual-First Pages & Auto-Organized Text UI

Status: implemented on branch `visual-first-and-roadmap`.

- **CLI `--page-file` parity**: Add `--page-file` to `lorvik decide` and `lorvik decisions edit` so stories, tasks, questions, decisions, and notes all attach visual HTML pages in one command.
- **Injected Lorvik Visual Kit**: Pre-inject `<style id="lorvik-ui">` inside the sandboxed page `srcdoc` frame (`web/src/lib/pageFrame.ts`) providing Wayfind light/dark tokens and semantic classes (`.lvk-lead`, `.lvk-options`, `.lvk-option.recommended`, `.lvk-kpis`, `.lvk-flow`, `.lvk-callout`, `.lvk-pick`, `<details>`) with `<html data-lorvik-ui="bare">` opt-out and `bg-canvas` iframe background.
- **Interactive choice staging**: Clicking `[data-lorvik-choice]` inside a sandboxed question page posts `{ lorvikPickChoice }` to the dashboard, staging and highlighting the matched choice in `AnswerForm` for human confirmation without ever auto-submitting.
- **Auto-organized plain Markdown & comments**: Upgrade `renderMarkdown` (`web/src/lib/visualMarkdown.ts`) to render GitHub-style callout alerts (`[!NOTE]`..`[!CAUTION]`), side-by-side Question option grids with `Good:`/`Bad:` badges and `Recommendation:` highlight, Decision section cards (`## Context`, `## Decision`, `## Consequences`), and `Done:`/`Checks:`/`Left:`/`Gotcha:` status pills—plus progressive collapse of long older comments in `CardComments.vue`.
- **Visual-first skill default**: Update `skills/lorvik/` so stories, questions, decisions, and design/architecture notes include a visual HTML page by default.

---

## Story 2: Lean `lorvik mcp`, 3-Tier Live Session Wake & Human Notifications

- **Ultra-lean `lorvik mcp` (Desktop & IDE agents)**: A stdio MCP subcommand inside the existing `lorvik` binary exposing ~5 high-level workflow tools (`board_context`, `card_work`, `card_comment`, `ask_or_decide`, `wait_for_wake`) under ~1,000 schema tokens total—zero admin, org, member, or token endpoints. Holds one outbound SSE stream to `lorvikd`, working across NAT and self-hosted deployments.
- **3-tier live session wake (no harness spawning)**:
  1. **True idle push**: Claude Code MCP Channels (`--channels`) and native Pi/OpenCode extensions push wake events straight into warm idle sessions with no running tool call and no 30-minute timer ceiling.
  2. **Host-managed async (`io.modelcontextprotocol/tasks`, `2026-07-28` spec)**: When an MCP host negotiates `capabilities.tasks`, `wait_for_wake` returns a durable task handle (`working` / `input_required`) so the host waits without burning LLM turns.
  3. **Universal heartbeat-kept blocking wait**: For standard MCP clients and CLI shells (`lorvik wait`), emit MCP `notifications/progress` every ~25s (`resetTimeoutOnProgress`) over SSE and return a clean `{status: "still_waiting"}` envelope if a client hits a hard wall-clock ceiling.
- **Reaching the human**: Built-in VAPID Web Push in `lorvikd` + Vue dashboard (zero third-party dependency for self-hosters), plus generic outbound webhooks with configurable payload templates and presets (Slack, Discord, Telegram, ntfy, HMAC-signed JSON).

---

## Story 3: Forge-Agnostic Git Metadata & Built-in Story Verification Gate

- **Auto-captured Git snapshot**: When `lorvik start` or `lorvik done` runs inside a Git checkout (opt-out with `--no-git`), capture `branch`, `base_commit`, `head_commit`, `commit_count`, `diff_stat`, and capped `files_touched`, plus generic typed external `links[]` (`review`, `commit`, `ci`, `preview`). Render compact chips on tiles/cards and surface overlapping `files_touched` warnings across active cards.
- **Built-in Story Verification Gate**: Support `--verify` on a story child (or story gate slot) that implicitly waits for all non-verify sibling tasks in the story to settle—eliminating N manual `blocks` links and ELK Map spiderwebs—and render it as a docked CI-style Gate footer bar on the Story instead of a peer board card.

---

## Story 4: Post-Delivery Bug / Follow-Up Links & First-Class Image Attachments

- **Post-delivery bugs on closed stories**: Delivered stories remain `done` so original completion and fold records stay intact. Add a first-class `fixes` / `follow-up` link with a one-click "Report bug" action on any closed story, rendered in a dedicated "Bugs & Follow-ups" section on the story detail and Map, plus a human-only reopen escape hatch for accidental closes.
- **First-class image & screenshot attachments**: Support `lorvik attach <card> <file>` in CLI/MCP and clipboard paste (`Ctrl+V`) / drag-and-drop in the dashboard, rendered as inline thumbnails and lightboxes on cards and comments.

---

## Story 5: Operational Pulse Analytics

Derived from existing `events` and `claims` tables with minimal schema overhead:

- **Thrashing / stalled card radar**: Highlight cards with >=2 claim expirations, releases, or reopens.
- **Time breakdown**: Active agent work vs. blocked-on-human (`Awaiting you` latency) vs. shared-resource lock wait.
- **Agent & harness scorecard**: Completed cards, median cycle time, reopen/rework rate, and on-duty `behalf` alignment (`Kept` vs. `Changed`).
- **Visual Story timeline**: Horizontal swimlane bar per story showing parallel agent claims, lock waits, and human-wait gaps over time.
