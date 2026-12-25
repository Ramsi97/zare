// Command zarectl is the operator tool: migrations, channel consent, webhook.
//
//	zarectl migrate
//	zarectl channels list
//	zarectl channels approve -id -100123 -owner "Name" -terms "Signed form, 2026-12-24" [-owner-tg 42] [-ai "Provider"] [-public]
//	zarectl channels reject  -id -100123
//	zarectl channels withdraw -id -100123
//	zarectl webhook set -url https://example.com/telegram/webhook
//	zarectl webhook info
//	zarectl classify [-rules] [-date 2026-12-24] "post text"
//	zarectl posts stats | reprocess [-all] | export [-n 100] [-o review.csv] | eval [-file review.csv]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Ramsi97/zare/internal/config"
	"github.com/Ramsi97/zare/internal/db"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
)

const usage = `usage:
  zarectl migrate
  zarectl channels list
  zarectl channels approve -id ID -owner NAME -terms TEXT [-owner-tg ID] [-ai PROVIDER] [-public]
  zarectl channels reject -id ID
  zarectl channels withdraw -id ID
  zarectl webhook set -url URL
  zarectl webhook info
  zarectl classify [-rules] [-date YYYY-MM-DD] "post text" | -file post.txt
  zarectl posts stats
  zarectl posts reprocess [-all]
  zarectl posts export [-n 100] [-o review.csv]
  zarectl posts eval [-file review.csv]`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := config.Load()

	switch args[0] {
	case "migrate":
		s, closeFn, err := openStore(ctx, cfg)
		if err != nil {
			return err
		}
		defer closeFn()
		applied, err := db.Migrate(ctx, s.DB)
		if err != nil {
			return err
		}
		fmt.Printf("applied %d migration(s): %v\n", len(applied), applied)
		return nil
	case "channels":
		return channels(ctx, cfg, args[1:])
	case "webhook":
		return webhook(ctx, cfg, args[1:])
	case "classify":
		return classifyCmd(ctx, cfg, args[1:])
	case "posts":
		return posts(ctx, cfg, args[1:])
	}
	return fmt.Errorf("%s", usage)
}

func openStore(ctx context.Context, cfg config.Config) (*store.Store, func(), error) {
	if err := config.Require("DATABASE_URL", cfg.DatabaseURL); err != nil {
		return nil, nil, err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	return &store.Store{DB: pool}, pool.Close, nil
}

func channels(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	fs := flag.NewFlagSet("channels "+args[0], flag.ContinueOnError)
	id := fs.Int64("id", 0, "channel Telegram ID, e.g. -1001234567890")
	owner := fs.String("owner", "", "channel owner's name")
	ownerTG := fs.Int64("owner-tg", 0, "channel owner's Telegram user ID")
	terms := fs.String("terms", "", "what the owner agreed to, or a reference to the signed text")
	ai := fs.String("ai", "", "AI service named in the agreement")
	public := fs.Bool("public", false, "owner allows summaries on public pages")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	s, closeFn, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn()

	needID := func() error {
		if *id == 0 {
			return fmt.Errorf("-id is required")
		}
		return nil
	}

	switch args[0] {
	case "list":
		list, err := s.ListChannels(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "TELEGRAM ID\tSTATUS\tPOSTS\tUSERNAME\tTITLE")
		for _, c := range list {
			fmt.Fprintf(tw, "%d\t%s\t%d\t%s\t%s\n", c.TelegramID, c.Status, c.PostCount, c.Username, c.Title)
		}
		return tw.Flush()
	case "approve":
		if err := needID(); err != nil {
			return err
		}
		c := store.Consent{OwnerName: *owner, Terms: *terms, AIProvider: *ai, PublicPages: *public}
		if *ownerTG != 0 {
			c.OwnerTelegramID = ownerTG
		}
		if err := s.Approve(ctx, *id, c); err != nil {
			return err
		}
		fmt.Printf("channel %d approved; new posts will be stored\n", *id)
		return nil
	case "reject":
		if err := needID(); err != nil {
			return err
		}
		if err := s.Reject(ctx, *id); err != nil {
			return err
		}
		fmt.Printf("channel %d rejected\n", *id)
		return nil
	case "withdraw":
		if err := needID(); err != nil {
			return err
		}
		n, err := s.Withdraw(ctx, *id)
		if err != nil {
			return err
		}
		fmt.Printf("channel %d withdrawn; %d post(s) deleted\n", *id, n)
		return nil
	}
	return fmt.Errorf("%s", usage)
}

func webhook(ctx context.Context, cfg config.Config, args []string) error {
	if err := config.Require("TELEGRAM_BOT_TOKEN", cfg.BotToken); err != nil {
		return err
	}
	tg := telegram.NewClient(cfg.BotToken)
	tg.BaseURL = cfg.TelegramAPI
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	switch args[0] {
	case "set":
		fs := flag.NewFlagSet("webhook set", flag.ContinueOnError)
		url := fs.String("url", "", "public HTTPS URL of /telegram/webhook")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *url == "" {
			return fmt.Errorf("-url is required")
		}
		if err := config.Require("TELEGRAM_WEBHOOK_SECRET", cfg.WebhookSecret); err != nil {
			return err
		}
		if err := tg.SetWebhook(ctx, *url, cfg.WebhookSecret); err != nil {
			return err
		}
		fmt.Println("webhook set to", *url)
		if err := tg.SetCommands(ctx, botCommands); err != nil {
			return err
		}
		fmt.Println("command menu set")
		return nil
	case "info":
		info, err := tg.GetWebhookInfo(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("url: %s\npending updates: %d\nallowed updates: %v\n", info.URL, info.PendingUpdateCount, info.AllowedUpdates)
		if info.LastErrorMessage != "" {
			fmt.Printf("last error: %s (%s)\n", info.LastErrorMessage, time.Unix(info.LastErrorDate, 0).Format(time.RFC3339))
		}
		return nil
	}
	return fmt.Errorf("%s", usage)
}

var botCommands = []telegram.BotCommand{
	{Command: "today", Description: "Matches from the past week"},
	{Command: "settings", Description: "Change goals, field, location, time"},
	{Command: "channels", Description: "Follow or unfollow channels"},
	{Command: "pause", Description: "Stop digests"},
	{Command: "resume", Description: "Restart digests"},
	{Command: "privacy", Description: "What is stored and why"},
	{Command: "delete", Description: "Delete all my data"},
	{Command: "help", Description: "All commands"},
}
