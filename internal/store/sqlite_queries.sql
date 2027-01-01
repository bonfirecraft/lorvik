-- SQLite static query overrides. Positional parameter numbers match the generated sqlc PostgreSQL statements.

-- Each statement here uses SQLite syntax and ?N bindings; statements absent from this file pass through unchanged.

-- name: CardParkedFrom :one
SELECT coalesce(json_extract(payload, '$.from'), '') AS from_status FROM events
WHERE org_id = ?1 AND subject_type = ?2 AND subject_id = ?3
  AND type = ?4 AND json_extract(payload, '$.to') = ?5
ORDER BY id DESC LIMIT 1

-- name: CardsCreatedInSession :many
SELECT subject_id FROM events
WHERE org_id = ?1 AND subject_type = ?2 AND subject_id IN (SELECT value FROM json_each(?3))
  AND type = ?4 AND actor_kind = ?5 AND actor_id = ?6 AND actor_session = ?7

-- name: CountCardAttachments :one
SELECT count(*) FROM card_attachments WHERE card_id = ?1

-- name: CountCardsByStatus :many
SELECT status, count(*) AS n FROM cards
WHERE project_id = ?1 GROUP BY status

-- name: CountCardsOnBusyLanes :many
SELECT c.lane AS lane, count(*) AS cards FROM cards c
WHERE c.project_id = ?1
  AND c.status = ?2
  AND c.kind = ?3
  AND NOT EXISTS (SELECT 1 FROM claims cl WHERE cl.card_id = c.id)
  AND (c.assignee_id IS NULL OR (c.assignee_kind = ?4 AND c.assignee_id = ?5))
  AND NOT EXISTS (
      SELECT 1 FROM card_links l
      JOIN cards b ON b.id = l.from_card_id
      WHERE l.to_card_id = c.id AND l.kind = ?6 AND b.status >= 0)
  AND (c.parent_id IS NULL OR NOT EXISTS (
      SELECT 1 FROM cards p WHERE p.id = c.parent_id AND p.status = ?7))
  AND (NOT c.verify OR c.parent_id IS NULL OR NOT EXISTS (
      SELECT 1 FROM cards sib
      WHERE sib.parent_id = c.parent_id AND sib.id <> c.id AND NOT sib.verify AND sib.status >= 0))
  AND c.lane IS NOT NULL
  AND (EXISTS (SELECT 1 FROM cards w WHERE w.project_id = c.project_id AND w.status = ?8 AND w.lane = c.lane)
       OR EXISTS (SELECT 1 FROM locks k WHERE k.org_id = c.org_id AND k.name = c.lane AND k.expires_at > ?9))
GROUP BY c.lane
ORDER BY c.lane

-- name: CountChildrenByStatus :many
SELECT status, count(*) AS n FROM cards
WHERE parent_id = ?1 GROUP BY status

-- name: CountEventsAfter :one
SELECT count(*) FROM (
    SELECT 1 FROM events
    WHERE org_id = ?1
      AND (xid, id) > (?2, ?3)

      AND (?4 IS NULL OR project_id IS NULL OR project_id IN (SELECT value FROM json_each(?4)))
      AND (?5 IS NULL
           OR NOT (actor_kind = ?6 AND actor_id = ?5
                AND actor_session = ?7))
      AND (?8 IS NULL OR type NOT IN (SELECT value FROM json_each(?8))
           OR (?9 IS NOT NULL
               AND ((subject_type = 6 AND subject_id = ?9)
                    OR (actor_kind = 1 AND actor_id = ?9))))
    LIMIT ?10
) bounded

-- name: CountEventsBefore :one
SELECT count(*) FROM (
    SELECT 1 FROM events
    WHERE org_id = ?1
      AND (xid, id) < (?2, ?3)

      AND (?4 IS NULL OR project_id IS NULL OR project_id IN (SELECT value FROM json_each(?4)))
      AND (?5 IS NULL
           OR NOT (actor_kind = ?6 AND actor_id = ?5
                AND actor_session = ?7))
      AND (?8 IS NULL OR type NOT IN (SELECT value FROM json_each(?8))
           OR (?9 IS NOT NULL
               AND ((subject_type = 6 AND subject_id = ?9)
                    OR (actor_kind = 1 AND actor_id = ?9))))
    LIMIT ?10
) bounded

