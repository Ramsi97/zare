package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fakeAPI(t *testing.T, reply string, check func(method string, body map[string]any)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if check != nil {
			check(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], body)
		}
		w.Write([]byte(reply)) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)
	c := NewClient("TOKEN")
	c.BaseURL = srv.URL
	return c
}

func TestSendMessageParams(t *testing.T) {
	c := fakeAPI(t, `{"ok":true,"result":{}}`, func(method string, body map[string]any) {
		if method != "sendMessage" || body["parse_mode"] != "HTML" || body["chat_id"].(float64) != 42 {
			t.Errorf("unexpected call %s %v", method, body)
		}
		if lp, _ := body["link_preview_options"].(map[string]any); lp["is_disabled"] != true {
			t.Errorf("link previews should be off: %v", body)
		}
		if _, ok := body["reply_markup"]; !ok {
			t.Error("buttons missing")
		}
	})
	kb := &InlineKeyboard{Rows: [][]Button{{{Text: "Go", Data: "x"}}}}
	if err := c.SendMessage(context.Background(), 42, "<b>hi</b>", kb); err != nil {
		t.Fatal(err)
	}
}

func TestBlockedError(t *testing.T) {
	c := fakeAPI(t, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, nil)
	err := c.SendMessage(context.Background(), 1, "x", nil)
	if !IsBlocked(err) {
		t.Fatalf("expected blocked, got %v", err)
	}
	if strings.Contains(err.Error(), "TOKEN") {
		t.Fatal("error leaks the bot token")
	}
}

func TestRateLimitError(t *testing.T) {
	c := fakeAPI(t, `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":12}}`, nil)
	err := c.SendMessage(context.Background(), 1, "x", nil)
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.RetryAfter != 12*time.Second || IsBlocked(err) {
		t.Fatalf("got %v", err)
	}
}

func TestEditNotModifiedIsIgnored(t *testing.T) {
	c := fakeAPI(t, `{"ok":false,"error_code":400,"description":"Bad Request: message is not modified"}`, nil)
	if err := c.EditMessage(context.Background(), 1, 2, "same", nil); err != nil {
		t.Fatalf("not-modified should be ignored: %v", err)
	}
}

func TestAllowedUpdatesIncludeStudents(t *testing.T) {
	for _, want := range []string{"message", "callback_query", "channel_post"} {
		found := false
		for _, u := range AllowedUpdates {
			found = found || u == want
		}
		if !found {
			t.Errorf("AllowedUpdates missing %q", want)
		}
	}
}
