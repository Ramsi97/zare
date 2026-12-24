// Package store is the PostgreSQL data access layer.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ DB *pgxpool.Pool }

var ErrNotFound = errors.New("not found")

type Channel struct {
	ID          int64
	TelegramID  int64
	Title       string
	Username    string
	Status      string
	BotJoinedAt *time.Time
	PostCount   int64
}

// ChannelInfo is what Telegram tells us about a channel.
type ChannelInfo struct {
	TelegramID int64
	Title      string
	Username   string
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ChannelJoined records that the bot was added to a channel. A new channel
// starts as pending. A channel the bot had left returns to approved if its
// consent was never withdrawn, otherwise to pending. Rejected and withdrawn
// channels keep their status.
func (s *Store) ChannelJoined(ctx context.Context, c ChannelInfo, at time.Time) error {
	_, err := s.DB.Exec(ctx, `
		INSERT INTO channels (telegram_id, title, username, bot_joined_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (telegram_id) DO UPDATE SET
			title = EXCLUDED.title,
			username = EXCLUDED.username,
			bot_joined_at = EXCLUDED.bot_joined_at,
			updated_at = now(),
			status = CASE
				WHEN channels.status <> 'left' THEN channels.status
				WHEN EXISTS (SELECT 1 FROM channel_consents cc
				             WHERE cc.channel_id = channels.id AND cc.withdrawn_at IS NULL) THEN 'approved'
				ELSE 'pending'
			END`,
		c.TelegramID, c.Title, nullable(c.Username), at)
	return err
}

// ChannelLeft records that the bot was removed. Stored posts are kept; the
// owner can ask for deletion through Withdraw.
func (s *Store) ChannelLeft(ctx context.Context, telegramID int64) error {
	_, err := s.DB.Exec(ctx, `
		UPDATE channels SET status = 'left', updated_at = now()
		WHERE telegram_id = $1 AND status IN ('pending', 'approved')`, telegramID)
	return err
}

// RefreshChannelInfo keeps the title and username current; both can change.
func (s *Store) RefreshChannelInfo(ctx context.Context, c ChannelInfo) error {
	_, err := s.DB.Exec(ctx, `
		UPDATE channels SET title = $2, username = $3, updated_at = now()
		WHERE telegram_id = $1
		  AND (title IS DISTINCT FROM $2 OR username IS DISTINCT FROM $3)`,
		c.TelegramID, c.Title, nullable(c.Username))
	return err
}

type Post struct {
	ChannelTelegramID int64
	MessageID         int64
	Text              string
	PostedAt          time.Time
	EditedAt          *time.Time // nil for an original post
}

// postInsert selects the channel only when it is approved and the post was
// published after consent was given, so nothing is stored without consent.
const postInsert = `
	INSERT INTO posts (channel_id, message_id, text, posted_at, edited_at)
	SELECT c.id, $2, $3, $4, $5
	FROM channels c
	WHERE c.telegram_id = $1
	  AND c.status = 'approved'
	  AND $4 >= (SELECT min(cc.agreed_at) FROM channel_consents cc
	             WHERE cc.channel_id = c.id AND cc.withdrawn_at IS NULL)`

// SavePost stores a new channel post. Telegram may deliver the same update
// more than once; the (channel_id, message_id) key makes that a no-op.
// It reports whether a row was written.
func (s *Store) SavePost(ctx context.Context, p Post) (bool, error) {
	tag, err := s.DB.Exec(ctx, postInsert+` ON CONFLICT (channel_id, message_id) DO NOTHING`,
		p.ChannelTelegramID, p.MessageID, p.Text, p.PostedAt, p.EditedAt)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// SaveEdit applies an edited post. It inserts the post if the original was
// never seen, and ignores an edit older than the one already stored, since
// updates can arrive out of order. If the text changed, the post is queued
// for processing again, and posts that were marked as its duplicates are
// re-checked, since they may no longer match.
func (s *Store) SaveEdit(ctx context.Context, p Post) (bool, error) {
	if p.EditedAt == nil {
		return false, errors.New("SaveEdit: EditedAt is required")
	}
	var saved bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var (
			id       int64
			oldText  string
			editedAt *time.Time
		)
		err := tx.QueryRow(ctx, `
			SELECT p.id, p.text, p.edited_at
			FROM posts p JOIN channels c ON c.id = p.channel_id
			WHERE c.telegram_id = $1 AND p.message_id = $2 AND c.status = 'approved'
			FOR UPDATE OF p`, p.ChannelTelegramID, p.MessageID).Scan(&id, &oldText, &editedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			// Original never seen: insert. The upsert also covers the original
			// arriving at the same moment.
			tag, err := tx.Exec(ctx, postInsert+`
				ON CONFLICT (channel_id, message_id) DO UPDATE
				SET text = EXCLUDED.text, edited_at = EXCLUDED.edited_at
				WHERE posts.edited_at IS NULL OR posts.edited_at < EXCLUDED.edited_at`,
				p.ChannelTelegramID, p.MessageID, p.Text, p.PostedAt, p.EditedAt)
			saved = err == nil && tag.RowsAffected() == 1
			return err
		}
		if err != nil {
			return err
		}
		if editedAt != nil && !editedAt.Before(*p.EditedAt) {
			return nil // an older or repeated edit
		}
		saved = true
		if oldText == p.Text {
			_, err := tx.Exec(ctx, `UPDATE posts SET edited_at = $2 WHERE id = $1`, id, p.EditedAt)
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE posts SET text = $2, edited_at = $3`+resetProcessing+`
			WHERE id = $1`, id, p.Text, p.EditedAt); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE posts SET duplicate_of = NULL`+resetProcessing+` WHERE duplicate_of = $1`, id)
		return err
	})
	return saved, err
}