-- name: CountOpenQuestions :one
SELECT count(*) FROM cards
WHERE project_id IN (SELECT value FROM json_each(?1)) AND kind = ?2 AND status >= 0

-- name: CountOpenQuestionsBy :one
SELECT count(*) FROM cards
WHERE project_id IN (SELECT value FROM json_each(?1)) AND kind = ?2 AND status >= 0
  AND created_by_kind = ?3 AND created_by_id = ?4

-- name: CountOrgContents :one
SELECT (SELECT count(*) FROM projects p WHERE p.org_id = ?1 AND p.scope <> ?2) AS projects,
       (SELECT count(*) FROM cards c WHERE c.project_id IN (SELECT p.id FROM projects p WHERE p.org_id = ?1)) AS cards

-- name: DeleteCardSubscriptionsOfClosedCards :execrows
DELETE FROM card_subscriptions
WHERE NOT EXISTS (
    SELECT 1 FROM cards AS c
    WHERE c.id = card_subscriptions.card_id
      AND (c.status >= 0 OR coalesce(c.closed_at, c.updated_at) >= ?1))

-- name: DeleteCardSubscriptionsOfLostChats :execrows
DELETE FROM card_subscriptions
WHERE NOT EXISTS (
    SELECT 1 FROM agent_sessions AS s
    WHERE s.agent_id = card_subscriptions.agent_id
      AND s.session = card_subscriptions.session AND s.last_seen_at >= ?1)

-- name: EndAgentSessionGrant :one
UPDATE agent_session_grants SET status = ?1, updated_at = ?2
WHERE project_id = ?3 AND agent_id = ?4 AND session = ?5
  AND status > 0 AND ends_at <= ?6
RETURNING project_id, agent_id, session, rights, granted_by_user_id, ends_at, instructions, status, created_at, updated_at

-- name: EventXid :one
SELECT xid FROM events WHERE org_id = ?1 AND id = ?2

-- name: GetAgents :many
SELECT id, org_id, name, harness, machine, created_by_user_id, status, agent_join, created_at, updated_at FROM agents WHERE id IN (SELECT value FROM json_each(?1))

-- name: GetCardRevision :one
SELECT r.id, r.card_id, r.version, r.updated_by_kind, r.updated_by_id, r.created_at, r.title, r.body,
       COALESCE(
           (SELECT k.page FROM card_revisions k WHERE k.card_id = r.card_id AND k.version >= r.version AND k.page IS NOT NULL
            ORDER BY k.version LIMIT 1),
           (SELECT p.html FROM card_pages p WHERE p.card_id = r.card_id),
           '') AS page
FROM card_revisions r WHERE r.card_id = ?1 AND r.version = ?2

-- name: GetCards :many
SELECT id, org_id, project_id, number, parent_id, kind, status, drop_reason, priority, created_by_kind, created_by_id, assignee_kind, assignee_id, answer_relayed, for_person, verify, answered_by_kind, answered_by_id, answered_at, behalf_user_id, behalf_agent_id, behalf_kept_at, closed_at, folded_by_kind, folded_by_id, folded_at, version, page_bytes, attachment_count, created_at, updated_at, title, body, question_choices, answer, behalf_reason, behalf_session, branch, lane, folded_into, closing_note, git_info FROM cards WHERE id IN (SELECT value FROM json_each(?1))

-- name: GetClaims :many
SELECT card_id, org_id, project_id, actor_kind, actor_id, session, expires_at, created_at, lease_seconds, ending_announced_for FROM claims WHERE card_id IN (SELECT value FROM json_each(?1))

-- name: GetLock :one
SELECT id, org_id, holder_kind, holder_id, card_id, acquired_at, expires_at, name, session, purpose FROM locks WHERE org_id = ?1 AND name = ?2

-- name: GetNoteRevision :one
SELECT r.id, r.note_id, r.version, r.updated_by_kind, r.updated_by_id, r.title, r.body,
       COALESCE(
           (SELECT k.page FROM note_revisions k WHERE k.note_id = r.note_id AND k.version >= r.version AND k.page IS NOT NULL
            ORDER BY k.version LIMIT 1),
           (SELECT p.html FROM note_pages p WHERE p.note_id = r.note_id),
           '') AS page
