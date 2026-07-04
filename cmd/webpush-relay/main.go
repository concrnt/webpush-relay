package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/labstack/echo/v4"
	echomiddleware "github.com/labstack/echo/v4/middleware"

	"github.com/concrnt/webpush-relay/internal/infra/apns"
	"github.com/concrnt/webpush-relay/internal/infra/config"
	"github.com/concrnt/webpush-relay/internal/infra/fcm"
	"github.com/concrnt/webpush-relay/internal/present/rest"
	"github.com/concrnt/webpush-relay/internal/usecase"
)

var (
	version      = "unknown"
	buildMachine = "unknown"
	buildTime    = "unknown"
	goVersion    = "unknown"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	configPath := os.Getenv("WEBPUSH_RELAY_CONFIG")
	if configPath == "" {
		configPath = "/etc/webpush-relay/config"
	}

	conf, err := config.Load(configPath)
	if err != nil {
		panic("failed to load config: " + err.Error())
	}

	if level, ok := parseLogLevel(conf.Server.LogLevel); ok {
		slog.SetLogLoggerLevel(level)
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
	}

	slog.Info("webpush-relay starting", slog.String("version", version))

	ctx := context.Background()

	var apnsSender usecase.APNsSender
	if conf.APNs.Enabled() {
		sender, err := apns.New(conf.APNs)
		if err != nil {
			panic("failed to init apns sender: " + err.Error())
		}
		apnsSender = sender
		slog.Info("apns sender configured", slog.String("topic", conf.APNs.Topic))
	} else {
		slog.Warn("apns not configured; /apns routes will return 503")
	}

	var fcmSender usecase.FCMSender
	if conf.FCM.Enabled() {
		sender, err := fcm.New(ctx, conf.FCM)
		if err != nil {
			panic("failed to init fcm sender: " + err.Error())
		}
		fcmSender = sender
		slog.Info("fcm sender configured", slog.Bool("dryRun", conf.FCM.DryRun))
	} else {
		slog.Warn("fcm not configured; /fcm routes will return 503")
	}

	relay := usecase.NewRelayUsecase(apnsSender, fcmSender)
	handler := rest.NewHandler(relay)

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true

	e.Use(echomiddleware.Recover())
	e.Use(echomiddleware.LoggerWithConfig(echomiddleware.LoggerConfig{
		Skipper: func(c echo.Context) bool {
			return c.Path() == "/health"
		},
		Format: `{"time":"${time_rfc3339_nano}","remote_ip":"${remote_ip}",` +
			`"host":"${host}","method":"${method}","uri":"${uri}","status":${status},` +
			`"error":"${error}","latency":${latency},"latency_human":"${latency_human}",` +
			`"bytes_in":${bytes_in},"bytes_out":${bytes_out}}` + "\n",
	}))

	handler.RegisterRoutes(e)

	listenAddr := conf.Server.ListenAddr
	if listenAddr == "" {
		listenAddr = ":8000"
	}

	fmt.Fprintf(os.Stderr, "webpush-relay %s (%s, %s, %s)\n", version, buildMachine, buildTime, goVersion)

	e.Logger.Fatal(e.Start(listenAddr))
}

func parseLogLevel(raw string) (slog.Level, bool) {
	var level slog.Level
	switch raw {
	case "debug":
		level = slog.LevelDebug
	case "info", "":
		return slog.LevelInfo, false
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		return slog.LevelInfo, false
	}
	return level, true
}
