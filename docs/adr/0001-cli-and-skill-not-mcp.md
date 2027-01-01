# 0001: Agents use a CLI and a skill, plus an ultra-lean workflow MCP

Status: amended, 2026-12-25 (originally accepted 2026-10-18)

## Context

Agents need to read and change Lorvik state from inside Claude Code, Codex, OpenCode, Gemini CLI, Copilot CLI and others. MCP servers are one option; a CLI plus a SKILL.md is the other. MCP tool definitions occupy context on every turn and fix the surface at connection time. Every harness can run a shell command and most now load the Agent Skills format.

## Original Decision (2026-10-18)

Agents access Lorvik primarily through the `lorvik` CLI and the skill in `skills/lorvik/`, keeping zero per-turn tool bloat for shell-capable CLI agents.

## Amendment (2026-12-25)

Desktop and IDE agents without persistent shell runners—and harnesses supporting MCP Channels or MCP Tasks—benefit from a native stdio MCP transport for live session wake over outbound SSE without turning Lorvik into an agent harness.

We therefore ship `lorvik mcp [--channel]` inside the existing `lorvik` binary with a strict surface budget:
- Exactly **5 workflow tools** (`board_context`, `card_work`, `card_comment`, `ask_or_decide`, `wait_for_wake`), totaling under 1,000 schema tokens.
- **Zero** admin, org, member, token, or webhook management tools—those remain strictly CLI/REST/Dashboard.
- **3-tier live wake**: `--channel` idle SSE push, MCP Tasks (`tasks/get|list|result|cancel`), and 25-second `notifications/progress` + `{status: "still_waiting"}` universal fallback.

## Consequences

CLI agents continue using `lorvik` + `skills/lorvik/` with zero per-turn MCP token overhead. Desktop and IDE agents gain first-class Lorvik integration and live session wake with minimal context cost, while preserving the hard boundary that Lorvik never spawns headless agent processes.
