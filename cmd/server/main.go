package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kkonst40/chat-service/internal/app"
	"github.com/kkonst40/chat-service/internal/config"
	"github.com/kkonst40/chat-service/internal/service/logger"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config loading failed: %v\n", err)
		os.Exit(1)
	}

	log, err := logger.New(cfg.Env, os.Stdout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "logger initialization failed: %v\n", err)
		os.Exit(1)
	}
	slog.SetDefault(log)

	slog.Info("application_starting", "listen_addr", ":"+cfg.Port)

	application, err := app.New(cfg)
	if err != nil {
		slog.Error("application_create_failed", "error", err)
		os.Exit(1)
	}

	appCtx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGINT)
	defer cancel()

	go func() {
		if err := application.Run(appCtx); err != nil {
			slog.Error("application_run_failed", "error", err)
			os.Exit(1)
		}
	}()

	<-appCtx.Done()

	slog.Info("application_shutdown_started")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	application.Shutdown(shutdownCtx)

	slog.Info("application_shutdown_finished")
}
