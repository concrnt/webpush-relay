// Package fcm forwards still-encrypted WebPush payloads to Firebase Cloud
// Messaging as data-only messages. It never decrypts the payload; decryption
// happens on the device inside a FirebaseMessagingService.
package fcm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"google.golang.org/api/option"

	"github.com/concrnt/webpush-relay/internal/infra/config"
	"github.com/concrnt/webpush-relay/internal/usecase"
)

// maxPayloadBytes is FCM's hard limit on the total data payload size
// (4096 bytes) for a single message.
const maxPayloadBytes = 4096

// Sender delivers WebPush messages to FCM as data-only messages, so
// onMessageReceived fires on the device even while the app is backgrounded
// or killed.
type Sender struct {
	client *messaging.Client
	dryRun bool
}

// New constructs a Sender from the relay's FCM config. Extra client options
// (e.g. option.WithHTTPClient with a fake transport, option.WithoutAuthentication)
// can be injected for testing.
func New(ctx context.Context, cfg config.FCM, extraOpts ...option.ClientOption) (*Sender, error) {
	opts, err := credentialOptions(cfg)
	if err != nil {
		return nil, err
	}
	opts = append(opts, extraOpts...)

	return newWithApp(ctx, nil, cfg.DryRun, opts...)
}

// newWithApp constructs a Sender from an explicit *firebase.Config (e.g. to
// pin a ProjectID in tests without real credentials) and client options.
func newWithApp(ctx context.Context, fbConfig *firebase.Config, dryRun bool, opts ...option.ClientOption) (*Sender, error) {
	app, err := firebase.NewApp(ctx, fbConfig, opts...)
	if err != nil {
		return nil, fmt.Errorf("fcm: failed to init firebase app: %w", err)
	}

	client, err := app.Messaging(ctx)
	if err != nil {
		return nil, fmt.Errorf("fcm: failed to init messaging client: %w", err)
	}

	return &Sender{client: client, dryRun: dryRun}, nil
}

func credentialOptions(cfg config.FCM) ([]option.ClientOption, error) {
	if cfg.CredentialsPath != "" {
		return []option.ClientOption{option.WithCredentialsFile(cfg.CredentialsPath)}, nil
	}
	if cfg.CredentialsBase64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(cfg.CredentialsBase64)
		if err != nil {
			return nil, fmt.Errorf("fcm: credentialsBase64 is not valid base64: %w", err)
		}
		return []option.ClientOption{option.WithCredentialsJSON(decoded)}, nil
	}
	return nil, fmt.Errorf("fcm: neither credentialsPath nor credentialsBase64 configured")
}

// BuildMessage maps a WebPush Message onto an FCM data-only message. It
// returns usecase.ErrPayloadTooLarge if the resulting data payload would
// exceed FCM's 4096-byte limit; callers should fall back to a payload-less
// message in that case rather than let FCM reject it outright.
func BuildMessage(registrationToken string, msg usecase.Message) (*messaging.Message, error) {
	m := &messaging.Message{
		Token: registrationToken,
		Data: map[string]string{
			"p": base64.RawURLEncoding.EncodeToString(msg.Body),
			"e": "aes128gcm",
		},
		Android: androidConfigFor(msg),
	}

	if size, err := estimateSize(m); err != nil {
		return nil, err
	} else if size > maxPayloadBytes {
		m.Data = map[string]string{"e": "aes128gcm"}
		if size, err := estimateSize(m); err != nil {
			return nil, err
		} else if size > maxPayloadBytes {
			return nil, usecase.ErrPayloadTooLarge
		}
	}

	return m, nil
}

func androidConfigFor(msg usecase.Message) *messaging.AndroidConfig {
	cfg := &messaging.AndroidConfig{
		Priority: androidPriorityFor(msg.Urgency),
	}
	if msg.Topic != "" {
		cfg.CollapseKey = msg.Topic
	}
	if msg.TTL > 0 {
		ttl := time.Duration(msg.TTL) * time.Second
		cfg.TTL = &ttl
	}
	return cfg
}

func androidPriorityFor(u usecase.Urgency) string {
	switch u {
	case usecase.UrgencyVeryLow, usecase.UrgencyLow:
		return "normal"
	default:
		return "high"
	}
}

func estimateSize(m *messaging.Message) (int, error) {
	raw, err := json.Marshal(m.Data)
	if err != nil {
		return 0, err
	}
	return len(raw), nil
}

// Send pushes msg to a single FCM registration token. It returns
// usecase.ErrUnregistered when FCM reports the token as dead/invalid, and
// wraps any other rejection/error with usecase.ErrUpstream.
func (s *Sender) Send(ctx context.Context, registrationToken string, msg usecase.Message) error {
	m, err := BuildMessage(registrationToken, msg)
	if err != nil {
		return err
	}

	var sendErr error
	if s.dryRun {
		_, sendErr = s.client.SendDryRun(ctx, m)
	} else {
		_, sendErr = s.client.Send(ctx, m)
	}

	if sendErr == nil {
		return nil
	}

	if messaging.IsUnregistered(sendErr) || messaging.IsInvalidArgument(sendErr) {
		return usecase.ErrUnregistered
	}

	return errors.Join(usecase.ErrUpstream, sendErr)
}
