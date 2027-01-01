package server

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/domain"
)

const attachmentRequestBytes = 8 << 20

// CreateAttachment validates and stores an image attachment on a card.
func (s *Service) CreateAttachment(ctx context.Context, slug string, number int64, in apitypes.CreateAttachment) (apitypes.Attachment, error) {
	p, err := s.principal(ctx)
	if err != nil {
		return apitypes.Attachment{}, err
	}
	if err := p.requireWritable(); err != nil {
		return apitypes.Attachment{}, err
	}
	raw, err := decodeBase64Attachment(in.DataBase64)
	if err != nil {
		return apitypes.Attachment{}, invalidField("data_base64", "must be valid base64")
	}
	mimeType, err := domain.DetectAllowedImageMIME(raw)
	if err != nil {
		return apitypes.Attachment{}, err
	}
	fileName := domain.CleanAttachmentName(in.FileName)

	var out domain.Attachment
	err = s.withTx(ctx, func(tx Store) error {
		proj, a, c, lerr := s.loadCardAlone(ctx, tx, p, slug, number)
		if lerr != nil {
			return lerr
		}
		if err := a.require(p, domain.PermCardWrite); err != nil {
			return err
		}
		count, cerr := tx.CountAttachments(ctx, c.ID)
		if cerr != nil {
			return fmt.Errorf("count attachments: %w", cerr)
		}
		if count >= domain.MaxAttachmentsPerCard {
			return conflict(fmt.Sprintf("card #%d already has %d attachments", c.Number, domain.MaxAttachmentsPerCard),
				"remove an older attachment before adding another")
		}
		now := s.now()
		att := domain.Attachment{
			ID:        s.ids.New(),
			OrgID:     p.OrgID,
			ProjectID: proj.ID,
			CardID:    c.ID,
			CreatedBy: p.Actor,
			FileName:  fileName,
			MimeType:  mimeType,
			ByteSize:  len(raw),
			Data:      raw,
			CreatedAt: now,
		}
		created, aerr := tx.CreateAttachment(ctx, att)
		if aerr != nil {
			return fmt.Errorf("create attachment: %w", aerr)
		}
		out = created
		c.AttachmentCount = count + 1
		c.UpdatedAt = now
		if _, uerr := updateCard(ctx, tx, c, c.Version); uerr != nil {
			return uerr
		}
		return s.emitP(ctx, tx, p, &proj.ID, domain.EventCardUpdated, cardSubject(c), payload(c.Title, "fields", []string{"attachments"}))
	})
	if err != nil {
		return apitypes.Attachment{}, err
	}
	return toAttachment(out, number), nil
}

// GetAttachment returns one attachment including its bytes for a caller who can read the card.
func (s *Service) GetAttachment(ctx context.Context, slug string, number int64, rawID string) (domain.Attachment, error) {
	p, err := s.principal(ctx)
	if err != nil {
		return domain.Attachment{}, err
	}
	id, err := domain.ParseID(rawID)
	if err != nil {
		return domain.Attachment{}, invalidField("id", err.Error())
	}
	_, _, c, err := s.loadCard(ctx, s.store, p, slug, number)
	if err != nil {
		return domain.Attachment{}, err
	}
	att, err := s.store.GetAttachment(ctx, c.ID, id)
	if err != nil {
		return domain.Attachment{}, fmt.Errorf("attachment %s: %w", rawID, err)
	}
	return att, nil
}

// DeleteAttachment removes an attachment from a card and decrements attachment_count.
func (s *Service) DeleteAttachment(ctx context.Context, slug string, number int64, rawID string) error {
	p, err := s.principal(ctx)
	if err != nil {
		return err
	}
	if err := p.requireWritable(); err != nil {
		return err
	}
	id, err := domain.ParseID(rawID)
	if err != nil {
		return invalidField("id", err.Error())
	}
	return s.withTx(ctx, func(tx Store) error {
		proj, a, c, lerr := s.loadCardAlone(ctx, tx, p, slug, number)
		if lerr != nil {
			return lerr
		}
		if _, err := s.requireCardEdit(ctx, tx, p, a, c, false); err != nil {
			return err
		}
		if err := tx.DeleteAttachment(ctx, c.ID, id); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return fmt.Errorf("attachment %s: %w", rawID, err)
			}
			return fmt.Errorf("delete attachment: %w", err)
		}
		count, cerr := tx.CountAttachments(ctx, c.ID)
		if cerr != nil {
			return fmt.Errorf("count attachments: %w", cerr)
		}
		c.AttachmentCount = count
		c.UpdatedAt = s.now()
		if _, uerr := updateCard(ctx, tx, c, c.Version); uerr != nil {
			return uerr
		}
		return s.emitP(ctx, tx, p, &proj.ID, domain.EventCardUpdated, cardSubject(c), payload(c.Title, "fields", []string{"attachments"}))
	})
}

func decodeBase64Attachment(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, ","); strings.HasPrefix(s, "data:") && idx != -1 {
		s = s[idx+1:]
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(s)
	}
	return raw, err
}

func (r *routes) registerAttachments() {
	base := "/projects/{slug}/cards/{number}/attachments"
	opCreate := operation("create-card-attachment", http.MethodPost, base, "cards", "Attach an image or screenshot to a card (PNG, JPEG, WebP, GIF, up to 5 MiB)", http.StatusCreated)
	opCreate.MaxBodyBytes = attachmentRequestBytes
	huma.Register(r.api, opCreate, handle(r, func(ctx context.Context, in *cardBody[apitypes.CreateAttachment]) (apitypes.Attachment, error) {
		return r.svc.CreateAttachment(ctx, in.Slug, in.Number, in.Body)
	}))

	type attachmentPath struct {
		CardPath
		ID string `path:"id"`
	}

	huma.Register(r.api, operation("get-card-attachment", http.MethodGet, base+"/{id}", "cards", "Download an image attachment", http.StatusOK),
		func(ctx context.Context, in *attachmentPath) (*huma.StreamResponse, error) {
			att, err := r.svc.GetAttachment(ctx, in.Slug, in.Number, in.ID)
			if err != nil {
				return nil, r.fail(ctx, err)
			}
			return &huma.StreamResponse{Body: func(hctx huma.Context) {
				hctx.SetHeader("Content-Type", att.MimeType)
				hctx.SetHeader("X-Content-Type-Options", "nosniff")
				hctx.SetHeader("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, domain.CleanAttachmentName(att.FileName)))
				hctx.SetHeader("Cache-Control", "private, max-age=3600")
				hctx.SetStatus(http.StatusOK)
				_, _ = hctx.BodyWriter().Write(att.Data)
			}}, nil
		})

	huma.Register(r.api, operation("delete-card-attachment", http.MethodDelete, base+"/{id}", "cards", "Remove an image attachment", http.StatusNoContent),
		handleEmpty(r, func(ctx context.Context, in *attachmentPath) error {
			return r.svc.DeleteAttachment(ctx, in.Slug, in.Number, in.ID)
		}))
}
