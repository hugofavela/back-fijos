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

	"back-fijos/internal/config"
	"back-fijos/internal/firebaseaccess"
	"back-fijos/internal/httpapi"
	"back-fijos/internal/imgopt"
	"back-fijos/internal/openrouter"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := config.Load(".env")
	if err != nil {
		logger.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	optimizer := imgopt.New(imgopt.Options{
		MaxDimension: cfg.ImageMaxDimension,
		JPEGQuality:  cfg.ImageJPEGQuality,
	})

	orClient := openrouter.NewClient(openrouter.Config{
		APIKey:      cfg.OpenRouterAPIKey,
		BaseURL:     cfg.OpenRouterBaseURL,
		Model:       cfg.OpenRouterModel,
		Timeout:     cfg.OpenRouterTimeout,
		HTTPReferer: cfg.OpenRouterHTTPReferer,
		AppTitle:    cfg.OpenRouterAppTitle,
	})

	access, err := firebaseaccess.New(context.Background(), cfg.FirebaseProjectID, cfg.FirestoreDatabase, cfg.ReceiptDailyLimit)
	if err != nil {
		logger.Error("cannot initialize Firebase Admin, check project and server credentials")
		os.Exit(1)
	}
	defer access.Close()

	zoneName := os.Getenv("RECEIPT_TIMEZONE")
	if zoneName == "" {
		zoneName = "America/Ciudad_Juarez"
	}
	zone, err := time.LoadLocation(zoneName)
	if err != nil {
		logger.Error("invalid RECEIPT_TIMEZONE", "error", err)
		os.Exit(1)
	}
	handler := httpapi.NewHandler(orClient, access, optimizer, logger, cfg.MaxUploadBytes, cfg.OpenRouterModel)
	router := httpapi.NewRouter(handler, httpapi.RouterOptions{
		Zone:                  zone,
		AllowedUIDs:           cfg.ReceiptAllowedUIDs,
		Logger:                logger,
		CORSAllowedOrigins:    cfg.CORSAllowedOrigins,
		MaxConcurrentRequests: cfg.MaxConcurrentRequests,
	})

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadTimeout:       cfg.ReadTimeout,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    32 << 10,
	}
	// Emulator tokens are only suitable for local development.
	if os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") != "" {
		server.Addr = "127.0.0.1:" + cfg.Port
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting receipt analyzer API",
			"addr", server.Addr,
			"model", cfg.OpenRouterModel,
			"max_upload_bytes", cfg.MaxUploadBytes,
			"image_max_dimension", cfg.ImageMaxDimension,
			"image_jpeg_quality", cfg.ImageJPEGQuality,
		)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining connections")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
			os.Exit(1)
		}
		logger.Info("server stopped cleanly")
	}
}
