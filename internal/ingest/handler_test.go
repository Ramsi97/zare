package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakePublisher struct {
	err   error
	calls []int64
}

func (f *fakePublisher) Publish(_ context.Context, id int64, _ []byte) error {
	f.calls = append(f.calls, id)
	return f.err
}

func TestHandler(t *testing.T) {
	const secret = "s3cret"
	tests := []struct {
		name       string
		method     string
		secret     string
		body       string
		pubErr     error
		wantStatus int
		wantCalls  int
	}{
		{"valid update", "POST", secret, `{"update_id":7,"channel_post":{}}`, nil, 200, 1},
		{"wrong secret", "POST", "nope", `{"update_id":7}`, nil, 403, 0},
		{"missing secret", "POST", "", `{"update_id":7}`, nil, 403, 0},
		{"malformed json is dropped", "POST", secret, `{not json`, nil, 200, 0},
		{"missing update_id is dropped", "POST", secret, `{}`, nil, 200, 0},
		{"queue down makes telegram retry", "POST", secret, `{"update_id":7}`, errors.New("down"), 503, 1},
		{"body too large", "POST", secret, `{"update_id":7,"x":"` + strings.Repeat("a", maxBody) + `"}`, nil, 400, 0},
		{"wrong method", "GET", secret, ``, nil, 405, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pub := &fakePublisher{err: tt.pubErr}
			h := &Handler{Secret: secret, Publisher: pub, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			req := httptest.NewRequest(tt.method, "/telegram/webhook", strings.NewReader(tt.body))
			if tt.secret != "" {
				req.Header.Set("X-Telegram-Bot-Api-Secret-Token", tt.secret)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if len(pub.calls) != tt.wantCalls {
				t.Errorf("publish calls = %d, want %d", len(pub.calls), tt.wantCalls)
			}
		})
	}
}

func TestHandlerRejectsWhenSecretUnset(t *testing.T) {
	h := &Handler{Secret: "", Publisher: &fakePublisher{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	req := httptest.NewRequest("POST", "/telegram/webhook", strings.NewReader(`{"update_id":1}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}
