// Package rest exposes the WebPush-shaped HTTP endpoints that WebPush
// senders (e.g. concrnt's NotificationReactor) POST encrypted payloads to.
package rest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/concrnt/webpush-relay/internal/present/rest/presenter"
	"github.com/concrnt/webpush-relay/internal/usecase"
)

// upstreamTimeout bounds how long a single relay call is allowed to take
// against APNs/FCM before the caller (the WebPush sender) gets a 504.
const upstreamTimeout = 10 * time.Second

// maxBodyBytes is a sanity bound on the WebPush POST body; RFC 8291 payloads
// are small (well under the 4KB provider limits), so anything past this is
// certainly not a valid encrypted message.
const maxBodyBytes = 8 * 1024

type Handler struct {
	relay *usecase.RelayUsecase
}

func NewHandler(relay *usecase.RelayUsecase) *Handler {
	return &Handler{relay: relay}
}

func (h *Handler) RegisterRoutes(e *echo.Echo) {
	e.POST("/apns/:environment/:device_token", h.handleAPNs)
	e.POST("/fcm/:registration_token", h.handleFCM)
	e.GET("/health", h.handleHealth)
}

func (h *Handler) handleHealth(c echo.Context) error {
	return c.String(http.StatusOK, "ok")
}

func (h *Handler) handleAPNs(c echo.Context) error {
	env, err := parseEnvironment(c.Param("environment"))
	if err != nil {
		return presenter.BadRequestMessage(c, err.Error())
	}

	deviceToken := c.Param("device_token")
	if deviceToken == "" {
		return presenter.BadRequestMessage(c, "device_token must not be empty")
	}

	msg, err := parseMessage(c)
	if err != nil {
		return h.respondParseError(c, err)
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), upstreamTimeout)
	defer cancel()

	err = h.relay.RelayAPNs(ctx, env, deviceToken, msg)
	return h.respond(c, err)
}

func (h *Handler) handleFCM(c echo.Context) error {
	registrationToken := c.Param("registration_token")
	if registrationToken == "" {
		return presenter.BadRequestMessage(c, "registration_token must not be empty")
	}

	msg, err := parseMessage(c)
	if err != nil {
		return h.respondParseError(c, err)
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), upstreamTimeout)
	defer cancel()

	err = h.relay.RelayFCM(ctx, registrationToken, msg)
	return h.respond(c, err)
}

func (h *Handler) respondParseError(c echo.Context, err error) error {
	if errors.Is(err, errUnsupportedEncoding) {
		return presenter.UnsupportedMediaType(c, err.Error())
	}
	return presenter.BadRequestMessage(c, err.Error())
}

func (h *Handler) respond(c echo.Context, err error) error {
	switch {
	case err == nil:
		return presenter.Created(c)
	case errors.Is(err, usecase.ErrNotConfigured):
		return presenter.ServiceUnavailable(c, err.Error())
	case errors.Is(err, usecase.ErrUnregistered):
		return presenter.Gone(c, "subscription is no longer valid")
	case errors.Is(err, usecase.ErrPayloadTooLarge):
		return presenter.PayloadTooLarge(c, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return presenter.GatewayTimeout(c, err)
	default:
		return presenter.BadGateway(c, err)
	}
}

func parseEnvironment(raw string) (usecase.Environment, error) {
	switch raw {
	case "production":
		return usecase.EnvironmentProduction, nil
	case "sandbox", "development":
		return usecase.EnvironmentSandbox, nil
	default:
		return "", errUnknownEnvironment(raw)
	}
}

type errUnknownEnvironment string

func (e errUnknownEnvironment) Error() string {
	return "unknown environment: " + string(e)
}

var errUnsupportedEncoding = errors.New("unsupported Content-Encoding")

func parseMessage(c echo.Context) (usecase.Message, error) {
	req := c.Request()

	encoding := req.Header.Get("Content-Encoding")
	if encoding != "aes128gcm" {
		return usecase.Message{}, fmt.Errorf("%w: %s", errUnsupportedEncoding, encoding)
	}

	body, err := io.ReadAll(http.MaxBytesReader(c.Response(), req.Body, maxBodyBytes))
	if err != nil {
		return usecase.Message{}, fmt.Errorf("failed to read body: %w", err)
	}
	if len(body) == 0 {
		return usecase.Message{}, errors.New("body must not be empty")
	}

	msg := usecase.Message{
		Body:    body,
		Urgency: parseUrgency(req.Header.Get("Urgency")),
		Topic:   req.Header.Get("Topic"),
	}
	if ttl := req.Header.Get("TTL"); ttl != "" {
		if v, err := strconv.Atoi(ttl); err == nil {
			msg.TTL = v
		}
	}

	return msg, nil
}

func parseUrgency(raw string) usecase.Urgency {
	switch usecase.Urgency(raw) {
	case usecase.UrgencyVeryLow:
		return usecase.UrgencyVeryLow
	case usecase.UrgencyLow:
		return usecase.UrgencyLow
	case usecase.UrgencyHigh:
		return usecase.UrgencyHigh
	default:
		return usecase.UrgencyNormal
	}
}