FROM note_revisions r WHERE r.note_id = ?1 AND r.version = ?2

-- name: GetNotes :many
SELECT id, org_id, project_id, status, version, page_bytes, created_by_kind, created_by_id, updated_by_kind, updated_by_id, created_at, updated_at, slug, title, body FROM notes WHERE id IN (SELECT value FROM json_each(?1))

-- name: GetUsers :many
SELECT id, login, name, email, avatar_url, locale, timezone, status, agent_join, created_at, updated_at FROM users WHERE id IN (SELECT value FROM json_each(?1))

-- name: InsertCardSubscription :exec
INSERT INTO card_subscriptions (org_id, card_id, agent_id, session, created_at)
SELECT ?1, ?2, ?3, ?4, ?5
WHERE NOT EXISTS (
    SELECT 1 FROM card_subscriptions w
    WHERE w.card_id = ?2 AND w.agent_id = ?3 AND w.session = ?4)

-- name: InsertEvent :exec
INSERT INTO events (org_id, id, project_id, xid, type, actor_kind, actor_id, actor_session,
                    subject_type, subject_id, subject_number, payload)
VALUES (?1, ?2, ?3, COALESCE((SELECT MAX(xid) FROM events), 0) + 1, ?4, ?5, ?6, ?7,
        ?8, ?9, ?10, ?11)

-- name: InsertRefs :exec
INSERT INTO refs (source_type, source_id, target_type, target_id)
SELECT ?1, ?2, target_types.value, target_ids.value
FROM json_each(?3) AS target_types
JOIN json_each(?4) AS target_ids ON target_ids.key = target_types.key
ON CONFLICT DO NOTHING

-- name: LatestEventPosition :many
SELECT xid AS xid, id FROM events
WHERE org_id = ?1
  AND (?2 IS NULL OR project_id IS NULL OR project_id IN (SELECT value FROM json_each(?2)))
  AND (?3 IS NULL OR type NOT IN (SELECT value FROM json_each(?3))
       OR (?4 IS NOT NULL
           AND ((subject_type = 6 AND subject_id = ?4)
                OR (actor_kind = 1 AND actor_id = ?4))))
ORDER BY events.xid DESC, events.id DESC
LIMIT 1

-- name: ListAgentRequests :many
SELECT pm.project_id, pm.actor_kind, pm.actor_id, pm.role, pm.status, pm.rights, pm.granted_by_user_id, pm.created_at, pm.updated_at FROM project_members pm
JOIN projects p ON p.id = pm.project_id
WHERE pm.status = 0 AND pm.actor_kind = 2 AND pm.granted_by_user_id = ?1 AND p.org_id = ?2
ORDER BY pm.updated_at, pm.project_id, pm.actor_id

-- name: ListAgentSessionsByLabel :many
SELECT agent_id, session, name, created_at, last_seen_at FROM agent_sessions WHERE agent_id = ?1 AND session IN (SELECT value FROM json_each(?2))
ORDER BY last_seen_at DESC, session

-- name: ListAgents :many
SELECT id, org_id, name, harness, machine, created_by_user_id, status, agent_join, created_at, updated_at FROM agents
WHERE org_id = ?1 AND (?2 OR status >= 0)
ORDER BY status DESC, created_at, id

-- name: ListCardRevisions :many
SELECT id, card_id, version, updated_by_kind, updated_by_id, created_at, title FROM card_revisions
WHERE card_id = ?1 AND (?2 = 0 OR version < ?2)
ORDER BY version DESC
LIMIT ?3

-- name: ListCardSubscriptions :many
SELECT c.id AS card_id, c.project_id, p.slug AS project_slug, c.number, c.title, c.status,
       min(w.created_at) AS subscribed_at
FROM card_subscriptions w
JOIN cards c ON c.id = w.card_id
JOIN projects p ON p.id = c.project_id
WHERE w.agent_id = ?1 AND w.session = ?2 AND c.status >= 0
GROUP BY c.id, p.slug
ORDER BY min(w.created_at), c.id

-- name: ListComments :many
SELECT id, card_id, actor_kind, actor_id, body FROM comments
WHERE card_id = ?1 AND (?2 = 0 OR id < ?2)
ORDER BY id DESC
LIMIT ?3

