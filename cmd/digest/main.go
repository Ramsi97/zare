// Command digest sends each student's daily digest at their chosen hour.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ramsi97/zare/internal/config"
	"github.com/Ramsi97/zare/internal/db"
	"github.com/Ramsi97/zare/internal/digest"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("digest stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config.Load()
	if err := config.Require("DATABASE_URL", cfg.DatabaseURL, "TELEGRAM_BOT_TOKEN", cfg.BotToken); err != nil {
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
	tg := telegram.NewClient(cfg.BotToken)
	tg.BaseURL = cfg.TelegramAPI
	s := &digest.Service{Store: &store.Store{DB: pool}, TG: tg, Log: log, Spacing: 50 * time.Millisecond}
	log.Info("digest scheduler started")
	return s.Run(ctx, time.Minute)
}
