// Command processor removes duplicate posts and classifies the rest.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ramsi97/zare/internal/classify"
	"github.com/Ramsi97/zare/internal/config"
	"github.com/Ramsi97/zare/internal/db"
	"github.com/Ramsi97/zare/internal/processor"
	"github.com/Ramsi97/zare/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("processor stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config.Load()
	if err := config.Require("DATABASE_URL", cfg.DatabaseURL); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if _, err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	primary := classify.New(cfg.GroqAPIKey, cfg.GroqModel, cfg.GroqRPM)
	if cfg.GroqAPIKey == "" {
		log.Warn("GROQ_API_KEY not set; classifying with rules only")
	}
	p := &processor.Processor{
		Store:         &store.Store{DB: pool},
		Primary:       primary,
		Fallback:      classify.Rules{},
		FallbackAfter: 3 * time.Hour,
		Batch:         10,
		Lease:         5 * time.Minute,
		Poll:          5 * time.Second,
		Log:           log,
	}
	log.Info("processor started")
	return p.Run(ctx)
}
