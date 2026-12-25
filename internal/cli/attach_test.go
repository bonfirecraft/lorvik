package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func TestAttachCommandUploadListGetRm(t *testing.T) {
	t.Parallel()
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}
	imgPath := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(imgPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	srv := serve(t, map[string]http.HandlerFunc{
		"POST /api/v1/projects/demo/cards/42/attachments": func(w http.ResponseWriter, r *http.Request) {
			var in apitypes.CreateAttachment
			_ = json.NewDecoder(r.Body).Decode(&in)
			reply(201, apitypes.Attachment{ID: "9001", Card: 42, FileName: in.FileName, MimeType: "image/png", ByteSize: len(pngBytes)})(w, r)
		},
		"GET /api/v1/projects/demo/cards/42": reply(200, apitypes.Card{
			ID: "1", Project: "demo", Number: 42, Kind: "task", Status: "ready", Title: "Bug",
			Attachments: []apitypes.Attachment{{ID: "9001", Card: 42, FileName: "shot.png", MimeType: "image/png", ByteSize: len(pngBytes)}},
		}),
		"GET /api/v1/projects/demo/cards/42/attachments/9001": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		},
		"DELETE /api/v1/projects/demo/cards/42/attachments/9001": reply(204, nil),
	})
	h := newHarness(t, srv)

	if err := h.run(t, "-p", "demo", "attach", "42", imgPath); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if !strings.Contains(h.out.String(), "attached shot.png") {
		t.Errorf("upload out = %q", h.out.String())
	}

	if err := h.run(t, "-p", "demo", "attach", "42", "--list"); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(h.out.String(), "9001") {
		t.Errorf("list out = %q", h.out.String())
	}

	dl := filepath.Join(t.TempDir(), "out.png")
	if err := h.run(t, "-p", "demo", "attach", "42", "--get", "9001", "-o", dl); err != nil {
		t.Fatalf("get: %v", err)
	}
	got, err := os.ReadFile(dl)
	if err != nil || len(got) != len(pngBytes) {
		t.Fatalf("downloaded file mismatch: err=%v len=%d", err, len(got))
	}

	if err := h.run(t, "-p", "demo", "attach", "42", "--rm", "9001"); err != nil {
		t.Fatalf("rm: %v", err)
	}
}