-- name: ListEndedAgentSessionGrants :many
SELECT project_id, agent_id, session, rights, granted_by_user_id, ends_at, instructions, status, created_at, updated_at FROM agent_session_grants
WHERE status > 0 AND ends_at <= ?1
ORDER BY ends_at LIMIT ?2

-- name: ListEndingClaims :many
SELECT c.* FROM claims AS c
JOIN projects AS p ON p.id = c.project_id
WHERE c.expires_at > ?1
  AND c.expires_at - min(?2 * 1000000, COALESCE(c.lease_seconds, p.lease_seconds) * 250000) <= ?1
  AND c.ending_announced_for IS DISTINCT FROM c.expires_at
ORDER BY c.expires_at LIMIT ?3

-- name: ListEventsAfter :many

SELECT org_id, id, project_id, type, actor_kind, actor_id, actor_session, subject_type, subject_id, subject_number, payload, xid AS xid
FROM events
WHERE org_id = ?1
  AND (xid, id) > (?2, ?3)

  AND (?4 IS NULL OR project_id IS NULL OR project_id IN (SELECT value FROM json_each(?4)))
  AND (?5 IS NULL
       OR NOT (actor_kind = ?6 AND actor_id = ?5
                AND actor_session = ?7))
  AND (?8 IS NULL OR type NOT IN (SELECT value FROM json_each(?8))
       OR (?9 IS NOT NULL
           AND ((subject_type = 6 AND subject_id = ?9)
                OR (actor_kind = 1 AND actor_id = ?9))))
ORDER BY events.xid, events.id
LIMIT ?10

-- name: ListEventsBefore :many
SELECT org_id, id, project_id, type, actor_kind, actor_id, actor_session, subject_type, subject_id, subject_number, payload, xid AS xid
FROM (
    SELECT org_id, id, xid, project_id, type, actor_kind, actor_id, actor_session, subject_type, subject_id, subject_number, payload
    FROM events
    WHERE org_id = ?1
      AND (xid, id) < (?2, ?3)

      AND (?4 IS NULL OR project_id IS NULL OR project_id IN (SELECT value FROM json_each(?4)))
      AND (?5 IS NULL
           OR NOT (actor_kind = ?6 AND actor_id = ?5
                AND actor_session = ?7))
      AND (?8 IS NULL OR type NOT IN (SELECT value FROM json_each(?8))
           OR (?9 IS NOT NULL
               AND ((subject_type = 6 AND subject_id = ?9)
                    OR (actor_kind = 1 AND actor_id = ?9))))
    ORDER BY xid DESC, id DESC
    LIMIT ?10
) newest
ORDER BY newest.xid, newest.id

-- name: ListEventsForSubject :many
SELECT org_id, id, project_id, type, actor_kind, actor_id, actor_session, subject_type, subject_id, subject_number, payload, xid AS xid
FROM events
WHERE org_id = ?1 AND subject_type = ?2 AND subject_id = ?3
  AND type NOT IN (SELECT value FROM json_each(?4))
ORDER BY id DESC
LIMIT ?5

-- name: ListExpiredClaims :many
SELECT card_id, org_id, project_id, actor_kind, actor_id, session, expires_at, created_at, lease_seconds, ending_announced_for FROM claims WHERE expires_at <= ?1
ORDER BY expires_at LIMIT ?2

-- name: ListExpiredLocks :many
SELECT id, org_id, holder_kind, holder_id, card_id, acquired_at, expires_at, name, session, purpose FROM locks WHERE expires_at <= ?1 ORDER BY expires_at, id LIMIT ?2

-- name: ListNoteRevisions :many
SELECT id, note_id, version, updated_by_kind, updated_by_id, title FROM note_revisions
WHERE note_id = ?1 AND (?2 = 0 OR version < ?2)
ORDER BY version DESC
LIMIT ?3

