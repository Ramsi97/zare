// Package config reads process configuration from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	DatabaseURL   string // DATABASE_URL
	RedisURL      string // REDIS_URL
	BotToken      string // TELEGRAM_BOT_TOKEN
	TelegramAPI   string // TELEGRAM_API_URL, default https://api.telegram.org (a fake server in tests)
	WebhookSecret string // TELEGRAM_WEBHOOK_SECRET: sent by Telegram in X-Telegram-Bot-Api-Secret-Token
	HTTPAddr      string // HTTP_ADDR, default ":8080"

	GroqAPIKey string // GROQ_API_KEY; empty means classify with rules only
	GroqModel  string // GROQ_MODEL, default openai/gpt-oss-120b
	GroqRPM    int    // GROQ_RPM: requests per minute, default 8 (free tier allowed 10 for gpt-oss-120b in Dec 2026)
}

func Load() Config {
	return Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		RedisURL:      getenv("REDIS_URL", "redis://localhost:6379/0"),
		BotToken:      os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramAPI:   getenv("TELEGRAM_API_URL", "https://api.telegram.org"),
		WebhookSecret: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
		HTTPAddr:      getenv("HTTP_ADDR", ":8080"),
		GroqAPIKey:    os.Getenv("GROQ_API_KEY"),
		GroqModel:     os.Getenv("GROQ_MODEL"),
		GroqRPM:       getint("GROQ_RPM", 8),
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

func getint(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return n
	}
	return def
}