// resetProcessing is a SET-clause tail that queues a post for processing
// again. Bumping text_version stops a result computed from old text from
// being saved.
const resetProcessing = `,
	text_version = text_version + 1, processed_at = NULL,
	process_attempts = 0, process_error = NULL, next_attempt_at = now()`

func (s *Store) ListChannels(ctx context.Context) ([]Channel, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT c.id, c.telegram_id, c.title, coalesce(c.username, ''), c.status, c.bot_joined_at,
		       (SELECT count(*) FROM posts p WHERE p.channel_id = c.id)
		FROM channels c ORDER BY c.created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Channel, error) {
		var c Channel
		err := r.Scan(&c.ID, &c.TelegramID, &c.Title, &c.Username, &c.Status, &c.BotJoinedAt, &c.PostCount)
		return c, err
	})
}

type Consent struct {
	OwnerName       string
	OwnerTelegramID *int64
	Terms           string
	AIProvider      string
	PublicPages     bool
}

// Approve records the owner's written consent and starts storing posts.
func (s *Store) Approve(ctx context.Context, telegramID int64, c Consent) error {
	if c.OwnerName == "" || c.Terms == "" {
		return errors.New("owner name and terms are required")
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id int64
		var status string
		err := tx.QueryRow(ctx, `SELECT id, status FROM channels WHERE telegram_id = $1 FOR UPDATE`, telegramID).Scan(&id, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("channel %d: %w (add the bot to the channel first)", telegramID, ErrNotFound)
		}
		if err != nil {
			return err
		}
		if status == "approved" {
			return fmt.Errorf("channel %d is already approved", telegramID)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO channel_consents (channel_id, owner_name, owner_telegram_id, terms, ai_provider, public_pages)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			id, c.OwnerName, c.OwnerTelegramID, c.Terms, nullable(c.AIProvider), c.PublicPages); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE channels SET status = 'approved', updated_at = now() WHERE id = $1`, id)
		return err
	})
}

// Reject declines a channel. Nothing from it is stored.
func (s *Store) Reject(ctx context.Context, telegramID int64) error {
	tag, err := s.DB.Exec(ctx, `
		UPDATE channels SET status = 'rejected', updated_at = now()
		WHERE telegram_id = $1 AND status IN ('pending', 'left')`, telegramID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("channel %d: %w or not pending", telegramID, ErrNotFound)
	}
	return nil
}

// Withdraw ends consent and deletes every stored post from the channel.
func (s *Store) Withdraw(ctx context.Context, telegramID int64) (deleted int64, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			UPDATE channels SET status = 'withdrawn', updated_at = now()
			WHERE telegram_id = $1 RETURNING id`, telegramID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("channel %d: %w", telegramID, ErrNotFound)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE channel_consents SET withdrawn_at = now()
			WHERE channel_id = $1 AND withdrawn_at IS NULL`, id); err != nil {
			return err
		}
		// Copies of this channel's posts in other channels lose their
		// original; queue them to be processed on their own.
		if _, err := tx.Exec(ctx, `
			UPDATE posts SET duplicate_of = NULL`+resetProcessing+`
			WHERE channel_id <> $1
			  AND duplicate_of IN (SELECT p.id FROM posts p WHERE p.channel_id = $1)`, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM posts WHERE channel_id = $1`, id)
		deleted = tag.RowsAffected()
		return err
	})
	return deleted, err
}
