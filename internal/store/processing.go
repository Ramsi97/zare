package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Ramsi97/zare/internal/classify"
	"github.com/Ramsi97/zare/internal/dedupe"
)

// PendingPost is a post waiting to be deduplicated and classified.
type PendingPost struct {
	ID          int64
	Text        string
	PostedAt    time.Time
	ReceivedAt  time.Time
	TextVersion int
	Attempts    int
}

// ClaimPosts leases up to n unprocessed posts, oldest first. A leased post
// is hidden from other claims until lease passes, so a processor that stops
// mid-batch does not lose posts: they become claimable again.
func (s *Store) ClaimPosts(ctx context.Context, n int, lease time.Duration) ([]PendingPost, error) {
	rows, err := s.DB.Query(ctx, `
		UPDATE posts p SET next_attempt_at = now() + $2::interval
		WHERE p.id IN (
			SELECT id FROM posts
			WHERE processed_at IS NULL AND next_attempt_at <= now()
			ORDER BY posted_at, id
			LIMIT $1
			FOR UPDATE SKIP LOCKED)
		RETURNING p.id, p.text, p.posted_at, p.received_at, p.text_version, p.process_attempts`,
		n, lease)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (PendingPost, error) {
		var p PendingPost
		err := r.Scan(&p.ID, &p.Text, &p.PostedAt, &p.ReceivedAt, &p.TextVersion, &p.Attempts)
		return p, err
	})
}

// DuplicateWindow is how far back a post is compared for duplicates. An
// opportunity announced again after this is treated as new (often a new round).
const DuplicateWindow = 30 * 24 * time.Hour

// FindOriginal returns the earliest original post that this one repeats:
// first by exact normalized-text hash, then by SimHash candidates confirmed
// with dedupe.IsNearDuplicate. Only processed originals in the window count:
// a post waiting to be reprocessed still carries its old fingerprints.
func (s *Store) FindOriginal(ctx context.Context, p PendingPost, fp dedupe.Fingerprint) (int64, bool, error) {
	since := p.PostedAt.Add(-DuplicateWindow)
	var id int64
	err := s.DB.QueryRow(ctx, `
		SELECT id FROM posts
		WHERE content_hash = $1 AND duplicate_of IS NULL AND processed_at IS NOT NULL
		  AND id <> $2 AND posted_at >= $3
		ORDER BY posted_at, id LIMIT 1`, fp.Hash, p.ID, since).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, err
	}
	if fp.Words < dedupe.MinWordsForNear {
		return 0, false, nil
	}

	rows, err := s.DB.Query(ctx, `
		SELECT id, text FROM posts
		WHERE duplicate_of IS NULL AND processed_at IS NOT NULL AND simhash IS NOT NULL
		  AND id <> $2 AND posted_at >= $3
		  AND bit_count((simhash # $1)::bit(64)) <= $4
		ORDER BY posted_at, id LIMIT 20`, fp.SimHash, p.ID, since, dedupe.CandidateDistance)
	if err != nil {
		return 0, false, err
	}
	type cand struct {
		id   int64
		text string
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cand, error) {
		var c cand
		err := r.Scan(&c.id, &c.text)
		return c, err
	})
	if err != nil {
		return 0, false, err
	}
	for _, c := range cands {
		if dedupe.IsNearDuplicate(p.Text, c.text) {
			return c.id, true, nil
		}
	}
	return 0, false, nil
}

// SaveDuplicate marks p as a repeat of original. Any posts that pointed at p
// now point at original, and p's own result is removed. It returns false if
// the post was edited since it was claimed.
func (s *Store) SaveDuplicate(ctx context.Context, p PendingPost, fp dedupe.Fingerprint, original int64) (bool, error) {
	var ok bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE posts SET content_hash = $3, simhash = $4, duplicate_of = $5,
			       processed_at = now(), process_error = NULL
			WHERE id = $1 AND text_version = $2`, p.ID, p.TextVersion, fp.Hash, fp.SimHash, original)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		ok = true
		if _, err := tx.Exec(ctx, `UPDATE posts SET duplicate_of = $2 WHERE duplicate_of = $1`, p.ID, original); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM opportunities WHERE post_id = $1`, p.ID)
		return err
	})
	return ok, err
}

