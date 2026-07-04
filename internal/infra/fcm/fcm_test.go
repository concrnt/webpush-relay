package fcm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	firebase "firebase.google.com/go/v4"
	"google.golang.org/api/option"

	"github.com/concrnt/webpush-relay/internal/usecase"
)

func TestBuildMessage_DataOnlyShape(t *testing.T) {
	msg := usecase.Message{
		Body:    []byte("hello encrypted world"),
		TTL:     30,
		Urgency: usecase.UrgencyHigh,
		Topic:   "some-topic",
	}

	m, err := BuildMessage("reg-token", msg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if m.Notification != nil {
		t.Errorf("message must be data-only, got Notification=%+v", m.Notification)
	}
	if m.Token != "reg-token" {
		t.Errorf("token = %q", m.Token)
	}
	wantP := base64.RawURLEncoding.EncodeToString(msg.Body)
	if m.Data["p"] != wantP {
		t.Errorf("data[p] = %q, want %q", m.Data["p"], wantP)
	}
	if strings.Contains(m.Data["p"], "=") {
		t.Errorf("data[p] should not contain base64 padding")
	}
	if m.Data["e"] != "aes128gcm" {
		t.Errorf("data[e] = %q, want aes128gcm", m.Data["e"])
	}
	if m.Android.Priority != "high" {
		t.Errorf("android priority = %q, want high", m.Android.Priority)
	}
	if m.Android.CollapseKey != "some-topic" {
		t.Errorf("android collapse key = %q", m.Android.CollapseKey)
	}
	if m.Android.TTL == nil || *m.Android.TTL != 30_000_000_000 {
		t.Errorf("android ttl = %v, want 30s", m.Android.TTL)
	}
}

func TestBuildMessage_LowUrgencyMapsToNormalPriority(t *testing.T) {
	for _, u := range []usecase.Urgency{usecase.UrgencyVeryLow, usecase.UrgencyLow} {
		m, err := BuildMessage("token", usecase.Message{Urgency: u})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.Android.Priority != "normal" {
			t.Errorf("urgency %q: priority = %q, want normal", u, m.Android.Priority)
		}
	}
}

func TestBuildMessage_OversizedBodyFallsBackToNoP(t *testing.T) {
	bigBody := make([]byte, 4096)
	m, err := BuildMessage("token", usecase.Message{Body: bigBody})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := m.Data["p"]; ok {
		t.Errorf("fallback message should not carry the encrypted body")
	}
	if m.Data["e"] != "aes128gcm" {
		t.Errorf("fallback message should still carry the encoding tag")
	}
}

// fakeRoundTripper lets us drive Sender.Send against a canned HTTP response
// without a real network call or Google credentials.
type fakeRoundTripper struct {
	statusCode int
	body       string
}

func (f *fakeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: f.statusCode,
		Body:       io.NopCloser(bytes.NewReader([]byte(f.body))),
		Header:     make(http.Header),
	}, nil
}

func newTestSender(t *testing.T, statusCode int, body string) *Sender {
	t.Helper()
	fakeHTTP := &http.Client{Transport: &fakeRoundTripper{statusCode: statusCode, body: body}}
	s, err := newWithApp(context.Background(), &firebase.Config{ProjectID: "test-project"}, false,
		option.WithHTTPClient(fakeHTTP), option.WithoutAuthentication())
	if err != nil {
		t.Fatalf("failed to construct test sender: %v", err)
	}
	return s
}

func TestSend_Success(t *testing.T) {
	s := newTestSender(t, 200, `{"name":"projects/test-project/messages/1"}`)
	err := s.Send(context.Background(), "token", usecase.Message{Body: []byte("x")})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSend_UnregisteredMapsToErrUnregistered(t *testing.T) {
	errBody, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"details": []map[string]any{
				{"@type": "type.googleapis.com/google.firebase.fcm.v1.FcmError", "errorCode": "UNREGISTERED"},
			},
		},
	})
	s := newTestSender(t, 404, string(errBody))
	err := s.Send(context.Background(), "dead-token", usecase.Message{Body: []byte("x")})
	if err != usecase.ErrUnregistered {
		t.Fatalf("expected ErrUnregistered, got %v", err)
	}
}

func TestSend_OtherErrorWrapsErrUpstream(t *testing.T) {
	errBody, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"details": []map[string]any{
				{"@type": "type.googleapis.com/google.firebase.fcm.v1.FcmError", "errorCode": "INTERNAL"},
			},
		},
	})
	s := newTestSender(t, 500, string(errBody))
	err := s.Send(context.Background(), "token", usecase.Message{Body: []byte("x")})
	if err == nil {
		t.Fatal("expected an error")
	}
	if errors.Is(err, usecase.ErrUnregistered) {
		t.Fatalf("internal error should not classify as unregistered")
	}
	if !errors.Is(err, usecase.ErrUpstream) {
		t.Fatalf("expected error to wrap ErrUpstream, got %v", err)
	}
}
