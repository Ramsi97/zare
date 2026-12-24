package store_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ramsi97/zare/internal/db"
	"github.com/Ramsi97/zare/internal/store"
)

// newStore connects to ZARE_TEST_DATABASE_URL inside a throwaway schema, so
// the test never touches existing tables. It skips when the variable is unset.
func newStore(t *testing.T) *store.Store {
	t.Helper()
	url := os.Getenv("ZARE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ZARE_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	schema := fmt.Sprintf("test_%d", time.Now().UnixNano())

	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") //nolint:errcheck
		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if again, err := db.Migrate(ctx, pool); err != nil || len(again) != 0 {
		t.Fatalf("second migrate: applied=%v err=%v, want none", again, err)
	}
	return &store.Store{DB: pool}
}

const chanID = int64(-1001234567890)

func post(msgID int64, text string, at time.Time) store.Post {
	return store.Post{ChannelTelegramID: chanID, MessageID: msgID, Text: text, PostedAt: at}
}

func count(t *testing.T, s *store.Store) int64 {
	t.Helper()
	var n int64
	if err := s.DB.QueryRow(context.Background(), "SELECT count(*) FROM posts").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func status(t *testing.T, s *store.Store) string {
	t.Helper()
	var st string
	if err := s.DB.QueryRow(context.Background(), "SELECT status FROM channels WHERE telegram_id = $1", chanID).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestConsentLifecycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	info := store.ChannelInfo{TelegramID: chanID, Title: "Jobs ET", Username: "jobs_et"}

	// Unknown channel: nothing stored.
	if saved, err := s.SavePost(ctx, post(1, "x", time.Now())); err != nil || saved {
		t.Fatalf("unknown channel: saved=%v err=%v", saved, err)
	}

	// Pending channel: nothing stored.
	if err := s.ChannelJoined(ctx, info, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := status(t, s); got != "pending" {
		t.Fatalf("status = %q, want pending", got)
	}
	if saved, _ := s.SavePost(ctx, post(1, "x", time.Now())); saved {
		t.Fatal("pending channel post was stored")
	}

	if err := s.Approve(ctx, chanID, store.Consent{OwnerName: "Owner", Terms: "Signed form #1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(ctx, chanID, store.Consent{OwnerName: "Owner", Terms: "again"}); err == nil {
		t.Fatal("approving twice should fail")
	}

	// A post published before consent is not stored, even if it arrives now.
	if saved, _ := s.SavePost(ctx, post(2, "old", time.Now().Add(-time.Hour))); saved {
		t.Fatal("post from before consent was stored")
	}

	// New post is stored once, even when delivered twice.
	now := time.Now().Add(time.Second)
	if saved, err := s.SavePost(ctx, post(3, "Backend intern", now)); err != nil || !saved {
		t.Fatalf("approved post: saved=%v err=%v", saved, err)
	}
	if saved, _ := s.SavePost(ctx, post(3, "Backend intern", now)); saved {
		t.Fatal("duplicate delivery stored twice")
	}
	if n := count(t, s); n != 1 {
		t.Fatalf("posts = %d, want 1", n)
	}

	// Bot removed then re-added: consent still stands, so approved again.
	if err := s.ChannelLeft(ctx, chanID); err != nil {
		t.Fatal(err)
	}
	if got := status(t, s); got != "left" {
		t.Fatalf("status = %q, want left", got)
	}
	if err := s.ChannelJoined(ctx, info, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := status(t, s); got != "approved" {
		t.Fatalf("status after rejoin = %q, want approved", got)
	}

	// Withdraw deletes everything and stops storage.
	n, err := s.Withdraw(ctx, chanID)
	if err != nil || n != 1 {
		t.Fatalf("withdraw: deleted=%d err=%v", n, err)
	}
	if saved, _ := s.SavePost(ctx, post(4, "y", time.Now().Add(time.Second))); saved {
		t.Fatal("post stored after withdrawal")
	}
	if err := s.ChannelJoined(ctx, info, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := status(t, s); got != "withdrawn" {
		t.Fatalf("rejoin after withdrawal: status = %q, want withdrawn", got)
	}
}

func TestEdits(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.ChannelJoined(ctx, store.ChannelInfo{TelegramID: chanID}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(ctx, chanID, store.Consent{OwnerName: "o", Terms: "t"}); err != nil {
		t.Fatal(err)
	}
	posted := time.Now().Add(time.Second).Truncate(time.Second)
	at := func(d time.Duration) *time.Time { x := posted.Add(d); return &x }
	text := func() string {
		var s2 string
		if err := s.DB.QueryRow(ctx, "SELECT text FROM posts WHERE message_id = 1").Scan(&s2); err != nil {
			t.Fatal(err)
		}
		return s2
	}

	// Edit arriving before the original inserts the post.
	e2 := post(1, "v2", posted)
	e2.EditedAt = at(2 * time.Minute)
	if saved, err := s.SaveEdit(ctx, e2); err != nil || !saved {
		t.Fatalf("edit-first: saved=%v err=%v", saved, err)
	}
	// The late original does not overwrite it.
	if saved, _ := s.SavePost(ctx, post(1, "v1", posted)); saved {
		t.Fatal("late original overwrote edit")
	}
	// An older edit arriving late is ignored.
	e1 := post(1, "v1.5", posted)
	e1.EditedAt = at(time.Minute)
	if saved, _ := s.SaveEdit(ctx, e1); saved {
		t.Fatal("older edit applied")
	}
	// A newer edit applies.
	e3 := post(1, "v3", posted)
	e3.EditedAt = at(3 * time.Minute)
	if saved, _ := s.SaveEdit(ctx, e3); !saved {
		t.Fatal("newer edit not applied")
	}
	if got := text(); got != "v3" {
		t.Fatalf("text = %q, want v3", got)
	}
}
