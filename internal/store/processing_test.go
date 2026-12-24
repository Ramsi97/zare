package store_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Ramsi97/zare/internal/classify"
	"github.com/Ramsi97/zare/internal/dedupe"
	"github.com/Ramsi97/zare/internal/processor"
	"github.com/Ramsi97/zare/internal/store"
)

const (
	chanA = int64(-1001)
	chanB = int64(-1002)
)

const jobText = `🚀 We are hiring! Backend Developer Intern at Kifiya, Addis Ababa.
Requirements: Go or Python, SQL, a final-year CS student or recent graduate.
Deadline: 30 December 2026. Apply via https://kifiya.example/jobs/123`

func approve(t *testing.T, s *store.Store, ids ...int64) {
	t.Helper()
	ctx := context.Background()
	for _, id := range ids {
		if err := s.ChannelJoined(ctx, store.ChannelInfo{TelegramID: id}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := s.Approve(ctx, id, store.Consent{OwnerName: "o", Terms: "t"}); err != nil {
			t.Fatal(err)
		}
	}
}

func save(t *testing.T, s *store.Store, ch, msg int64, text string, at time.Time) {
	t.Helper()
	if ok, err := s.SavePost(context.Background(), store.Post{ChannelTelegramID: ch, MessageID: msg, Text: text, PostedAt: at}); err != nil || !ok {
		t.Fatalf("save post: ok=%v err=%v", ok, err)
	}
}

// drain runs the real processor with the rules classifier until nothing is left.
func drain(t *testing.T, s *store.Store) {
	t.Helper()
	ctx := context.Background()
	p := &processor.Processor{Store: s, Primary: classify.Rules{}, Fallback: classify.Rules{},
		FallbackAfter: time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for range 10 {
		posts, err := s.ClaimPosts(ctx, 50, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if len(posts) == 0 {
			return
		}
		for _, post := range posts {
			if err := p.ProcessOne(ctx, post); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Fatal("processing did not finish")
}

type row struct {
	dupOf    *int64
	oppType  *string
	deadline *time.Time
	done     bool
}

func get(t *testing.T, s *store.Store, ch, msg int64) (int64, row) {
	t.Helper()
	var id int64
	var r row
	err := s.DB.QueryRow(context.Background(), `
		SELECT p.id, p.duplicate_of, o.type, o.deadline, p.processed_at IS NOT NULL
		FROM posts p JOIN channels c ON c.id = p.channel_id
		LEFT JOIN opportunities o ON o.post_id = p.id
		WHERE c.telegram_id = $1 AND p.message_id = $2`, ch, msg).Scan(&id, &r.dupOf, &r.oppType, &r.deadline, &r.done)
	if err != nil {
		t.Fatal(err)
	}
	return id, r
}

func TestProcessingPipeline(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	approve(t, s, chanA, chanB)
	at := time.Now().Add(time.Second)

	save(t, s, chanA, 1, jobText, at)
	save(t, s, chanB, 7, jobText+"\n\nJoin @channelB for daily jobs and internships", at.Add(time.Minute)) // near-duplicate
	save(t, s, chanB, 8, "We are HIRING! "+jobText, at.Add(2*time.Minute))                                 // exact after normalizing
	save(t, s, chanB, 9, "Fully funded Master's scholarship in Germany. Deadline: 15 January 2027", at.Add(3*time.Minute))
	drain(t, s)

	origID, orig := get(t, s, chanA, 1)
	if !orig.done || orig.dupOf != nil || orig.oppType == nil || *orig.oppType != classify.Internship ||
		orig.deadline == nil || orig.deadline.Format("2006-01-02") != "2026-12-30" {
		t.Fatalf("original: %+v", orig)
	}
	for _, msg := range []int64{7, 8} {
		_, d := get(t, s, chanB, msg)
		if !d.done || d.dupOf == nil || *d.dupOf != origID || d.oppType != nil {
			t.Fatalf("message %d should be a duplicate of %d: %+v", msg, origID, d)
		}
	}
	if _, sch := get(t, s, chanB, 9); sch.dupOf != nil || sch.oppType == nil || *sch.oppType != classify.Scholarship {
		t.Fatalf("scholarship: %+v", sch)
	}

	// Editing the original to a different job: it is reclassified, and its
	// former duplicates are re-checked and become originals themselves.
	edited := at.Add(time.Hour)
	changed := "Accountant position at Dashen Bank, Hawassa. Full-time. Deadline: 10 January 2027"
	if ok, err := s.SaveEdit(ctx, store.Post{ChannelTelegramID: chanA, MessageID: 1, Text: changed, PostedAt: at, EditedAt: &edited}); err != nil || !ok {
		t.Fatalf("edit: ok=%v err=%v", ok, err)
	}
	if _, r := get(t, s, chanA, 1); r.done {
		t.Fatal("edited post should be queued again")
	}
	drain(t, s)
	if _, r := get(t, s, chanA, 1); r.oppType == nil || *r.oppType != classify.Job {
		t.Fatalf("edited post: %+v", r)
	}
	id7, r7 := get(t, s, chanB, 7)
	_, r8 := get(t, s, chanB, 8)
	if r7.dupOf != nil || r7.oppType == nil || r8.dupOf == nil || *r8.dupOf != id7 {
		t.Fatalf("after edit: 7=%+v 8=%+v (8 should now repeat 7)", r7, r8)
	}

	// An edit that changes nothing in the text does not reprocess.
	later := edited.Add(time.Minute)
	if _, err := s.SaveEdit(ctx, store.Post{ChannelTelegramID: chanA, MessageID: 1, Text: changed, PostedAt: at, EditedAt: &later}); err != nil {
		t.Fatal(err)
	}
	if _, r := get(t, s, chanA, 1); !r.done {
		t.Fatal("same-text edit should not reprocess")
	}

	// Channel B withdraws: its posts go, and nothing else breaks.
	if _, err := s.Withdraw(ctx, chanB); err != nil {
		t.Fatal(err)
	}
	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Posts != 1 || st.Duplicates != 0 || st.ByType[classify.Job] != 1 {
		t.Fatalf("stats after withdraw: %+v", st)
	}
}

func TestWithdrawRequeuesCopiesInOtherChannels(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	approve(t, s, chanA, chanB)
	at := time.Now().Add(time.Second)
	save(t, s, chanA, 1, jobText, at)
	save(t, s, chanB, 2, jobText, at.Add(time.Minute))
	drain(t, s)
	if _, r := get(t, s, chanB, 2); r.dupOf == nil {
		t.Fatal("expected a duplicate")
	}
	if _, err := s.Withdraw(ctx, chanA); err != nil {
		t.Fatal(err)
	}
	if _, r := get(t, s, chanB, 2); r.done || r.dupOf != nil {
		t.Fatalf("copy should be queued as an original: %+v", r)
	}
	drain(t, s)
	if _, r := get(t, s, chanB, 2); r.oppType == nil || *r.oppType != classify.Internship {
		t.Fatalf("copy after reprocess: %+v", r)
	}
}

func TestClaimLeaseAndStaleResult(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	approve(t, s, chanA)
	at := time.Now().Add(time.Second)
	save(t, s, chanA, 1, jobText, at)

	first, err := s.ClaimPosts(ctx, 10, time.Minute)
	if err != nil || len(first) != 1 {
		t.Fatalf("claim: %v %v", first, err)
	}
	if again, _ := s.ClaimPosts(ctx, 10, time.Minute); len(again) != 0 {
		t.Fatal("leased post claimed twice")
	}

	// The post is edited while being processed; the old result must not be saved.
	edited := at.Add(time.Minute)
	if _, err := s.SaveEdit(ctx, store.Post{ChannelTelegramID: chanA, MessageID: 1, Text: "new text entirely", PostedAt: at, EditedAt: &edited}); err != nil {
		t.Fatal(err)
	}
	fp := dedupe.Compute(first[0].Text)
	if ok, err := s.SaveResult(ctx, first[0], fp, classify.Result{Type: classify.Job, Confidence: 0.5, Classifier: "rules"}); err != nil || ok {
		t.Fatalf("stale result saved: ok=%v err=%v", ok, err)
	}
	if again, _ := s.ClaimPosts(ctx, 10, time.Minute); len(again) != 1 || again[0].Text != "new text entirely" {
		t.Fatalf("edited post should be claimable with new text: %+v", again)
	}
}

func TestReviewSampleAndReprocess(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	approve(t, s, chanA, chanB)
	at := time.Now().Add(time.Second)
	save(t, s, chanA, 1, jobText, at)
	save(t, s, chanB, 2, jobText, at.Add(time.Minute))
	drain(t, s)

	rows, err := s.ReviewSample(ctx, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("review: %d rows, err %v", len(rows), err)
	}
	for _, r := range rows {
		if r.Type != classify.Internship {
			t.Fatalf("duplicate should show the original's result: %+v", r)
		}
	}
	// Both classified by rules, so a default reprocess queues the original;
	// -all queues everything.
	if n, err := s.Reprocess(ctx, false); err != nil || n != 1 {
		t.Fatalf("reprocess fallback: n=%d err=%v", n, err)
	}
	if n, err := s.Reprocess(ctx, true); err != nil || n != 2 {
		t.Fatalf("reprocess all: n=%d err=%v", n, err)
	}
}
