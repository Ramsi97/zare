package processor

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Ramsi97/zare/internal/classify"
	"github.com/Ramsi97/zare/internal/dedupe"
	"github.com/Ramsi97/zare/internal/store"
)

type fakeStore struct {
	original int64
	found    bool
	dups     []int64
	results  []classify.Result
	failures []time.Time
}

func (f *fakeStore) ClaimPosts(context.Context, int, time.Duration) ([]store.PendingPost, error) {
	return nil, nil
}
func (f *fakeStore) FindOriginal(context.Context, store.PendingPost, dedupe.Fingerprint) (int64, bool, error) {
	return f.original, f.found, nil
}
func (f *fakeStore) SaveDuplicate(_ context.Context, p store.PendingPost, _ dedupe.Fingerprint, _ int64) (bool, error) {
	f.dups = append(f.dups, p.ID)
	return true, nil
}
func (f *fakeStore) SaveResult(_ context.Context, _ store.PendingPost, _ dedupe.Fingerprint, r classify.Result) (bool, error) {
	f.results = append(f.results, r)
	return true, nil
}
func (f *fakeStore) RecordFailure(_ context.Context, _ store.PendingPost, _ string, next time.Time) error {
	f.failures = append(f.failures, next)
	return nil
}

type fakeClassifier struct {
	err   error
	calls int
}

func (f *fakeClassifier) Classify(context.Context, classify.Input) (classify.Result, error) {
	f.calls++
	if f.err != nil {
		return classify.Result{}, f.err
	}
	return classify.Result{Type: classify.Job, Classifier: "groq:test"}, nil
}

var now = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func newProc(s *fakeStore, primary classify.Classifier) *Processor {
	return &Processor{
		Store: s, Primary: primary, Fallback: classify.Rules{}, FallbackAfter: 3 * time.Hour,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), now: func() time.Time { return now },
	}
}

func post(receivedAgo time.Duration) store.PendingPost {
	return store.PendingPost{ID: 1, Text: "Internship at X. Deadline: 30 Dec 2026", PostedAt: now, ReceivedAt: now.Add(-receivedAgo)}
}

func TestDuplicateSkipsClassifier(t *testing.T) {
	s, c := &fakeStore{original: 9, found: true}, &fakeClassifier{}
	if err := newProc(s, c).ProcessOne(context.Background(), post(0)); err != nil {
		t.Fatal(err)
	}
	if len(s.dups) != 1 || c.calls != 0 || len(s.results) != 0 {
		t.Fatalf("dups=%v calls=%d results=%v", s.dups, c.calls, s.results)
	}
}

func TestClassifies(t *testing.T) {
	s, c := &fakeStore{}, &fakeClassifier{}
	if err := newProc(s, c).ProcessOne(context.Background(), post(0)); err != nil {
		t.Fatal(err)
	}
	if len(s.results) != 1 || s.results[0].Classifier != "groq:test" {
		t.Fatalf("results=%v", s.results)
	}
}

func TestRateLimitRetriesThenFallsBack(t *testing.T) {
	limited := &fakeClassifier{err: &classify.ErrRetryable{Err: errors.New("429"), RetryAfter: 10 * time.Minute}}

	// Fresh post: retry later, pause the loop, no result yet.
	s := &fakeStore{}
	p := newProc(s, limited)
	if err := p.ProcessOne(context.Background(), post(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(s.results) != 0 || len(s.failures) != 1 || !s.failures[0].Equal(now.Add(10*time.Minute)) {
		t.Fatalf("results=%v failures=%v", s.results, s.failures)
	}
	if !p.pauseUntil.Equal(now.Add(10 * time.Minute)) {
		t.Fatalf("pauseUntil = %v", p.pauseUntil)
	}

	// Post waiting longer than FallbackAfter: use rules so it is not missed.
	s = &fakeStore{}
	if err := newProc(s, limited).ProcessOne(context.Background(), post(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(s.results) != 1 || s.results[0].Classifier != "rules" || s.results[0].Type != classify.Internship {
		t.Fatalf("results=%+v", s.results)
	}
}

func TestBadOutputFallsBackAtOnce(t *testing.T) {
	s := &fakeStore{}
	if err := newProc(s, &fakeClassifier{err: errors.New("bad json")}).ProcessOne(context.Background(), post(0)); err != nil {
		t.Fatal(err)
	}
	if len(s.results) != 1 || s.results[0].Classifier != "rules" {
		t.Fatalf("results=%+v", s.results)
	}
}

func TestBackoff(t *testing.T) {
	if got := backoff(0, 0); got != 30*time.Second {
		t.Errorf("attempt 0 = %v", got)
	}
	if got := backoff(2, 0); got != 2*time.Minute {
		t.Errorf("attempt 2 = %v", got)
	}
	if got := backoff(20, 0); got != time.Hour {
		t.Errorf("cap = %v", got)
	}
	if got := backoff(0, 5*time.Minute); got != 5*time.Minute {
		t.Errorf("retry-after = %v", got)
	}
}