-- name: ListReplies :many
WITH unseen AS (
  SELECT m.id, m.card_id, m.actor_kind, m.actor_id, m.body,
         count(*) OVER (PARTITION BY m.card_id) AS unseen,
         row_number() OVER (PARTITION BY m.card_id ORDER BY m.id DESC) AS rn
  FROM card_reads r
  JOIN comments m ON m.card_id = r.card_id AND m.id > r.seen_id
  WHERE r.actor_kind = ?3 AND r.actor_id = ?4 AND r.project_id = ?5
    AND NOT (m.actor_kind = r.actor_kind AND m.actor_id = r.actor_id)
)
SELECT id, card_id, actor_kind, actor_id, body, unseen, count(*) OVER () AS total
FROM unseen WHERE rn = 1 AND (?1 = 0 OR id < ?1)
ORDER BY id DESC LIMIT ?2

-- name: LockAgent :one
SELECT id, org_id, name, harness, machine, created_by_user_id, status, agent_join, created_at, updated_at FROM agents WHERE id = ?1

-- name: LockCard :one
SELECT id, org_id, project_id, number, parent_id, kind, status, drop_reason, priority, created_by_kind, created_by_id, assignee_kind, assignee_id, answer_relayed, for_person, verify, answered_by_kind, answered_by_id, answered_at, behalf_user_id, behalf_agent_id, behalf_kept_at, closed_at, folded_by_kind, folded_by_id, folded_at, version, page_bytes, attachment_count, created_at, updated_at, title, body, question_choices, answer, behalf_reason, behalf_session, branch, lane, folded_into, closing_note, git_info FROM cards WHERE id = ?1

-- name: LockExpiredClaim :one
SELECT card_id, org_id, project_id, actor_kind, actor_id, session, expires_at, created_at, lease_seconds, ending_announced_for FROM claims WHERE card_id = ?1 AND expires_at <= ?2

-- name: LockMembership :one
SELECT org_id, actor_kind, actor_id, role, status, rights, granted_by_user_id, created_at, updated_at FROM memberships
WHERE org_id = ?1 AND actor_kind = ?2 AND actor_id = ?3

-- name: LockOrgOwners :many
SELECT m.org_id, m.actor_kind, m.actor_id, m.role, m.status, m.rights, m.granted_by_user_id, m.created_at, m.updated_at FROM memberships m
JOIN users u ON u.id = m.actor_id
WHERE m.org_id = ?1 AND m.actor_kind = 1 AND m.role = ?2 AND m.status > 0 AND u.status > 0
ORDER BY m.actor_id

-- name: LockProject :one
SELECT id, org_id, slug, name, description, visibility, concurrency, scope, lease_seconds, next_card_number, created_by_kind, created_by_id, status, agent_join, created_at, updated_at FROM projects WHERE id = ?1

-- name: LockToken :one
SELECT id, org_id, actor_kind, actor_id, name, prefix, hash, scope, status, expires_at, replaced_by, last_used_at, created_at FROM tokens WHERE id = ?1

-- name: LockUser :one
SELECT id, login, name, email, avatar_url, locale, timezone, status, agent_join, created_at, updated_at FROM users WHERE id = ?1

-- name: MarkCardSeen :exec
INSERT INTO card_reads (card_id, project_id, actor_kind, actor_id, seen_id)
VALUES (?1, ?2, ?3, ?4, ?5)
ON CONFLICT (actor_kind, actor_id, card_id)
DO UPDATE SET seen_id = max(card_reads.seen_id, EXCLUDED.seen_id)

-- name: MarkClaimEnding :execrows
UPDATE claims SET ending_announced_for = expires_at
WHERE card_id = ?1 AND expires_at = ?2
  AND ending_announced_for IS DISTINCT FROM expires_at

-- name: NextCardNumber :one
UPDATE projects SET next_card_number = next_card_number + 1
WHERE id = ?1
RETURNING (next_card_number - 1) AS number

