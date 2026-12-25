package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Ramsi97/zare/internal/match"
	"github.com/Ramsi97/zare/internal/telegram"
)

// Onboarding steps, in order.
const (
	StepConsent  = "consent"
	StepTypes    = "types"
	StepField    = "field"
	StepLocation = "location"
	StepTime     = "time"
	StepChannels = "channels"
	StepDone     = "done"
)

type User struct {
	ID           int64
	TelegramID   int64
	Language     string
	DigestHour   int
	Timezone     string
	Step         string
	ConsentAt    *time.Time
	Paused       bool
	BlockedAt    *time.Time
	LastDigestOn *time.Time
}

const userCols = `id, telegram_id, language, digest_hour, timezone, step, consent_at, paused, blocked_at, last_digest_on`

func scanUser(r pgx.Row) (User, error) {
	var u User
	err := r.Scan(&u.ID, &u.TelegramID, &u.Language, &u.DigestHour, &u.Timezone, &u.Step,
		&u.ConsentAt, &u.Paused, &u.BlockedAt, &u.LastDigestOn)
	return u, err
}

// GetOrCreateUser returns the user for a Telegram account, creating it at
// the consent step. Writing to the bot again also clears a "blocked" mark.
func (s *Store) GetOrCreateUser(ctx context.Context, telegramID int64) (User, error) {
	return scanUser(s.DB.QueryRow(ctx, `
		INSERT INTO users (telegram_id) VALUES ($1)
		ON CONFLICT (telegram_id) DO UPDATE SET blocked_at = NULL
		RETURNING `+userCols, telegramID))
}

// GetUser returns ErrNotFound if the Telegram account has no user.
func (s *Store) GetUser(ctx context.Context, telegramID int64) (User, error) {
	u, err := scanUser(s.DB.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE telegram_id = $1`, telegramID))
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (s *Store) exec(ctx context.Context, q string, args ...any) error {
	_, err := s.DB.Exec(ctx, q, args...)
	return err
}

func (s *Store) SetConsent(ctx context.Context, userID int64) error {
	return s.exec(ctx, `UPDATE users SET consent_at = now(), updated_at = now() WHERE id = $1`, userID)
}

func (s *Store) SetStep(ctx context.Context, userID int64, step string) error {
	return s.exec(ctx, `UPDATE users SET step = $2, updated_at = now() WHERE id = $1`, userID, step)
}

func (s *Store) SetDigestHour(ctx context.Context, userID int64, hour int) error {
	if hour < 0 || hour > 23 {
		return fmt.Errorf("digest hour %d out of range", hour)
	}
	return s.exec(ctx, `UPDATE users SET digest_hour = $2, updated_at = now() WHERE id = $1`, userID, hour)
}

func (s *Store) SetPaused(ctx context.Context, userID int64, paused bool) error {
	return s.exec(ctx, `UPDATE users SET paused = $2, updated_at = now() WHERE id = $1`, userID, paused)
}

// MarkBlocked stops digests to a user who blocked the bot.
func (s *Store) MarkBlocked(ctx context.Context, userID int64) error {
	return s.exec(ctx, `UPDATE users SET blocked_at = now() WHERE id = $1`, userID)
}

// DeleteUser removes a user and, through cascades, their interests,
// subscriptions and delivery history.
func (s *Store) DeleteUser(ctx context.Context, telegramID int64) (bool, error) {
	tag, err := s.DB.Exec(ctx, `DELETE FROM users WHERE telegram_id = $1`, telegramID)
	return tag.RowsAffected() == 1, err
}

// Interest is a stored goal.
type Interest struct {
	ID       int64
	UserID   int64
	Types    []string
	Field    string
	Location string
}

func (i Interest) Match() match.Interest {
	return match.Interest{Types: i.Types, Field: i.Field, Location: i.Location}
}

// MainInterest returns the user's first goal, creating an empty one if needed.
func (s *Store) MainInterest(ctx context.Context, userID int64) (Interest, error) {
	in := Interest{UserID: userID}
	err := s.DB.QueryRow(ctx, `SELECT id, types, field, location FROM interests WHERE user_id = $1 ORDER BY id LIMIT 1`,
		userID).Scan(&in.ID, &in.Types, &in.Field, &in.Location)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.DB.QueryRow(ctx, `INSERT INTO interests (user_id) VALUES ($1) RETURNING id, types, field, location`,
			userID).Scan(&in.ID, &in.Types, &in.Field, &in.Location)
	}
	return in, err
}

func (s *Store) SaveInterest(ctx context.Context, in Interest) error {
	if in.Types == nil {
		in.Types = []string{}
	}
	return s.exec(ctx, `UPDATE interests SET types = $2, field = $3, location = $4 WHERE id = $1`,
		in.ID, in.Types, in.Field, in.Location)
}

func (s *Store) Interests(ctx context.Context, userID int64) ([]match.Interest, error) {
	rows, err := s.DB.Query(ctx, `SELECT types, field, location FROM interests WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (match.Interest, error) {
		var in match.Interest
		err := r.Scan(&in.Types, &in.Field, &in.Location)
		return in, err
	})
}

