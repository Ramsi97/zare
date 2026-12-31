package digest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	_ "time/tzdata" // the container image has no system timezone files

	"github.com/Ramsi97/zare/internal/match"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
)

// Store is the subset of store.Store the digest needs.
type Store interface {
	DueUsers(ctx context.Context, now time.Time) ([]store.DueUser, error)
	Interests(ctx context.Context, userID int64) ([]match.Interest, error)
	NewCandidates(ctx context.Context, userID int64, since, today time.Time) ([]match.Opportunity, error)
	RecentCandidates(ctx context.Context, userID int64, since, today time.Time) ([]match.Opportunity, error)
	ClosingOn(ctx context.Context, userID int64, day time.Time) ([]match.Opportunity, error)
	RecordDigest(ctx context.Context, userID int64, localDate time.Time, oppIDs []int64, send func() error) error
	MarkBlocked(ctx context.Context, userID int64) error
}

type Sender interface {
	SendMessage(ctx context.Context, chatID int64, text string, kb *telegram.InlineKeyboard) error
}

// Window is how far back a digest looks for opportunities. A new user's
// first digest therefore includes the past week's open matches.
const Window = 7 * 24 * time.Hour

type Service struct {
	Store Store
	TG    Sender
	Log   *slog.Logger
	// Pause between messages, to stay well under Telegram's sending limits.
	Spacing time.Duration
}

// Build returns the digest text for one user and the IDs of the
// opportunities it shows. Text is empty when there is nothing to say.
func (s *Service) Build(ctx context.Context, userID int64, localDate, now time.Time) (string, []int64, error) {
	ins, err := s.Store.Interests(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	cands, err := s.Store.NewCandidates(ctx, userID, now.Add(-Window), localDate)
	if err != nil {
		return "", nil, err
	}
	items := filter(ins, cands)
	Sort(items)
	more := 0
	if len(items) > MaxItems {
		more = len(items) - MaxItems
		items = items[:MaxItems]
	}
	closing, err := s.Store.ClosingOn(ctx, userID, localDate.AddDate(0, 0, 1))
	if err != nil {
		return "", nil, err
	}
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	return Format(items, more, closing, localDate), ids, nil
}

// Today is the /today view: open matches from the past week, including ones
// already sent. Nothing is recorded.
func (s *Service) Today(ctx context.Context, userID int64, localDate, now time.Time) (string, error) {
	items, more, err := s.TodayItems(ctx, userID, localDate, now)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "No open matches from the past week yet. New posts from your channels are checked all day, and your digest arrives at your chosen time.", nil
	}
	text := strings.Replace(Format(items, 0, nil, localDate), "<b>Zare for you:", "<b>Your open matches this week:", 1)
	if more > 0 {
		text += fmt.Sprintf("\n\n(%d more not shown.)", more)
	}
	return text, nil
}

// TodayItems returns the open matches from the past week, sorted, at most
// MaxItems, and how many more there are. The bot's /today and the
// website's Today page both use it.
func (s *Service) TodayItems(ctx context.Context, userID int64, localDate, now time.Time) ([]match.Opportunity, int, error) {
	ins, err := s.Store.Interests(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	cands, err := s.Store.RecentCandidates(ctx, userID, now.Add(-Window), localDate)
	if err != nil {
		return nil, 0, err
	}
	items := filter(ins, cands)
	Sort(items)
	more := 0
	if len(items) > MaxItems {
		more = len(items) - MaxItems
		items = items[:MaxItems]
	}
	return items, more, nil
}

func filter(ins []match.Interest, cands []match.Opportunity) []match.Opportunity {
	var out []match.Opportunity
	for _, c := range cands {
		if match.MatchesAny(ins, c) {
			out = append(out, c)
		}
	}
	return out
}

// RunOnce sends every digest that is due now. It returns how many messages
// were sent.
func (s *Service) RunOnce(ctx context.Context, now time.Time) (int, error) {
	due, err := s.Store.DueUsers(ctx, now)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, u := range due {
		if ctx.Err() != nil {
			break
		}
		text, ids, err := s.Build(ctx, u.ID, u.LocalDate, now)
		if err != nil {
			s.Log.Error("build digest", "user", u.ID, "err", err)
			continue
		}
		var send func() error
		if text != "" {
			send = func() error { return s.TG.SendMessage(ctx, u.TelegramID, text, nil) }
		}
		err = s.Store.RecordDigest(ctx, u.ID, u.LocalDate, ids, send)
		switch {
		case err == nil:
			if text != "" {
				sent++
				s.Log.Info("digest sent", "user", u.ID, "items", len(ids))
				if s.Spacing > 0 {
					time.Sleep(s.Spacing)
				}
			}
		case telegram.IsBlocked(err):
			s.Log.Info("user blocked the bot; stopping digests", "user", u.ID)
			if err := s.Store.MarkBlocked(ctx, u.ID); err != nil {
				s.Log.Error("mark blocked", "user", u.ID, "err", err)
			}
		default:
			var apiErr *telegram.APIError
			if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
				s.Log.Warn("telegram rate limit; stopping this run", "retry_after", apiErr.RetryAfter)
				return sent, nil // the rest are retried on the next run
			}
			s.Log.Error("send digest", "user", u.ID, "err", err)
		}
	}
	return sent, nil
}

// Run checks for due digests every interval until ctx is cancelled.
func (s *Service) Run(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := s.RunOnce(ctx, time.Now()); err != nil && ctx.Err() == nil {
			s.Log.Error("digest run", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// LocalDate returns today's date in tz (Addis Ababa if tz is unknown).
func LocalDate(now time.Time, tz string) time.Time {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("EAT", 3*60*60)
	}
	l := now.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}
