// Command worker consumes queued Telegram updates and stores them.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Ramsi97/zare/internal/bot"
	"github.com/Ramsi97/zare/internal/config"
	"github.com/Ramsi97/zare/internal/db"
	"github.com/Ramsi97/zare/internal/digest"
	"github.com/Ramsi97/zare/internal/queue"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
	"github.com/Ramsi97/zare/internal/worker"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("worker stopped", "err", err)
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
	applied, err := db.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	if len(applied) > 0 {
		log.Info("applied migrations", "versions", applied)
	}

	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return err
	}
	rdb := redis.NewClient(opts)
	defer rdb.Close()

	host, _ := os.Hostname()
	c := &queue.Consumer{
		RDB:       rdb,
		Stream:    queue.DefaultStream,
		Group:     queue.DefaultGroup,
		Name:      fmt.Sprintf("%s-%d", host, os.Getpid()),
		ClaimIdle: 30 * time.Second,
		Block:     5 * time.Second,
		Batch:     20,
		Log:       log,
	}
	st := &store.Store{DB: pool}
	w := &worker.Worker{Store: st, Log: log}
	if cfg.BotToken != "" {
		tg := telegram.NewClient(cfg.BotToken)
		tg.BaseURL = cfg.TelegramAPI
		w.Bot = &bot.Bot{Store: st, TG: tg, Digest: &digest.Service{Store: st, TG: tg, Log: log}, Log: log}
	} else {
		log.Warn("TELEGRAM_BOT_TOKEN not set; student messages are ignored")
	}
	log.Info("worker started", "consumer", c.Name)
	return c.Run(ctx, w.Handle)
}
