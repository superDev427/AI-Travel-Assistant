// cmd/server is the application entry point. It loads config, applies
// migrations, ingests the FAQ corpus, builds all dependencies, registers the
// tools, and starts the HTTP server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/xm/travel-assistant/internal/agent"
	"github.com/xm/travel-assistant/internal/config"
	"github.com/xm/travel-assistant/internal/faq"
	"github.com/xm/travel-assistant/internal/httpapi"
	"github.com/xm/travel-assistant/internal/llm"
	"github.com/xm/travel-assistant/internal/observability"
	"github.com/xm/travel-assistant/internal/providers/amadeus"
	"github.com/xm/travel-assistant/internal/providers/exchangerate"
	"github.com/xm/travel-assistant/internal/providers/httpx"
	"github.com/xm/travel-assistant/internal/providers/openmeteo"
	"github.com/xm/travel-assistant/internal/storage/repos"
	"github.com/xm/travel-assistant/internal/storage/sqlite"
	"github.com/xm/travel-assistant/internal/tools"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		// Non-fatal warnings are emitted via slog; required-config errors abort.
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("config", "err", err)
		os.Exit(1)
	}
	logger := observability.NewLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	db, err := sqlite.Open(cfg.DBPath)
	if err != nil {
		logger.Error("open db", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	chatRepo := repos.NewChatRepo(db)
	bookingRepo := repos.NewBookingRepo(db)
	faqRepo := repos.NewFAQRepo(db)

	if n, err := faq.Ingest(context.Background(), faqRepo); err != nil {
		logger.Error("faq ingest", "err", err)
		os.Exit(1)
	} else {
		logger.Info("faq ingested", "chunks", n)
	}

	httpClient := httpx.New(nil)
	openMeteo := openmeteo.New(cfg.OpenMeteoBaseURL, cfg.OpenMeteoGeocodingBaseURL, httpClient)
	amadeusClient := amadeus.New(cfg.AmadeusBaseURL, cfg.AmadeusClientID, cfg.AmadeusClientSecret, httpClient)
	xrate := exchangerate.New(cfg.ExchangeRateBaseURL, cfg.ExchangeRateAccessKey, httpClient)

	registry := tools.NewRegistry()
	tools.RegisterWeatherTools(registry, openMeteo)
	tools.RegisterFlightTool(registry, amadeusClient)
	tools.RegisterHotelTool(registry, amadeusClient)
	tools.RegisterExchangeTool(registry, xrate)
	tools.RegisterFAQTool(registry, faqRepo)
	tools.RegisterBookingTools(registry, bookingRepo)
	tools.RegisterEscalateTool(registry)

	var llmClient llm.Client
	if cfg.DemoMode {
		llmClient = llm.NewDemoClient()
		logger.Warn("DEMO MODE active — no Anthropic API key configured. " +
			"Assistant replies are scripted. To use the real LLM, set ANTHROPIC_API_KEY in .env.")
	} else {
		llmClient = llm.NewAnthropicClient(cfg.AnthropicAPIKey, cfg.AnthropicModel)
	}

	a := agent.New(llmClient, registry, chatRepo, logger)

	router := httpapi.NewRouter(httpapi.Deps{
		Logger:      logger,
		Agent:       a,
		ChatRepo:    chatRepo,
		BookingRepo: bookingRepo,
		DemoMode:    cfg.DemoMode,
	})

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		// No write timeout: SSE responses are long-lived.
	}

	// Graceful shutdown.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		logger.Info("shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	logger.Info("listening", "addr", cfg.HTTPAddr, "model", cfg.AnthropicModel, "tools", registry.Names())
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("listen", "err", err)
		os.Exit(1)
	}
}
