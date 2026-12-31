// Command api serves the REST API used by the website.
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

	"github.com/Ramsi97/zare/internal/api"
	"github.com/Ramsi97/zare/internal/config"
	"github.com/Ramsi97/zare/internal/db"
	"github.com/Ramsi97/zare/internal/digest"
	"github.com/Ramsi97/zare/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config.Load()
	if err := config.Require("DATABASE_URL", cfg.DatabaseURL, "TELEGRAM_BOT_TOKEN", cfg.BotToken); err != nil {
		return err
	}
	if cfg.WebOrigin == "" {
		log.Warn("WEB_ORIGIN not set; requests from other sites are not refused (development only)")
	}
	if cfg.DevLogin {
		if !api.DevLoginAllowed(cfg.WebOrigin) {
			return errors.New("API_DEV_LOGIN=1 needs WEB_ORIGIN=http://localhost:<port>; never enable it in production")
		}
		log.Warn("dev sign-in is on: anyone who can reach this API can sign in as any Telegram ID")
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

	st := &store.Store{DB: pool}
	srv := &api.Server{
		Store: st, Digest: &digest.Service{Store: st, Log: log},
		BotToken: cfg.BotToken, BotUsername: cfg.BotUsername,
		WebOrigin: cfg.WebOrigin, DevLogin: cfg.DevLogin, Log: log,
	}
	hs := &http.Server{
		Addr:              cfg.APIAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hs.Shutdown(sctx) //nolint:errcheck
	}()
	log.Info("api listening", "addr", cfg.APIAddr)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return ctx.Err()
}