// SaveResult stores p as an original post with its classification. It
// returns false if the post was edited since it was claimed.
func (s *Store) SaveResult(ctx context.Context, p PendingPost, fp dedupe.Fingerprint, r classify.Result) (bool, error) {
	var ok bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE posts SET content_hash = $3, simhash = $4, duplicate_of = NULL,
			       processed_at = now(), process_error = NULL
			WHERE id = $1 AND text_version = $2`, p.ID, p.TextVersion, fp.Hash, fp.SimHash)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		ok = true
		_, err = tx.Exec(ctx, `
			INSERT INTO opportunities (post_id, type, title, organization, location, deadline, confidence, classifier)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (post_id) DO UPDATE SET
				type = EXCLUDED.type, title = EXCLUDED.title, organization = EXCLUDED.organization,
				location = EXCLUDED.location, deadline = EXCLUDED.deadline,
				confidence = EXCLUDED.confidence, classifier = EXCLUDED.classifier, updated_at = now()`,
			p.ID, r.Type, r.Title, nullable(r.Organization), nullable(r.Location), r.Deadline, r.Confidence, r.Classifier)
		return err
	})
	return ok, err
}

// RecordFailure counts a failed attempt and schedules the next one.
func (s *Store) RecordFailure(ctx context.Context, p PendingPost, msg string, next time.Time) error {
	_, err := s.DB.Exec(ctx, `
		UPDATE posts SET process_attempts = process_attempts + 1, process_error = $3, next_attempt_at = $4
		WHERE id = $1 AND text_version = $2`, p.ID, p.TextVersion, msg, next)
	return err
}

// Reprocess queues posts to be processed again, for example after the
// prompt or rules change. With all false, only posts whose last attempt
// failed or that were classified by the fallback rules are queued.
func (s *Store) Reprocess(ctx context.Context, all bool) (int64, error) {
	q := `UPDATE posts SET duplicate_of = NULL` + resetProcessing
	if !all {
		q += ` WHERE process_error IS NOT NULL
		          OR id IN (SELECT post_id FROM opportunities WHERE classifier = 'rules')`
	}
	tag, err := s.DB.Exec(ctx, q)
	return tag.RowsAffected(), err
}

// Stats summarizes processing.
type Stats struct {
	Posts, Pending, Failing, Duplicates int64
	ByType                              map[string]int64
	ByClassifier                        map[string]int64
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	st := Stats{ByType: map[string]int64{}, ByClassifier: map[string]int64{}}
	err := s.DB.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE processed_at IS NULL),
		       count(*) FILTER (WHERE processed_at IS NULL AND process_error IS NOT NULL),
		       count(*) FILTER (WHERE duplicate_of IS NOT NULL)
		FROM posts`).Scan(&st.Posts, &st.Pending, &st.Failing, &st.Duplicates)
	if err != nil {
		return st, err
	}
	rows, err := s.DB.Query(ctx, `SELECT 't:' || type, count(*) FROM opportunities GROUP BY type
		UNION ALL SELECT 'c:' || classifier, count(*) FROM opportunities GROUP BY classifier`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			return st, err
		}
		if k[0] == 't' {
			st.ByType[k[2:]] = n
		} else {
			st.ByClassifier[k[2:]] = n
		}
	}
	return st, rows.Err()
}

// ReviewRow is one post with its result, for hand-checking.
type ReviewRow struct {
	PostID       int64
	ChannelID    int64
	Username     string
	MessageID    int64
	Text         string
	DuplicateOf  *int64
	Type         string
	Title        string
	Organization string
	Location     string
	Deadline     *time.Time
	Confidence   float64
	Classifier   string
}

// ReviewSample returns up to n random processed posts with their result
// (a duplicate shows its original's result).
func (s *Store) ReviewSample(ctx context.Context, n int) ([]ReviewRow, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT p.id, c.telegram_id, coalesce(c.username, ''), p.message_id, p.text, p.duplicate_of,
		       o.type, o.title, coalesce(o.organization, ''), coalesce(o.location, ''), o.deadline,
		       o.confidence, o.classifier
		FROM posts p
		JOIN channels c ON c.id = p.channel_id
		JOIN opportunities o ON o.post_id = coalesce(p.duplicate_of, p.id)
		WHERE p.processed_at IS NOT NULL
		ORDER BY random() LIMIT $1`, n)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReviewRow, error) {
		var x ReviewRow
		var conf float32
		err := r.Scan(&x.PostID, &x.ChannelID, &x.Username, &x.MessageID, &x.Text, &x.DuplicateOf,
			&x.Type, &x.Title, &x.Organization, &x.Location, &x.Deadline, &conf, &x.Classifier)
		x.Confidence = float64(conf)
		return x, err
	})
}
