package classify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fakeGroq(t *testing.T, status int, headers map[string]string, body string, check func(chatRequest)) *Groq {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("auth header = %q", got)
		}
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if check != nil {
			check(req)
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		w.Write([]byte(body)) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)
	g := NewGroq("test-key", "", 0)
	g.URL = srv.URL
	return g
}

func reply(content string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	return string(b)
}

const post = "We are hiring a Backend Developer Intern at Kifiya, Addis Ababa. Deadline: 30 Dec 2026."

func TestGroqClassify(t *testing.T) {
	g := fakeGroq(t, 200, nil, reply(`{"type":"internship","title":"Backend Developer Intern","organization":"Kifiya",
		"location":"Addis Ababa","deadline":"2026-12-30","confidence":0.95}`), func(req chatRequest) {
		if req.Model != DefaultGroqModel || req.ResponseFormat["type"] != "json_object" || req.ReasoningEffort != "low" {
			t.Errorf("unexpected request: %+v", req)
		}
		if !strings.Contains(req.Messages[1].Content, "Post date: 2026-12-24") || !strings.Contains(req.Messages[1].Content, "<post>") {
			t.Errorf("user message missing post date or delimiters: %q", req.Messages[1].Content)
		}
	})
	r, err := g.Classify(context.Background(), Input{Text: post, PostedAt: posted})
	if err != nil {
		t.Fatal(err)
	}
	if r.Type != Internship || r.Organization != "Kifiya" || r.Location != "Addis Ababa" ||
		r.Deadline == nil || !r.Deadline.Equal(*date(2026, 12, 30)) || r.Confidence != 0.95 ||
		r.Classifier != "groq:openai/gpt-oss-120b" {
		t.Fatalf("got %+v", r)
	}
}

func TestGroqInventedDeadlineDropped(t *testing.T) {
	g := fakeGroq(t, 200, nil, reply(`{"type":"job","title":"Accountant","deadline":"2027-01-10","confidence":0.8}`), nil)
	r, err := g.Classify(context.Background(), Input{Text: "Accountant wanted. Send your CV.", PostedAt: posted})
	if err != nil {
		t.Fatal(err)
	}
	if r.Deadline != nil {
		t.Fatalf("deadline not in the post was kept: %v", r.Deadline)
	}
}

func TestGroqBadJSONIsNotRetryable(t *testing.T) {
	g := fakeGroq(t, 200, nil, reply(`not json`), nil)
	_, err := g.Classify(context.Background(), Input{Text: post, PostedAt: posted})
	if err == nil {
		t.Fatal("expected error")
	}
	if _, ok := IsRetryable(err); ok {
		t.Fatal("bad JSON should not be retryable")
	}
}

func TestGroqRateLimitIsRetryable(t *testing.T) {
	g := fakeGroq(t, 429, map[string]string{"Retry-After": "17"}, `{"error":{"message":"Rate limit reached","code":"rate_limit_exceeded"}}`, nil)
	_, err := g.Classify(context.Background(), Input{Text: post, PostedAt: posted})
	r, ok := IsRetryable(err)
	if !ok || r.RetryAfter != 17*time.Second || !strings.Contains(err.Error(), "Rate limit reached") {
		t.Fatalf("got %v", err)
	}
}

func TestGroqServerErrorIsRetryable(t *testing.T) {
	g := fakeGroq(t, 503, nil, `{"error":{"message":"overloaded"}}`, nil)
	if _, err := g.Classify(context.Background(), Input{Text: post, PostedAt: posted}); err == nil {
		t.Fatal("expected error")
	} else if _, ok := IsRetryable(err); !ok {
		t.Fatalf("503 should be retryable: %v", err)
	}
}

func TestGroqRateSpacing(t *testing.T) {
	g := fakeGroq(t, 200, nil, reply(`{"type":"other","title":"x","confidence":0.9}`), nil)
	g.RequestsPerMinute = 600 // 100ms apart
	start := time.Now()
	for range 3 {
		if _, err := g.Classify(context.Background(), Input{Text: "hello", PostedAt: posted}); err != nil {
			t.Fatal(err)
		}
	}
	if el := time.Since(start); el < 200*time.Millisecond {
		t.Fatalf("3 calls took %v, want >= 200ms", el)
	}
}
