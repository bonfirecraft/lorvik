-- name: InsertCardAttachment :one
INSERT INTO card_attachments (id, org_id, project_id, card_id, created_by_kind, created_by_id, byte_size, created_at, file_name, mime_type, data)
VALUES (@id, @org_id, @project_id, @card_id, @created_by_kind, @created_by_id, @byte_size, @created_at, @file_name, @mime_type, @data)
RETURNING id, org_id, project_id, card_id, created_by_kind, created_by_id, byte_size, created_at, file_name, mime_type;

-- name: GetCardAttachment :one
SELECT * FROM card_attachments WHERE id = @id AND card_id = @card_id;

-- name: ListCardAttachmentsMeta :many
SELECT id, org_id, project_id, card_id, created_by_kind, created_by_id, byte_size, created_at, file_name, mime_type
FROM card_attachments
WHERE card_id = @card_id
ORDER BY id;

-- name: CountCardAttachments :one
SELECT count(*)::bigint FROM card_attachments WHERE card_id = @card_id;

-- name: DeleteCardAttachment :execrows
DELETE FROM card_attachments WHERE id = @id AND card_id = @card_id;
