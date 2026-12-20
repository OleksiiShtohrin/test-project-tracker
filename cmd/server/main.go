package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/OleksiiShtohrin/test-project-tracker/internal/config"
	"github.com/OleksiiShtohrin/test-project-tracker/internal/httpserver"
	"github.com/OleksiiShtohrin/test-project-tracker/internal/repository"
	"github.com/OleksiiShtohrin/test-project-tracker/internal/service"
)

func main() {
	configPath := flag.String("config", ".env.example", "path to server configuration file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load configuration", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	repo, err := repository.NewSQLiteUserRepository(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed to initialize persistence", slog.String("database_driver", cfg.DatabaseDriver))
		os.Exit(1)
	}
	defer func() {
		if err := repo.Close(); err != nil {
			logger.Error("failed to close database", slog.String("error", err.Error()))
		}
	}()

	svc := service.NewUserService(repo)
	handler := httpserver.NewHandler(svc, logger, cfg.RequestTimeout)

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		// Security: never log DATABASE_URL or sensitive values.
		logger.Info("starting HTTP server",
			slog.Int("port", cfg.ServerPort),
			slog.String("database_driver", cfg.DatabaseDriver),
			slog.Duration("request_timeout", cfg.RequestTimeout),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		logger.Error("server error", slog.String("error", err.Error()))
		os.Exit(1)
	case <-ctx.Done():
		logger.Info("shutting down server gracefully")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}
}
