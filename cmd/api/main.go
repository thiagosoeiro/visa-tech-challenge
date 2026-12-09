// Command api serves the ledger HTTP API: it reads its configuration from the
// environment, migrates the database and serves until SIGINT or SIGTERM.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/httpapi"
	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
	"github.com/thiagosoeiro/visa-tech-challenge/internal/postgres"
)

// Trade-off: 8 s fits inside Docker's default 10 s stop grace period, so
// in-flight requests finish before the container is killed.
const drainTimeout = 8 * time.Second

const defaultHTTPAddr = ":8080"

var errMissingDatabaseURL = errors.New(
	"DATABASE_URL is required (postgres://user:password@host:port/db?sslmode=disable)")

type config struct {
	databaseURL string
	httpAddr    string
}

// loadConfig reads the configuration through getenv (os.Getenv in production).
func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{databaseURL: getenv("DATABASE_URL"), httpAddr: getenv("HTTP_ADDR")}
	if cfg.databaseURL == "" {
		return config{}, errMissingDatabaseURL
	}
	if cfg.httpAddr == "" {
		cfg.httpAddr = defaultHTTPAddr
	}
	return cfg, nil
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("api failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) (err error) {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := postgres.Open(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close database: %w", closeErr))
		}
	}()
	if err := postgres.Migrate(ctx, db); err != nil {
		return err
	}

	service := ledger.NewService(postgres.NewAccountRepository(db), postgres.NewTransactionRepository(db), time.Now)
	ln, err := net.Listen("tcp", cfg.httpAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.httpAddr, err)
	}
	logger.Info("api listening", slog.String("addr", ln.Addr().String()))

	srv := httpapi.NewServer(httpapi.NewRouter(service, logger), logger)
	if err := httpapi.Serve(ctx, srv, ln, drainTimeout); err != nil {
		return err
	}
	logger.Info("api stopped")
	return nil
}
