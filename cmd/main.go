package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/basebandit/falkor-mini-project/internal/config"
	"github.com/basebandit/falkor-mini-project/internal/graph"
	"github.com/basebandit/falkor-mini-project/internal/llm"
	"github.com/basebandit/falkor-mini-project/internal/memory"
	"github.com/basebandit/falkor-mini-project/internal/server"
	"github.com/basebandit/falkor-mini-project/internal/telemetry"

	"github.com/caarlos0/env/v11"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var cfg config.Config
	if err := env.Parse(&cfg); err != nil {
		logger.Error("loading config", "err", err)
		os.Exit(1)
	}

	shutdownTracer, err := telemetry.Init(ctx, cfg.OTelEndpoint, cfg.ServiceName)
	if err != nil {
		logger.Error("initializing telemetry", "err", err)
		os.Exit(1)
	}
	defer shutdownTracer(context.Background())

	llmClient := llm.New(cfg.OpenAIKey, cfg.OpenAIModel)

	memStore, err := memory.New(ctx, cfg.PostgresDSN())
	if err != nil {
		logger.Error("initializing memory store", "err", err)
		os.Exit(1)
	}
	defer memStore.Close()

	graphStore, err := graph.New(cfg.FalkorAddr())
	if err != nil {
		logger.Error("initializing graph store", "err", err)
		os.Exit(1)
	}

	srv := server.New(&cfg, llmClient, memStore, graphStore, logger)

	httpSrv := &http.Server{
		Addr:    ":" + cfg.HTTPPort,
		Handler: srv.Routes(),
	}

	go func() {
		logger.Info("server starting", "port", cfg.HTTPPort)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}