// ChannelChoice is an approved channel as offered to a user.
type ChannelChoice struct {
	ID       int64
	Title    string
	Username string
	Followed bool
}

func (s *Store) ApprovedChannels(ctx context.Context, userID int64) ([]ChannelChoice, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT c.id, c.title, coalesce(c.username, ''),
		       EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = $1 AND s.channel_id = c.id)
		FROM channels c WHERE c.status = 'approved' ORDER BY c.title, c.id`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChannelChoice, error) {
		var c ChannelChoice
		err := r.Scan(&c.ID, &c.Title, &c.Username, &c.Followed)
		return c, err
	})
}

// Follow subscribes a user to an approved channel. It is a no-op if the
// channel is not approved.
func (s *Store) Follow(ctx context.Context, userID, channelID int64) error {
	return s.exec(ctx, `
		INSERT INTO subscriptions (user_id, channel_id)
		SELECT $1, id FROM channels WHERE id = $2 AND status = 'approved'
		ON CONFLICT DO NOTHING`, userID, channelID)
}

func (s *Store) Unfollow(ctx context.Context, userID, channelID int64) error {
	return s.exec(ctx, `DELETE FROM subscriptions WHERE user_id = $1 AND channel_id = $2`, userID, channelID)
}

// candidateSelect lists opportunities with a link to a post in a channel
// the user follows. A post repeated in several channels appears once; the
// link points to the earliest copy in a followed channel, so it opens in a
// channel the user already reads.
const candidateSelect = `
	SELECT DISTINCT ON (o.id)
	       o.id, o.type, o.title, coalesce(o.organization, ''), coalesce(o.location, ''), o.deadline,
	       p0.text, lc.telegram_id, coalesce(lc.username, ''), lp.message_id, lc.id
	FROM opportunities o
	JOIN posts p0 ON p0.id = o.post_id
	JOIN posts lp ON lp.id = p0.id OR lp.duplicate_of = p0.id
	JOIN channels lc ON lc.id = lp.channel_id AND lc.status = 'approved'
	JOIN subscriptions s ON s.channel_id = lc.id AND s.user_id = $1
	WHERE o.type <> 'other'`

func scanCandidates(rows pgx.Rows) ([]match.Opportunity, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (match.Opportunity, error) {
		var (
			o          match.Opportunity
			chTG, msg  int64
			chUsername string
		)
		err := r.Scan(&o.ID, &o.Type, &o.Title, &o.Organization, &o.Location, &o.Deadline,
			&o.Text, &chTG, &chUsername, &msg, &o.ChannelID)
		o.Link = telegram.PostLink(chTG, chUsername, msg)
		return o, err
	})
}

// NewCandidates returns opportunities from followed channels, first posted
// since `since`, still open on `today`, and never sent to the user.
// Matching against interests is done by the caller.
func (s *Store) NewCandidates(ctx context.Context, userID int64, since, today time.Time) ([]match.Opportunity, error) {
	rows, err := s.DB.Query(ctx, candidateSelect+`
		  AND p0.posted_at >= $2
		  AND (o.deadline IS NULL OR o.deadline >= $3)
		  AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.user_id = $1 AND d.opportunity_id = o.id)
		ORDER BY o.id, lp.posted_at, lp.id`, userID, since, today)
	if err != nil {
		return nil, err
	}
	return scanCandidates(rows)
}

// RecentCandidates is like NewCandidates but includes ones already sent,
// for /today.
func (s *Store) RecentCandidates(ctx context.Context, userID int64, since, today time.Time) ([]match.Opportunity, error) {
	rows, err := s.DB.Query(ctx, candidateSelect+`
		  AND p0.posted_at >= $2
		  AND (o.deadline IS NULL OR o.deadline >= $3)
		ORDER BY o.id, lp.posted_at, lp.id`, userID, since, today)
	if err != nil {
		return nil, err
	}
	return scanCandidates(rows)
}

// ClosingOn returns opportunities already sent to the user whose deadline is day.
func (s *Store) ClosingOn(ctx context.Context, userID int64, day time.Time) ([]match.Opportunity, error) {
	rows, err := s.DB.Query(ctx, candidateSelect+`
		  AND o.deadline = $2
		  AND EXISTS (SELECT 1 FROM deliveries d WHERE d.user_id = $1 AND d.opportunity_id = o.id)
		ORDER BY o.id, lp.posted_at, lp.id`, userID, day)
	if err != nil {
		return nil, err
	}
	return scanCandidates(rows)
}

// RecentOpportunities returns opportunities first posted since `since` in
// approved channels, with ChannelID set to the original post's channel and
// to every channel that repeated it. Used to recommend channels.
func (s *Store) RecentOpportunities(ctx context.Context, since time.Time) ([]match.Opportunity, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT o.id, o.type, o.title, coalesce(o.organization, ''), coalesce(o.location, ''), o.deadline,
		       p0.text, lp.channel_id
		FROM opportunities o
		JOIN posts p0 ON p0.id = o.post_id
		JOIN posts lp ON lp.id = p0.id OR lp.duplicate_of = p0.id
		JOIN channels c ON c.id = lp.channel_id AND c.status = 'approved'
		WHERE o.type <> 'other' AND p0.posted_at >= $1`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (match.Opportunity, error) {
		var o match.Opportunity
		err := r.Scan(&o.ID, &o.Type, &o.Title, &o.Organization, &o.Location, &o.Deadline, &o.Text, &o.ChannelID)
		return o, err
	})
}

