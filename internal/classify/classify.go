// Package classify sorts a post into an opportunity type and extracts its
// details. Implementations: Rules (keywords and date patterns, free and
// offline) and Groq (an LLM). Both return the same Result, and Validate
// applies the same safety checks to either.
package classify

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Types, in the order used to break ties.
const (
	Internship  = "internship"
	Scholarship = "scholarship"
	Job         = "job"
	Event       = "event"
	Other       = "other"
)

var validTypes = map[string]bool{Internship: true, Scholarship: true, Job: true, Event: true, Other: true}

// Input is one post to classify.
type Input struct {
	Text     string
	PostedAt time.Time // used to resolve a deadline written without a year
}

type Result struct {
	Type         string
	Title        string
	Organization string
	Location     string
	Deadline     *time.Time // date only (UTC midnight); nil means "No deadline given"
	Confidence   float64    // 0..1
	Classifier   string     // "rules" or "groq:<model>"
}

type Classifier interface {
	Classify(ctx context.Context, in Input) (Result, error)
}

// ErrRetryable marks a failure worth retrying later, such as a rate limit or
// a server error. RetryAfter, when set, is how long the provider asked us to wait.
type ErrRetryable struct {
	Err        error
	RetryAfter time.Duration
}

func (e *ErrRetryable) Error() string { return "retryable: " + e.Err.Error() }
func (e *ErrRetryable) Unwrap() error { return e.Err }

func IsRetryable(err error) (*ErrRetryable, bool) {
	var r *ErrRetryable
	ok := errors.As(err, &r)
	return r, ok
}

const (
	maxTitle = 160
	maxField = 120
)

// Validate makes a result safe to store, whoever produced it: an unknown
// type becomes "other", fields are trimmed and capped, confidence is clamped,
// and a deadline is dropped unless the post plausibly states one. That last
// rule enforces "never guess a deadline" even if an LLM invents one.
func Validate(r Result, in Input) Result {
	r.Type = strings.ToLower(strings.TrimSpace(r.Type))
	if !validTypes[r.Type] {
		r.Type = Other
	}
	r.Title = clip(r.Title, maxTitle)
	r.Organization = clip(r.Organization, maxField)
	r.Location = clip(r.Location, maxField)
	if r.Title == "" {
		r.Title = FirstLine(in.Text)
	}
	r.Confidence = min(max(r.Confidence, 0), 1)

	if r.Deadline != nil {
		d := r.Deadline.UTC()
		day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
		posted := in.PostedAt.UTC()
		switch {
		case !mentionsDate(in.Text):
			r.Deadline = nil // nothing date-like in the post: invented
		case day.Before(posted.AddDate(0, 0, -7)), day.After(posted.AddDate(2, 0, 0)):
			r.Deadline = nil // implausible: long past, or years away
		default:
			r.Deadline = &day
		}
	}
	return r
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// FirstLine returns the first non-empty line of text, capped, as a fallback title.
func FirstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if l := clip(line, maxTitle); l != "" {
			return l
		}
	}
	return ""
}