-- name: NextReadyCard :one
SELECT c.id, c.org_id, c.project_id, c.number, c.parent_id, c.kind, c.status, c.drop_reason, c.priority, c.created_by_kind, c.created_by_id, c.assignee_kind, c.assignee_id, c.answer_relayed, c.for_person, c.verify, c.answered_by_kind, c.answered_by_id, c.answered_at, c.behalf_user_id, c.behalf_agent_id, c.behalf_kept_at, c.closed_at, c.folded_by_kind, c.folded_by_id, c.folded_at, c.version, c.page_bytes, c.attachment_count, c.created_at, c.updated_at, c.title, c.body, c.question_choices, c.answer, c.behalf_reason, c.behalf_session, c.branch, c.lane, c.folded_into, c.closing_note, c.git_info FROM cards c
WHERE c.project_id = ?1
  AND c.status = ?2
  AND c.kind = ?3
  AND NOT EXISTS (SELECT 1 FROM claims cl WHERE cl.card_id = c.id)
  AND (c.assignee_id IS NULL OR (c.assignee_kind = ?4 AND c.assignee_id = ?5))
  AND NOT EXISTS (
      SELECT 1 FROM card_links l
      JOIN cards b ON b.id = l.from_card_id
      WHERE l.to_card_id = c.id AND l.kind = ?6 AND b.status >= 0)
  AND (c.parent_id IS NULL OR NOT EXISTS (
      SELECT 1 FROM cards p WHERE p.id = c.parent_id AND p.status = ?7))
  AND (NOT c.verify OR c.parent_id IS NULL OR NOT EXISTS (
      SELECT 1 FROM cards sib
      WHERE sib.parent_id = c.parent_id AND sib.id <> c.id AND NOT sib.verify AND sib.status >= 0))
  AND (c.lane IS NULL OR (
      NOT EXISTS (SELECT 1 FROM cards w WHERE w.project_id = c.project_id AND w.status = ?8 AND w.lane = c.lane)
      AND NOT EXISTS (SELECT 1 FROM locks k WHERE k.org_id = c.org_id AND k.name = c.lane AND k.expires_at > ?9)))
ORDER BY c.priority DESC, c.number
LIMIT 1

-- name: NotifyOrg :exec
SELECT ?1

-- name: RenewClaims :many
UPDATE claims AS c
SET expires_at = max(c.expires_at, ?1 + COALESCE(c.lease_seconds, p.lease_seconds) * 1000000)
FROM projects AS p
WHERE p.id = c.project_id
  AND c.org_id = ?2 AND c.actor_kind = ?3 AND c.actor_id = ?4
  AND (?5 OR c.session = ?6)
  AND c.expires_at > ?1
  AND c.expires_at - COALESCE(c.lease_seconds, p.lease_seconds) * 500000 < ?1
RETURNING *

-- name: SnapshotCardRevision :execrows
INSERT INTO card_revisions (id, card_id, version, updated_by_kind, updated_by_id, created_at, title, body, page)
SELECT ?1, c.id, c.version, ?2, ?3, ?4, c.title, c.body,
       CASE WHEN ?5 THEN COALESCE(p.html, '') END
FROM cards c LEFT JOIN card_pages p ON p.card_id = c.id WHERE c.id = ?6 AND c.version = ?7
ON CONFLICT (card_id, version) DO NOTHING

-- name: SnapshotNoteRevision :execrows
INSERT INTO note_revisions (id, note_id, version, updated_by_kind, updated_by_id, title, body, page)
SELECT ?1, n.id, n.version, n.updated_by_kind, n.updated_by_id, n.title, n.body,
       CASE WHEN ?2 THEN COALESCE(p.html, '') END
FROM notes n LEFT JOIN note_pages p ON p.note_id = n.id WHERE n.id = ?3 AND n.version = ?4
ON CONFLICT (note_id, version) DO NOTHING

-- name: SubscribedCardsAmong :many
SELECT DISTINCT card_id FROM card_subscriptions
WHERE org_id = ?1 AND agent_id = ?2 AND session = ?3 AND card_id IN (SELECT value FROM json_each(?4))

-- name: TouchToken :exec
UPDATE tokens SET last_used_at = ?1
WHERE id = ?2
  AND (last_used_at IS NULL OR last_used_at < ?1 - 60000000)

-- name: TrimAgentSessions :exec
DELETE FROM agent_sessions
WHERE agent_id = ?1
  AND session IN (
    SELECT session FROM agent_sessions WHERE agent_id = ?1
    ORDER BY last_seen_at DESC, session
    LIMIT -1 OFFSET ?2)
  AND NOT EXISTS (
    SELECT 1 FROM agent_session_grants AS g
    WHERE g.agent_id = agent_sessions.agent_id
      AND g.session = agent_sessions.session AND g.status > 0)