// DueUser is a user whose digest time has come today.
type DueUser struct {
	User
	LocalDate time.Time // today in the user's timezone
}

// DueUsers returns users who finished onboarding, are not paused or
// blocked, whose local hour has reached their digest hour, and who have
// not had today's digest run yet.
func (s *Store) DueUsers(ctx context.Context, now time.Time) ([]DueUser, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT u.id, u.telegram_id, u.language, u.digest_hour, u.timezone, u.step,
		       u.consent_at, u.paused, u.blocked_at, u.last_digest_on, ($1::timestamptz AT TIME ZONE u.timezone)::date
		FROM users u
		WHERE u.step = 'done' AND NOT u.paused AND u.blocked_at IS NULL
		  AND extract(hour FROM $1::timestamptz AT TIME ZONE u.timezone) >= u.digest_hour
		  AND (u.last_digest_on IS NULL OR u.last_digest_on < ($1::timestamptz AT TIME ZONE u.timezone)::date)
		ORDER BY u.id`, now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (DueUser, error) {
		var d DueUser
		err := r.Scan(&d.ID, &d.TelegramID, &d.Language, &d.DigestHour, &d.Timezone, &d.Step,
			&d.ConsentAt, &d.Paused, &d.BlockedAt, &d.LastDigestOn, &d.LocalDate)
		return d, err
	})
}

// RecordDigest marks today's digest as done for the user and records each
// opportunity as delivered. send runs inside the transaction: if it fails,
// nothing is recorded and the digest is retried on the next run.
func (s *Store) RecordDigest(ctx context.Context, userID int64, localDate time.Time, oppIDs []int64, send func() error) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Lock the user row so two schedulers cannot send the same digest.
		tag, err := tx.Exec(ctx, `
			UPDATE users SET last_digest_on = $2
			WHERE id = $1 AND (last_digest_on IS NULL OR last_digest_on < $2)`, userID, localDate)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // already done by another run
		}
		if len(oppIDs) > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO deliveries (user_id, opportunity_id, digest_date)
				SELECT $1, unnest($2::bigint[]), $3
				ON CONFLICT DO NOTHING`, userID, oppIDs, localDate); err != nil {
				return err
			}
		}
		if send != nil {
			return send()
		}
		return nil
	})
}
