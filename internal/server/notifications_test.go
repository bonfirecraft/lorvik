package server

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/domain"
)

func TestWebhooksDeliverySignatureAndSSRF(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// SSRF guard blocks loopback by default.
	e.problem(userSecret, http.MethodPost, "/webhooks", apitypes.CreateWebhook{
		Name:   "local",
		URL:    "http://127.0.0.1:9999/hook",
		Preset: "generic",
		Events: []string{"question.asked"},
	}, http.StatusUnprocessableEntity)

	// Non-admin member cannot manage webhooks.
	e.problem(memberSecret, http.MethodGet, "/webhooks", nil, http.StatusForbidden)

	// Spin up a local receiver and opt-in for testing.
	var (
		mu       sync.Mutex
		gotEvent string
		gotSig   string
		gotBody  []byte
	)
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		gotEvent = r.Header.Get("X-Lorvik-Event")
		gotSig = r.Header.Get("X-Lorvik-Signature")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer recv.Close()

	e.svc.publicURL = "https://board.example.com"
	e.svc.allowInsecureWebhooks = true
	e.svc.outboundClient = recv.Client()

	created := call[apitypes.Webhook](e, userSecret, http.MethodPost, "/webhooks", apitypes.CreateWebhook{
		Name:   "ops-slack",
		URL:    recv.URL,
		Secret: "topsecret",
		Preset: "generic",
		Events: []string{"question.asked"},
	}, http.StatusCreated)
	if !created.HasSecret || created.Status != "active" {
		t.Fatalf("created webhook = %+v", created)
	}

	// Test delivery works synchronously.
	testRes := call[apitypes.WebhookTestResult](e, userSecret, http.MethodPost, "/webhooks/"+created.ID+"/test", nil, http.StatusOK)
	if !testRes.OK || testRes.StatusCode != http.StatusOK {
		t.Fatalf("test delivery = %+v", testRes)
	}

	// Asking a question fires the webhook with valid HMAC-SHA256 signature.
	e.newCard(agentSecret, apitypes.CreateCard{Kind: "question", Title: "Need approval"})
	mu.Lock()
	ev, sig, body := gotEvent, gotSig, slicesClone(gotBody)
	mu.Unlock()
	if ev != "question.asked" {
		t.Fatalf("X-Lorvik-Event = %q, want question.asked", ev)
	}
	mac := hmac.New(sha256.New, []byte("topsecret"))
	mac.Write(body)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if sig != wantSig {
		t.Errorf("X-Lorvik-Signature = %q, want %q", sig, wantSig)
	}
	if !strings.Contains(string(body), "Need approval") {
		t.Errorf("webhook body = %s, want question title", string(body))
	}
	if !strings.Contains(string(body), "https://board.example.com/p/lorvik/cards/") {
		t.Errorf("webhook body = %s, want /p/lorvik/cards/ URL", string(body))
	}

	// Custom template preset works.
	custom := call[apitypes.Webhook](e, userSecret, http.MethodPost, "/webhooks", apitypes.CreateWebhook{
		Name:     "custom",
		URL:      recv.URL,
		Preset:   "custom",
		Events:   []string{"*"},
		Template: `{"msg":{{json .Summary}}}`,
	}, http.StatusCreated)
	res2 := call[apitypes.WebhookTestResult](e, userSecret, http.MethodPost, "/webhooks/"+custom.ID+"/test", nil, http.StatusOK)
	if !res2.OK {
		t.Fatalf("custom test = %+v", res2)
	}

	if rec := e.do(userSecret, http.MethodDelete, "/webhooks/"+created.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE webhook = %d: %s", rec.Code, rec.Body)
	}
}

func TestWebPushVAPIDAndPruning(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// VAPID key auto-generates and stays stable across calls.
	k1 := call[apitypes.VAPIDPublicKey](e, userSecret, http.MethodGet, "/push/vapid-public-key", nil, http.StatusOK)
	k2 := call[apitypes.VAPIDPublicKey](e, userSecret, http.MethodGet, "/push/vapid-public-key", nil, http.StatusOK)
	if k1.PublicKey == "" || k1.PublicKey != k2.PublicKey {
		t.Fatalf("VAPID keys mismatch: %q vs %q", k1.PublicKey, k2.PublicKey)
	}

	// Mock push service returning 410 Gone to verify auto-pruning + encryption headers.
	var (
		mu       sync.Mutex
		gotEnc   string
		gotAuth  string
		gotBytes int
	)
	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		gotEnc = r.Header.Get("Content-Encoding")
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBytes = len(b)
		w.WriteHeader(http.StatusGone)
	}))
	defer pushSrv.Close()

	e.svc.allowInsecureWebhooks = true
	e.svc.outboundClient = pushSrv.Client()

	uaKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)

	sub := call[apitypes.PushSubscription](e, userSecret, http.MethodPost, "/push/subscriptions", apitypes.CreatePushSubscription{
		Endpoint: pushSrv.URL + "/push/sub1",
		P256DH:   base64.RawURLEncoding.EncodeToString(uaKey.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(authSecret),
	}, http.StatusCreated)
	if sub.ID == "" {
		t.Fatal("missing push subscription id")
	}

	// Agent asks a question -> user gets push -> 410 prunes the subscription.
	e.newCard(agentSecret, apitypes.CreateCard{Kind: "question", Title: "Ship v2?"})
	mu.Lock()
	enc, auth, n := gotEnc, gotAuth, gotBytes
	mu.Unlock()
	if enc != "aes128gcm" || !strings.HasPrefix(auth, "vapid t=") || n < 86 {
		t.Fatalf("push headers/body invalid: enc=%q auth=%q bytes=%d", enc, auth, n)
	}

	list := call[apitypes.PushSubscriptionList](e, userSecret, http.MethodGet, "/push/subscriptions", nil, http.StatusOK)
	if len(list.Items) != 0 {
		t.Fatalf("expected 410 subscription to be pruned, still have %d", len(list.Items))
	}
}

