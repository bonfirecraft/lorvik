package server

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func TestCardAttachmentsLifecycle(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	c := e.readyCard(agentSecret, "UI bug")

	// Minimal valid PNG header + payload bytes.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}

	// SVG / arbitrary text is rejected by magic-byte check.
	e.problem(agentSecret, http.MethodPost, cardPathOf(c.Number, "/attachments"),
		apitypes.CreateAttachment{
			FileName:   "xss.svg",
			DataBase64: base64.StdEncoding.EncodeToString([]byte(`<svg onload="alert(1)"/>`)),
		}, http.StatusUnprocessableEntity)

	// Valid PNG succeeds.
	att := call[apitypes.Attachment](e, agentSecret, http.MethodPost, cardPathOf(c.Number, "/attachments"),
		apitypes.CreateAttachment{
			FileName:   "../../shot.png",
			DataBase64: base64.StdEncoding.EncodeToString(pngBytes),
		}, http.StatusCreated)
	if att.FileName != "shot.png" || att.MimeType != "image/png" || att.ByteSize != len(pngBytes) {
		t.Fatalf("attachment = %+v", att)
	}

	// Card detail reports attachment_count and metadata list.
	detail := e.show(agentSecret, c.Number)
	if detail.AttachmentCount != 1 || len(detail.Attachments) != 1 || detail.Attachments[0].ID != att.ID {
		t.Fatalf("card detail attachments = count:%d list:%+v", detail.AttachmentCount, detail.Attachments)
	}

	// GET streams bytes with safe headers.
	resp := e.do(agentSecret, http.MethodGet, cardPathOf(c.Number, "/attachments/"+att.ID), nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("GET attachment = %d: %s", resp.Code, resp.Body)
	}
	if ct := resp.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", ct)
	}
	if nosniff := resp.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", nosniff)
	}
	if disp := resp.Header().Get("Content-Disposition"); !strings.Contains(disp, "attachment;") {
		t.Errorf("Content-Disposition = %q, want attachment", disp)
	}
	if !bytes.Equal(resp.Body.Bytes(), pngBytes) {
		t.Errorf("downloaded bytes mismatch")
	}

	// Delete decrements attachment_count.
	if rec := e.do(agentSecret, http.MethodDelete, cardPathOf(c.Number, "/attachments/"+att.ID), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE attachment = %d: %s", rec.Code, rec.Body)
	}
	after := e.show(agentSecret, c.Number)
	if after.AttachmentCount != 0 || len(after.Attachments) != 0 {
		t.Fatalf("after delete: count=%d list=%+v", after.AttachmentCount, after.Attachments)
	}
}
