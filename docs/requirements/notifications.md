# Notifications: Webhooks and Web Push

Lorvik reaches humans outside an open dashboard tab through two built-in mechanisms:

## 1. Browser Web Push (RFC 8291 / RFC 8292)

- Pure Go stdlib implementation with zero external push relay dependencies.
- VAPID P-256 keys are configured via `LORVIK_VAPID_PUBLIC_KEY` / `LORVIK_VAPID_PRIVATE_KEY` (`LORVIK_VAPID_SUBJECT`), or auto-generated once on first use and persisted in `server_keys`.
- Authenticated callers read the public key via `GET /api/v1/push/vapid-public-key`.
- Human users manage up to 10 browser subscriptions via `GET/POST/DELETE /api/v1/push/subscriptions`.
- Payloads are encrypted with `aes128gcm` and delivered asynchronously outside the request transaction. Project visibility is verified for every subscriber before sending; the actor who triggered the event is never pushed; endpoints returning HTTP `404` or `410` are automatically pruned.
- The dashboard registers `/sw.js` (`web/public/sw.js`) and focuses or opens the linked card on notification click.

## 2. Outbound Webhooks

- Org admins manage up to 50 webhooks per org via `GET/POST/PATCH/DELETE /api/v1/webhooks` and `POST /api/v1/webhooks/{id}/test` (or `lorvik webhook ls|create|test|rm`).
- Supported presets: `generic` (structured JSON), `slack`, `discord`, `telegram`, `ntfy`, and `custom` (Go `text/template` with `missingkey=zero`, `json` helper, and 64 KiB output cap).
- Semantic triggers: `question.asked`, `decision.proposed`, `card.answered`, `decision.settled`, `card.done`, `claim.expired`, `agent.join_requested`, and `*`.
- When a secret is configured, every request carries `X-Lorvik-Signature: sha256=<hex(HMAC-SHA256)>` and `X-Lorvik-Event: <trigger>`. Secrets are write-only (`has_secret` on read).
- Outbound URLs and resolved IPs are checked against loopback, link-local, RFC 1918, ULA, and CGNAT ranges (SSRF guard) and redirects are disabled unless `LORVIK_ALLOW_INSECURE_WEBHOOKS=true`.
- Consecutive delivery failures increment `failure_count` and automatically suspend the webhook at 10 failures. Webhook config changes emit admin-limited audit events (`webhook.created`, `webhook.updated`, `webhook.deleted`) containing only name and preset.
