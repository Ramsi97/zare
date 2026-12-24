// Package processor turns stored posts into opportunities: it removes
// duplicates, then classifies each original post once.
//
// Posts are claimed from PostgreSQL rather than a second queue: processed_at
// IS NULL is the queue. That gives retries, leases and reprocessing after an
// edit with no extra moving parts.
package processor

import (
	"context"
	"log/slog"
	"time"

	"github.com/Ramsi97/zare/internal/classify"
	"github.com/Ramsi97/zare/internal/dedupe"
	"github.com/Ramsi97/zare/internal/store"
)

// Store is the subset of store.Store the processor needs.
type Store interface {
	ClaimPosts(ctx context.Context, n int, lease time.Duration) ([]store.PendingPost, error)
	FindOriginal(ctx context.Context, p store.PendingPost, fp dedupe.Fingerprint) (int64, bool, error)
	SaveDuplicate(ctx context.Context, p store.PendingPost, fp dedupe.Fingerprint, original int64) (bool, error)
	SaveResult(ctx context.Context, p store.PendingPost, fp dedupe.Fingerprint, r classify.Result) (bool, error)
	RecordFailure(ctx context.Context, p store.PendingPost, msg string, next time.Time) error
}

type Processor struct {
	Store    Store
	Primary  classify.Classifier // Groq, or Rules when no API key is set
	Fallback classify.Classifier // Rules; used when Primary cannot classify a post

	// FallbackAfter is how long after a post arrives the processor keeps
	// retrying Primary on rate limits or outages before using Fallback, so a
	// post still makes the day's digest.
	FallbackAfter time.Duration
	Batch         int
	Lease         time.Duration
	Poll          time.Duration
	Log           *slog.Logger

	now        func() time.Time
	pauseUntil time.Time
}

func (p *Processor) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// Run processes posts until ctx is cancelled.
func (p *Processor) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if d := p.pauseUntil.Sub(p.clock()); d > 0 {
			p.Log.Info("paused after provider error", "for", d.Round(time.Second))
			if !sleep(ctx, d) {
				break
			}
		}
		posts, err := p.Store.ClaimPosts(ctx, p.Batch, p.Lease)
		if err != nil {
			p.Log.Error("claim posts", "err", err)
			if !sleep(ctx, p.Poll) {
				break
			}
			continue
		}
		if len(posts) == 0 {
			if !sleep(ctx, p.Poll) {
				break
			}
			continue
		}
		for _, post := range posts {
			if ctx.Err() != nil {
				break
			}
			if err := p.ProcessOne(ctx, post); err != nil && ctx.Err() == nil {
				p.Log.Error("process post", "post", post.ID, "err", err)
			}
		}
	}
	return ctx.Err()
}

// ProcessOne deduplicates and classifies one post. An error means the post
// stays claimed until its lease ends and is then retried.
func (p *Processor) ProcessOne(ctx context.Context, post store.PendingPost) error {
	fp := dedupe.Compute(post.Text)

	original, found, err := p.Store.FindOriginal(ctx, post, fp)
	if err != nil {
		return err
	}
	if found {
		ok, err := p.Store.SaveDuplicate(ctx, post, fp, original)
		p.Log.Info("duplicate", "post", post.ID, "of", original, "saved", ok)
		return err
	}

	in := classify.Input{Text: post.Text, PostedAt: post.PostedAt}
	res, err := p.Primary.Classify(ctx, in)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if retry, ok := classify.IsRetryable(err); ok && p.clock().Sub(post.ReceivedAt) < p.FallbackAfter {
			delay := backoff(post.Attempts, retry.RetryAfter)
			// Every post would hit the same limit, so pause the whole loop.
			p.pauseUntil = p.clock().Add(delay)
			p.Log.Warn("classifier unavailable; will retry", "post", post.ID, "in", delay, "err", err)
			return p.Store.RecordFailure(ctx, post, err.Error(), p.clock().Add(delay))
		}
		if p.Fallback == nil {
			return p.Store.RecordFailure(ctx, post, err.Error(), p.clock().Add(backoff(post.Attempts, 0)))
		}
		p.Log.Warn("classifier failed; using fallback", "post", post.ID, "err", err)
		if res, err = p.Fallback.Classify(ctx, in); err != nil {
			return p.Store.RecordFailure(ctx, post, err.Error(), p.clock().Add(backoff(post.Attempts, 0)))
		}
	}

	ok, err := p.Store.SaveResult(ctx, post, fp, res)
	p.Log.Info("classified", "post", post.ID, "type", res.Type, "deadline", res.Deadline,
		"confidence", res.Confidence, "by", res.Classifier, "saved", ok)
	return err
}

// backoff doubles from 30s per attempt, capped at 1h. A provider's
// Retry-After wins when it is longer.
func backoff(attempts int, retryAfter time.Duration) time.Duration {
	d := 30 * time.Second << min(attempts, 7)
	d = min(d, time.Hour)
	return max(d, retryAfter)
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
