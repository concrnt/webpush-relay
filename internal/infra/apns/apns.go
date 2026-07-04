// Package apns forwards still-encrypted WebPush payloads to Apple Push
// Notification service. It never decrypts the payload; decryption happens on
// the device inside a Notification Service Extension.
package apns

import (
	"context"
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sideshow/apns2"
	"github.com/sideshow/apns2/token"

	"github.com/concrnt/webpush-relay/internal/infra/config"
	"github.com/concrnt/webpush-relay/internal/usecase"
)

// maxPayloadBytes is APNs' hard limit on the total JSON payload size for a
// standard remote notification (RFC: 4096 bytes).
const maxPayloadBytes = 4096

// aps is the notification payload shape delivered to the device. "p" carries
// the base64url(no padding)-encoded raw aes128gcm WebPush body; "e" names the
// content encoding so the Notification Service Extension can reject anything
// it doesn't understand.
type aps struct {
	Aps struct {
		Alert          apsAlert `json:"alert"`
		MutableContent int      `json:"mutable-content"`
	} `json:"aps"`
	P string `json:"p,omitempty"`
	E string `json:"e,omitempty"`
}

type apsAlert struct {
	Title string `json:"title"`
}

const fallbackTitle = "新しい通知があります"

// Sender delivers WebPush messages to APNs over token-based (JWT) auth, using
// separate clients for the production and sandbox (development) environments
// so both push types are reachable through the same relay with one .p8 key.
type Sender struct {
	topic       string
	production  *apns2.Client
	development *apns2.Client
}

func New(cfg config.APNs) (*Sender, error) {
	authKey, err := loadAuthKey(cfg)
	if err != nil {
		return nil, fmt.Errorf("apns: failed to load auth key: %w", err)
	}

	tok := &token.Token{
		AuthKey: authKey,
		KeyID:   cfg.KeyID,
		TeamID:  cfg.TeamID,
	}

	return &Sender{
		topic:       cfg.Topic,
		production:  apns2.NewTokenClient(tok).Production(),
		development: apns2.NewTokenClient(tok).Development(),
	}, nil
}

func loadAuthKey(cfg config.APNs) (*ecdsa.PrivateKey, error) {
	if cfg.KeyPath != "" {
		return token.AuthKeyFromFile(cfg.KeyPath)
	}
	if cfg.KeyBase64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(cfg.KeyBase64)
		if err != nil {
			return nil, fmt.Errorf("apns: keyBase64 is not valid base64: %w", err)
		}
		return token.AuthKeyFromBytes(decoded)
	}
	return nil, fmt.Errorf("apns: neither keyPath nor keyBase64 configured")
}

func (s *Sender) clientFor(env usecase.Environment) (*apns2.Client, error) {
	switch env {
	case usecase.EnvironmentProduction:
		return s.production, nil
	case usecase.EnvironmentSandbox:
		return s.development, nil
	default:
		return nil, fmt.Errorf("apns: unknown environment %q", env)
	}
}

// BuildNotification maps a WebPush Message onto an APNs Notification. It
// returns usecase.ErrPayloadTooLarge (without a device round-trip) if the
// resulting JSON payload would exceed APNs' 4096-byte limit; callers should
// fall back to a payload-less alert in that case rather than let APNs reject
// it opaquely.
func BuildNotification(topic, deviceToken string, msg usecase.Message) (*apns2.Notification, error) {
	payload := buildPayload(msg)

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxPayloadBytes {
		payload = fallbackPayload()
		raw, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		if len(raw) > maxPayloadBytes {
			return nil, usecase.ErrPayloadTooLarge
		}
	}

	n := &apns2.Notification{
		DeviceToken: deviceToken,
		Topic:       topic,
		Payload:     raw,
		PushType:    apns2.PushTypeAlert,
		Priority:    priorityFor(msg.Urgency),
	}
	if msg.Topic != "" {
		n.CollapseID = truncateCollapseID(msg.Topic)
	}
	if msg.TTL > 0 {
		n.Expiration = time.Now().Add(time.Duration(msg.TTL) * time.Second)
	}
	return n, nil
}

func buildPayload(msg usecase.Message) aps {
	var p aps
	p.Aps.Alert.Title = fallbackTitle
	p.Aps.MutableContent = 1
	p.P = base64.RawURLEncoding.EncodeToString(msg.Body)
	p.E = "aes128gcm"
	return p
}

func fallbackPayload() aps {
	var p aps
	p.Aps.Alert.Title = fallbackTitle
	p.Aps.MutableContent = 1
	return p
}

func priorityFor(u usecase.Urgency) int {
	switch u {
	case usecase.UrgencyVeryLow, usecase.UrgencyLow:
		return apns2.PriorityLow
	default:
		return apns2.PriorityHigh
	}
}

func truncateCollapseID(topic string) string {
	const maxCollapseIDBytes = 64
	if len(topic) <= maxCollapseIDBytes {
		return topic
	}
	return topic[:maxCollapseIDBytes]
}

// Send pushes msg to a single APNs device token. It returns
// usecase.ErrUnregistered when APNs reports the token as dead, and wraps any
// other rejection/error with usecase.ErrUpstream.
func (s *Sender) Send(ctx context.Context, env usecase.Environment, deviceToken string, msg usecase.Message) error {
	client, err := s.clientFor(env)
	if err != nil {
		return err
	}

	notification, err := BuildNotification(s.topic, deviceToken, msg)
	if err != nil {
		return err
	}

	resp, err := client.PushWithContext(ctx, notification)
	if err != nil {
		return errors.Join(usecase.ErrUpstream, err)
	}

	if resp.Sent() {
		return nil
	}

	switch resp.Reason {
	case apns2.ReasonUnregistered, apns2.ReasonBadDeviceToken, apns2.ReasonExpiredToken:
		return usecase.ErrUnregistered
	case apns2.ReasonPayloadTooLarge:
		return usecase.ErrPayloadTooLarge
	default:
		return fmt.Errorf("%w: apns status=%d reason=%s", usecase.ErrUpstream, resp.StatusCode, resp.Reason)
	}
}
