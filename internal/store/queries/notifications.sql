-- name: InsertWebhook :one
INSERT INTO webhooks (id, org_id, project_id, created_by_id, preset, status, failure_count, last_status, last_fired_at, created_at, updated_at, name, url, secret, events, template, last_error)
VALUES (@id, @org_id, @project_id, @created_by_id, @preset, @status, 0, 0, NULL, @created_at, @created_at, @name, @url, @secret, @events, @template, NULL)
RETURNING *;

-- name: GetWebhook :one
SELECT * FROM webhooks WHERE id = @id AND org_id = @org_id;

-- name: ListWebhooks :many
SELECT * FROM webhooks
WHERE org_id = @org_id AND status > -10
ORDER BY id;

-- name: ListActiveWebhooks :many
SELECT * FROM webhooks
WHERE org_id = @org_id AND status > 0
ORDER BY id;

-- name: UpdateWebhook :one
UPDATE webhooks
SET name = @name, url = @url, secret = @secret, preset = @preset, status = @status,
    failure_count = @failure_count, last_error = @last_error,
    project_id = @project_id, events = @events, template = @template, updated_at = @updated_at
WHERE id = @id AND org_id = @org_id
RETURNING *;

-- name: RecordWebhookDelivery :exec
UPDATE webhooks
SET failure_count = @failure_count, last_status = @last_status, last_fired_at = @last_fired_at,
    last_error = @last_error, status = @status, updated_at = @updated_at
WHERE id = @id AND org_id = @org_id;

-- name: GetServerKey :one
SELECT * FROM server_keys WHERE name = @name;

-- name: PutServerKey :one
INSERT INTO server_keys (name, public_key, private_key, created_at)
VALUES (@name, @public_key, @private_key, @created_at)
ON CONFLICT (name) DO NOTHING
RETURNING *;

-- name: InsertPushSubscription :one
INSERT INTO push_subscriptions (id, org_id, user_id, created_at, endpoint, p256dh, auth)
VALUES (@id, @org_id, @user_id, @created_at, @endpoint, @p256dh, @auth)
RETURNING *;

-- name: ListUserPushSubscriptions :many
SELECT * FROM push_subscriptions
WHERE org_id = @org_id AND user_id = @user_id
ORDER BY id;

-- name: ListOrgPushSubscriptions :many
SELECT * FROM push_subscriptions
WHERE org_id = @org_id
ORDER BY id;

-- name: DeletePushSubscription :execrows
DELETE FROM push_subscriptions WHERE id = @id AND org_id = @org_id AND user_id = @user_id;

-- name: DeletePushSubscriptionByEndpoint :exec
DELETE FROM push_subscriptions WHERE org_id = @org_id AND endpoint = @endpoint;
