// Package worker turns queued Telegram updates into stored channels and posts.
package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ramsi97/zare/internal/queue"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
)

// Store is the subset of store.Store the worker needs.
type Store interface {
	ChannelJoined(ctx context.Context, c store.ChannelInfo, at time.Time) error
	ChannelLeft(ctx context.Context, telegramID int64) error
	RefreshChannelInfo(ctx context.Context, c store.ChannelInfo) error
	SavePost(ctx context.Context, p store.Post) (bool, error)
	SaveEdit(ctx context.Context, p store.Post) (bool, error)
}

// BotHandler handles private messages and button presses.
type BotHandler interface {
	Handle(ctx context.Context, u telegram.Update) error
}

type Worker struct {
	Store Store
	Bot   BotHandler // nil: private messages are ignored (no bot token configured)
	Log   *slog.Logger
}

// Handle is a queue.Handler.
func (w *Worker) Handle(ctx context.Context, m queue.Message) error {
	var u telegram.Update
	if err := json.Unmarshal(m.Payload, &u); err != nil {
		return fmt.Errorf("%w: decode update: %v", queue.ErrPermanent, err)
	}
	switch {
	case u.ChannelPost != nil:
		return w.post(ctx, u.ChannelPost, false)
	case u.EditedChannelPost != nil:
		return w.post(ctx, u.EditedChannelPost, true)
	case u.MyChatMember != nil:
		return w.membership(ctx, u.MyChatMember)
	case u.Message != nil || u.CallbackQuery != nil:
		if w.Bot == nil {
			return nil
		}
		// Not retried: a student can simply press again, and a retry could
		// repeat a message they already saw.
		if err := w.Bot.Handle(ctx, u); err != nil {
			return fmt.Errorf("%w: bot: %v", queue.ErrPermanent, err)
		}
		return nil
	}
	return nil // an update type we do not use
}

func info(c telegram.Chat) store.ChannelInfo {
	return store.ChannelInfo{TelegramID: c.ID, Title: c.Title, Username: c.Username}
}

func (w *Worker) post(ctx context.Context, msg *telegram.Message, edited bool) error {
	if msg.Chat.Type != "channel" {
		return nil
	}
	body := msg.Body()
	if body == "" {
		return nil // media without a caption carries nothing to match on
	}
	if err := w.Store.RefreshChannelInfo(ctx, info(msg.Chat)); err != nil {
		return fmt.Errorf("refresh channel: %w", err)
	}
	p := store.Post{
		ChannelTelegramID: msg.Chat.ID,
		MessageID:         msg.MessageID,
		Text:              body,
		PostedAt:          msg.PostedAt(),
	}
	var (
		saved bool
		err   error
	)
	if edited {
		at := msg.EditedAt()
		p.EditedAt = &at
		saved, err = w.Store.SaveEdit(ctx, p)
	} else {
		saved, err = w.Store.SavePost(ctx, p)
	}
	if err != nil {
		return fmt.Errorf("save post: %w", err)
	}
	w.Log.Debug("post", "channel", msg.Chat.ID, "message", msg.MessageID, "edited", edited, "saved", saved)
	return nil
}

func (w *Worker) membership(ctx context.Context, m *telegram.ChatMemberUpdated) error {
	if m.Chat.Type != "channel" {
		return nil
	}
	was, is := m.OldChatMember.IsPresent(), m.NewChatMember.IsPresent()
	switch {
	case is && !was:
		w.Log.Info("bot added to channel", "channel", m.Chat.ID, "title", m.Chat.Title, "by", m.From.ID)
		return w.Store.ChannelJoined(ctx, info(m.Chat), time.Unix(m.Date, 0).UTC())
	case was && !is:
		w.Log.Info("bot removed from channel", "channel", m.Chat.ID, "title", m.Chat.Title)
		return w.Store.ChannelLeft(ctx, m.Chat.ID)
	}
	return nil // a rights change; nothing to record
}
