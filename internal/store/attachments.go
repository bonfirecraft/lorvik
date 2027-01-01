package store

import (
	"context"

	"github.com/bonfirecraft/lorvik/internal/domain"
	"github.com/bonfirecraft/lorvik/internal/store/sqlcgen"
)

func attachmentMetaFromInsert(r sqlcgen.InsertCardAttachmentRow) domain.Attachment {
	return domain.Attachment{
		ID: domain.ID(r.ID), OrgID: domain.ID(r.OrgID), ProjectID: domain.ID(r.ProjectID), CardID: domain.ID(r.CardID),
		CreatedBy: actor(r.CreatedByKind, r.CreatedByID), FileName: r.FileName, MimeType: r.MimeType,
		ByteSize: int(r.ByteSize), CreatedAt: r.CreatedAt,
	}
}

func attachmentMetaFromList(r sqlcgen.ListCardAttachmentsMetaRow) domain.Attachment {
	return domain.Attachment{
		ID: domain.ID(r.ID), OrgID: domain.ID(r.OrgID), ProjectID: domain.ID(r.ProjectID), CardID: domain.ID(r.CardID),
		CreatedBy: actor(r.CreatedByKind, r.CreatedByID), FileName: r.FileName, MimeType: r.MimeType,
		ByteSize: int(r.ByteSize), CreatedAt: r.CreatedAt,
	}
}

func attachmentFromRow(r sqlcgen.CardAttachment) domain.Attachment {
	return domain.Attachment{
		ID: domain.ID(r.ID), OrgID: domain.ID(r.OrgID), ProjectID: domain.ID(r.ProjectID), CardID: domain.ID(r.CardID),
		CreatedBy: actor(r.CreatedByKind, r.CreatedByID), FileName: r.FileName, MimeType: r.MimeType,
		ByteSize: int(r.ByteSize), Data: r.Data, CreatedAt: r.CreatedAt,
	}
}

// CreateAttachment inserts an image attachment and returns its metadata.
func (s *Store) CreateAttachment(ctx context.Context, a domain.Attachment) (domain.Attachment, error) {
	row, err := s.q.InsertCardAttachment(ctx, sqlcgen.InsertCardAttachmentParams{
		ID: int64(a.ID), OrgID: int64(a.OrgID), ProjectID: int64(a.ProjectID), CardID: int64(a.CardID),
		CreatedByKind: int16(a.CreatedBy.Kind), CreatedByID: int64(a.CreatedBy.ID),
		ByteSize: int32(a.ByteSize), CreatedAt: a.CreatedAt,
		FileName: a.FileName, MimeType: a.MimeType, Data: a.Data,
	})
	if err != nil {
		return domain.Attachment{}, wrap("create attachment", err)
	}
	return attachmentMetaFromInsert(row), nil
}

// GetAttachment returns one attachment including its bytes.
func (s *Store) GetAttachment(ctx context.Context, cardID, id domain.ID) (domain.Attachment, error) {
	row, err := s.q.GetCardAttachment(ctx, sqlcgen.GetCardAttachmentParams{ID: int64(id), CardID: int64(cardID)})
	if err != nil {
		return domain.Attachment{}, wrap("get attachment", err)
	}
	return attachmentFromRow(row), nil
}

// ListAttachmentsMeta returns metadata for all attachments on cardID without bytes.
func (s *Store) ListAttachmentsMeta(ctx context.Context, cardID domain.ID) ([]domain.Attachment, error) {
	rows, err := s.q.ListCardAttachmentsMeta(ctx, int64(cardID))
	if err != nil {
		return nil, wrap("list attachments", err)
	}
	return mapRows(rows, attachmentMetaFromList), nil
}

// CountAttachments returns how many attachments cardID currently holds.
func (s *Store) CountAttachments(ctx context.Context, cardID domain.ID) (int, error) {
	n, err := s.q.CountCardAttachments(ctx, int64(cardID))
	if err != nil {
		return 0, wrap("count attachments", err)
	}
	return int(n), nil
}

// DeleteAttachment removes one attachment, returning ErrNotFound if absent.
func (s *Store) DeleteAttachment(ctx context.Context, cardID, id domain.ID) error {
	n, err := s.q.DeleteCardAttachment(ctx, sqlcgen.DeleteCardAttachmentParams{ID: int64(id), CardID: int64(cardID)})
	if err != nil {
		return wrap("delete attachment", err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
