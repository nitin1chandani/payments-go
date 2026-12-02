package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/nitin1chandani/payments/internal/platform/config"
	"github.com/nitin1chandani/payments/internal/platform/httpx"
	"github.com/nitin1chandani/payments/internal/platform/logging"
	"github.com/nitin1chandani/payments/internal/platform/postgres"
	"github.com/nitin1chandani/payments/internal/wallet"
)

// version is stamped at build time: go build -ldflags "-X main.version=v1.2.3"
var version = "dev"

func main() {
	godotenv.Load()
	cfg, err := loadConfig(config.NewEnv(os.LookupEnv))
	if err != nil {
		// there is no logger yet: its settings are part of configuration
		fmt.Fprintln(os.Stderr, "wallet: ", err)
		os.Exit(2)
	}

	logger := logging.NewLogger(os.Stdout, logging.Options{
		Service: "wallet-service",
		Version: version,
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
	})

	//this line customizing the default logger
	slog.SetDefault(logger)

	logger.Info("starting", "env", cfg.Env, "log_level", cfg.LogLevel.String())
	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBMaxConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
		os.Exit(1)
	}

	logger.Info("connected to postgres", "max_conns", pool.Config().MaxConns)

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJson(w, r, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			logger.WarnContext(ctx, "not ready: database unreachable", "err", err)
			httpx.WriteJson(w, r, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		httpx.WriteJson(w, r, http.StatusOK, map[string]string{"status": "ready"})
	})

	svc := wallet.NewService(wallet.NewStore(pool))
	wallet.NewHandler(svc).Register(mux)

	mux.HandleFunc("/", httpx.NotFound)

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		// we wrapped mux with Recover then Recover with AccessLog then Accesslog with RequestID
		// RequestID(AccessLog(Recover(mux)))
		// RequestID -> AccessLog -> Recover -> mux -> handler
		Handler: httpx.Chain(
			mux,
			httpx.RequestID,
			httpx.AccessLog(logger),
			httpx.Recover(logger),
		),
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn), // this logger will be used by internal if there is connection or file system issue
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("wallet service listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down gracefully")
	// close the server

	// waiting for graceful shutdown
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	// inside shutdown we have ctx.done it blocks there, after timeout code will be continued
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown failed", "err", err)
	}

	logger.Info("server stopped")

	// close the pool
	pool.Close()
	logger.Info("database pool closed")

}
