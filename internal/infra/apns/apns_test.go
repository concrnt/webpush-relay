package apns

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/concrnt/webpush-relay/internal/usecase"
)

func TestBuildNotification_PayloadShape(t *testing.T) {
	msg := usecase.Message{
		Body:    []byte("hello encrypted world"),
		TTL:     30,
		Urgency: usecase.UrgencyHigh,
		Topic:   "some-topic",
	}

	n, err := BuildNotification("world.concrnt.app", "deadbeef", msg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if n.DeviceToken != "deadbeef" {
		t.Errorf("device token = %q", n.DeviceToken)
	}
	if n.Topic != "world.concrnt.app" {
		t.Errorf("topic = %q", n.Topic)
	}
	if n.CollapseID != "some-topic" {
		t.Errorf("collapse id = %q", n.CollapseID)
	}
	if n.Priority != 10 {
		t.Errorf("priority = %d, want 10 (high)", n.Priority)
	}
	if n.Expiration.Before(time.Now()) {
		t.Errorf("expiration should be in the future")
	}

	raw, ok := n.Payload.([]byte)
	if !ok {
		t.Fatalf("payload is not []byte: %T", n.Payload)
	}

	var decoded aps
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	if decoded.Aps.MutableContent != 1 {
		t.Errorf("mutable-content = %d, want 1", decoded.Aps.MutableContent)
	}
	if decoded.Aps.Alert.Title == "" {
		t.Errorf("alert title should not be empty")
	}
	if decoded.E != "aes128gcm" {
		t.Errorf("e = %q, want aes128gcm", decoded.E)
	}
	wantP := base64.RawURLEncoding.EncodeToString(msg.Body)
	if decoded.P != wantP {
		t.Errorf("p = %q, want %q", decoded.P, wantP)
	}
	if strings.Contains(decoded.P, "=") {
		t.Errorf("p should not contain base64 padding: %q", decoded.P)
	}
}

func TestBuildNotification_LowUrgencyMapsToLowPriority(t *testing.T) {
	for _, u := range []usecase.Urgency{usecase.UrgencyVeryLow, usecase.UrgencyLow} {
		n, err := BuildNotification("topic", "token", usecase.Message{Urgency: u})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if n.Priority != 5 {
			t.Errorf("urgency %q: priority = %d, want 5", u, n.Priority)
		}
	}
}

func TestBuildNotification_NoTTLLeavesExpirationZero(t *testing.T) {
	n, err := BuildNotification("topic", "token", usecase.Message{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !n.Expiration.IsZero() {
		t.Errorf("expiration should be zero when TTL is unset, got %v", n.Expiration)
	}
}

func TestBuildNotification_CollapseIDTruncated(t *testing.T) {
	longTopic := strings.Repeat("a", 100)
	n, err := BuildNotification("topic", "token", usecase.Message{Topic: longTopic})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(n.CollapseID) != 64 {
		t.Errorf("collapse id length = %d, want 64", len(n.CollapseID))
	}
}

func TestBuildNotification_OversizedBodyFallsBackToAlertOnly(t *testing.T) {
	// A body this large will push the base64url-encoded JSON payload over
	// APNs' 4096-byte limit; BuildNotification should fall back to an
	// alert-only payload (dropping "p") rather than fail outright.
	bigBody := make([]byte, 4096)
	n, err := BuildNotification("topic", "token", usecase.Message{Body: bigBody})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	raw := n.Payload.([]byte)
	if len(raw) > maxPayloadBytes {
		t.Fatalf("fallback payload still exceeds limit: %d bytes", len(raw))
	}

	var decoded aps
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	if decoded.P != "" {
		t.Errorf("fallback payload should not carry the encrypted body")
	}
	if decoded.Aps.Alert.Title == "" {
		t.Errorf("fallback payload should still have a generic alert title")
	}
}
