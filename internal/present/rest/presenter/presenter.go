package presenter

import (
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v4"
)

type errorResponse struct {
	Error string `json:"error"`
}

func Created(c echo.Context) error {
	return c.NoContent(http.StatusCreated)
}

func BadRequestMessage(c echo.Context, msg string) error {
	slog.Warn("bad request", slog.String("error", msg))
	return c.JSON(http.StatusBadRequest, errorResponse{Error: msg})
}

func Gone(c echo.Context, msg string) error {
	slog.Info("gone", slog.String("error", msg))
	return c.JSON(http.StatusGone, errorResponse{Error: msg})
}

func PayloadTooLarge(c echo.Context, msg string) error {
	slog.Warn("payload too large", slog.String("error", msg))
	return c.JSON(http.StatusRequestEntityTooLarge, errorResponse{Error: msg})
}

func UnsupportedMediaType(c echo.Context, msg string) error {
	slog.Warn("unsupported media type", slog.String("error", msg))
	return c.JSON(http.StatusUnsupportedMediaType, errorResponse{Error: msg})
}

func ServiceUnavailable(c echo.Context, msg string) error {
	slog.Warn("service unavailable", slog.String("error", msg))
	return c.JSON(http.StatusServiceUnavailable, errorResponse{Error: msg})
}

func GatewayTimeout(c echo.Context, err error) error {
	slog.Warn("gateway timeout", slog.String("error", err.Error()))
	return c.JSON(http.StatusGatewayTimeout, errorResponse{Error: err.Error()})
}

func BadGateway(c echo.Context, err error) error {
	slog.Error("bad gateway", slog.String("error", err.Error()))
	return c.JSON(http.StatusBadGateway, errorResponse{Error: err.Error()})
}

func InternalError(c echo.Context, err error) error {
	slog.Error("internal error", slog.String("error", err.Error()))
	return c.JSON(http.StatusInternalServerError, errorResponse{Error: err.Error()})
}
