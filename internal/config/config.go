// Package config reads process configuration from environment variables.
package config

import (
	"fmt"
	"os"
)

type Config struct {
	DatabaseURL   string // DATABASE_URL
	RedisURL      string // REDIS_URL
	BotToken      string // TELEGRAM_BOT_TOKEN
	WebhookSecret string // TELEGRAM_WEBHOOK_SECRET: sent by Telegram in X-Telegram-Bot-Api-Secret-Token
	HTTPAddr      string // HTTP_ADDR, default ":8080"
}

func Load() Config {
	return Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		RedisURL:      getenv("REDIS_URL", "redis://localhost:6379/0"),
		BotToken:      os.Getenv("TELEGRAM_BOT_TOKEN"),
		WebhookSecret: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
		HTTPAddr:      getenv("HTTP_ADDR", ":8080"),
	}
}

// Require returns an error naming every listed variable that is empty.
func Require(pairs ...string) error {
	var missing []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			missing = append(missing, pairs[i])
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required environment variables: %v", missing)
	}
	return nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