func TestNotificationReviewRegressions(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// 1. SSRF guard blocks extended reserved IPs and localhost variants.
	for _, bad := range []string{
		"http://0.0.0.1/hook",
		"http://240.0.0.1/hook",
		"http://192.0.0.1/hook",
		"http://198.18.0.1/hook",
		"http://[64:ff9b::1]/hook",
		"http://LOCALHOST./hook",
		"http://sub.localhost/hook",
	} {
		if err := checkOutboundURL(bad, false); err == nil {
			t.Errorf("checkOutboundURL(%q) = nil, want blocked", bad)
		}
	}

	// 2. Read-only token cannot create or delete push subscriptions or attachments.
	readSecret := "lvk_u_readonly-secret"
	e.seedToken(readSecret, e.user, domain.ScopeRead, t0.Add(time.Hour))
	e.problem(readSecret, http.MethodPost, "/push/subscriptions", apitypes.CreatePushSubscription{
		Endpoint: "https://push.example.com/sub",
		P256DH:   strings.Repeat("A", 87),
		Auth:     strings.Repeat("B", 22),
	}, http.StatusForbidden)
	e.problem(readSecret, http.MethodDelete, "/push/subscriptions/1", nil, http.StatusForbidden)
	e.problem(readSecret, http.MethodPost, "/projects/lorvik/cards/999/attachments", apitypes.CreateAttachment{
		FileName: "x.png", DataBase64: "invalid",
	}, http.StatusForbidden)
	e.problem(readSecret, http.MethodDelete, "/projects/lorvik/cards/999/attachments/1", nil, http.StatusForbidden)

	// 3. Re-enabling an auto-suspended webhook resets failure_count and last_error.
	var failCalls int
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		failCalls++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failSrv.Close()
	e.svc.allowInsecureWebhooks = true
	e.svc.outboundClient = failSrv.Client()

	wh := call[apitypes.Webhook](e, userSecret, http.MethodPost, "/webhooks", apitypes.CreateWebhook{
		Name: "flaky", URL: failSrv.URL, Preset: "generic", Events: []string{"question.asked"},
	}, http.StatusCreated)
	id, _ := domain.ParseID(wh.ID)
	if err := e.fs.RecordWebhookDelivery(t.Context(), e.org.ID, id, maxWebhookFailures, 502, t0, "HTTP 502", domain.RecordSuspended, t0); err != nil {
		t.Fatal(err)
	}
	active := "active"
	reenabled := call[apitypes.Webhook](e, userSecret, http.MethodPatch, "/webhooks/"+wh.ID, apitypes.UpdateWebhook{
		Status: &active,
	}, http.StatusOK)
	if reenabled.Status != "active" || reenabled.FailureCount != 0 || reenabled.LastError != "" {
		t.Fatalf("reenabled webhook = %+v, want active with FailureCount=0 and empty LastError", reenabled)
	}
	// One subsequent failure should record FailureCount=1 and stay active (not immediately re-suspend).
	e.newCard(agentSecret, apitypes.CreateCard{Kind: "question", Title: "Transient test"})
	got, err := e.fs.GetWebhook(t.Context(), e.org.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.FailureCount != 1 || got.Status != domain.RecordActive {
		t.Fatalf("after 1 failure: failure_count=%d status=%v, want 1 active", got.FailureCount, got.Status)
	}

	// 4. Rolled-back transaction does not fire webhooks.
	beforeCalls := failCalls
	errBoom := domain.ErrForbidden
	err = e.svc.withTx(t.Context(), func(tx Store) error {
		if err := e.svc.emitP(t.Context(), tx, Principal{Actor: e.agent, OrgID: e.org.ID}, &e.proj.ID,
			domain.EventCardCreated, domain.Subject{Type: domain.SubjectCard, ID: e.ids.New(), Number: 99},
			payload("Rolled back", "kind", "question")); err != nil {
			return err
		}
		return errBoom
	})
	if err != errBoom {
		t.Fatalf("withTx err = %v, want %v", err, errBoom)
	}
	if failCalls != beforeCalls {
		t.Fatalf("webhook fired %d times on rolled-back tx, want 0", failCalls-beforeCalls)
	}
}

func slicesClone(b []byte) []byte {
	out := make([]byte, len(b))
	copy(out, b)
	return out
}
