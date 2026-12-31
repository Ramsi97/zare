package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Ramsi97/zare/internal/match"
)

// EnsureUser returns the user for a Telegram account, creating it at the
// consent step. Unlike GetOrCreateUser it leaves a "blocked the bot" mark
// alone: signing in on the website does not unblock the bot.
func (s *Store) EnsureUser(ctx context.Context, telegramID int64) (User, error) {
	return scanUser(s.DB.QueryRow(ctx, `
		INSERT INTO users (telegram_id) VALUES ($1)
		ON CONFLICT (telegram_id) DO UPDATE SET telegram_id = EXCLUDED.telegram_id
		RETURNING `+userCols, telegramID))
}

func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(s.DB.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CreateSession stores a new sign-in and returns the token for the cookie.
// Expired sessions are removed at the same time.
func (s *Store) CreateSession(ctx context.Context, userID int64, ttl time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	if _, err := s.DB.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return "", err
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, now() + $3::interval)`,
		hashToken(token), userID, fmt.Sprintf("%d seconds", int(ttl.Seconds()))); err != nil {
		return "", err
	}
	return token, nil
}

// SessionUser returns the signed-in user for a cookie token, or ErrNotFound.
func (s *Store) SessionUser(ctx context.Context, token string) (User, error) {
	u, err := scanUser(s.DB.QueryRow(ctx, `
		SELECT u.id, u.telegram_id, u.language, u.digest_hour, u.timezone, u.step, u.consent_at, u.paused, u.blocked_at, u.last_digest_on
		FROM sessions se JOIN users u ON u.id = se.user_id
		WHERE se.token_hash = $1 AND se.expires_at > now()`, hashToken(token)))
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	return s.exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashToken(token))
}

// Profile is what the website's profile form saves in one go.
type Profile struct {
	Types      []string
	Field      string
	Location   string
	DigestHour int
}

// SaveProfile saves goals and digest time together and finishes sign-up,
// so a student who started in the bot can finish on the website.
func (s *Store) SaveProfile(ctx context.Context, userID int64, p Profile) error {
	if p.DigestHour < 0 || p.DigestHour > 23 {
		return fmt.Errorf("digest hour %d out of range", p.DigestHour)
	}
	if p.Types == nil {
		p.Types = []string{}
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE interests SET types = $2, field = $3, location = $4
			WHERE id = (SELECT id FROM interests WHERE user_id = $1 ORDER BY id LIMIT 1)`,
			userID, p.Types, p.Field, p.Location)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO interests (user_id, types, field, location) VALUES ($1, $2, $3, $4)`,
				userID, p.Types, p.Field, p.Location); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE users SET digest_hour = $2, step = 'done', updated_at = now() WHERE id = $1`,
			userID, p.DigestHour)
		return err
	})
}

// ChannelRec is an approved channel with how many recent opportunities in
// it match the user's goals.
type ChannelRec struct {
	ChannelChoice
	Matches int
}

// RecommendWindow is the period over which channels are scored.
const RecommendWindow = 30 * 24 * time.Hour

// RecommendChannels ranks approved channels by how many of their
// opportunities since `since` match the user's goals. Used by both the bot
// and the website, so they always agree.
func (s *Store) RecommendChannels(ctx context.Context, userID int64, since time.Time) ([]ChannelRec, error) {
	chans, err := s.ApprovedChannels(ctx, userID)
	if err != nil {
		return nil, err
	}
	ins, err := s.Interests(ctx, userID)
	if err != nil {
		return nil, err
	}
	opps, err := s.RecentOpportunities(ctx, since)
	if err != nil {
		return nil, err
	}
	counts := map[int64]int{}
	for _, o := range opps {
		if match.MatchesAny(ins, o) {
			counts[o.ChannelID]++
		}
	}
	recs := make([]ChannelRec, len(chans))
	for i, c := range chans {
		recs[i] = ChannelRec{c, counts[c.ID]}
	}
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].Matches > recs[j].Matches })
	return recs, nil
}
