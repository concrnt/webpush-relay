package usecase

import (
	"context"
	"errors"
)

// Environment is the APNs environment a device token belongs to.
type Environment string

const (
	EnvironmentProduction Environment = "production"
	EnvironmentSandbox    Environment = "sandbox"
)

// Urgency mirrors the WebPush "Urgency" header (RFC 8030 §5.3).
type Urgency string

const (
	UrgencyVeryLow Urgency = "very-low"
	UrgencyLow     Urgency = "low"
	UrgencyNormal  Urgency = "normal"
	UrgencyHigh    Urgency = "high"
)

// Message is the still-encrypted WebPush payload plus the headers needed to
// forward it to a native push provider. The relay never inspects Body.
type Message struct {
	Body    []byte
	TTL     int // seconds; 0 means "not specified"
	Urgency Urgency
	Topic   string
}

var (
	// ErrUnregistered means the provider reports the device token / registration
	// token is no longer valid. Callers should translate this to 410 Gone so the
	// WebPush sender can drop the subscription.
	ErrUnregistered = errors.New("device token is no longer registered")

	// ErrPayloadTooLarge means the message would exceed the provider's payload
	// size limit even before accounting for JSON/base64 overhead.
	ErrPayloadTooLarge = errors.New("payload too large for provider")

	// ErrUpstream wraps an unexpected error returned by the provider (i.e. not a
	// registration failure). Deliberately generic since apns2/FCM errors both
	// implement error already; RelayUsecase wraps them with this sentinel via
	// errors.Join so callers can errors.Is(err, ErrUpstream).
	ErrUpstream = errors.New("upstream provider error")

	// ErrNotConfigured means the relay was not configured with credentials for
	// the requested provider.
	ErrNotConfigured = errors.New("provider not configured")
)

// APNsSender delivers an already-encrypted WebPush body to a single APNs
// device token.
type APNsSender interface {
	Send(ctx context.Context, env Environment, deviceToken string, msg Message) error
}

// FCMSender delivers an already-encrypted WebPush body to a single FCM
// registration token.
type FCMSender interface {
	Send(ctx context.Context, registrationToken string, msg Message) error
}

// RelayUsecase is the seam between the HTTP layer and the concrete provider
// clients. Either sender may be nil if the relay wasn't configured for that
// provider.
type RelayUsecase struct {
	apns APNsSender
	fcm  FCMSender
}

func NewRelayUsecase(apns APNsSender, fcm FCMSender) *RelayUsecase {
	return &RelayUsecase{apns: apns, fcm: fcm}
}

func (u *RelayUsecase) RelayAPNs(ctx context.Context, env Environment, deviceToken string, msg Message) error {
	if u.apns == nil {
		return ErrNotConfigured
	}
	return u.apns.Send(ctx, env, deviceToken, msg)
}

func (u *RelayUsecase) RelayFCM(ctx context.Context, registrationToken string, msg Message) error {
	if u.fcm == nil {
		return ErrNotConfigured
	}
	return u.fcm.Send(ctx, registrationToken, msg)
}
