package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ramsi97/zare/internal/classify"
	"github.com/Ramsi97/zare/internal/dedupe"
	"github.com/Ramsi97/zare/internal/digest"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
	"github.com/Ramsi97/zare/internal/testdb"
)

const (
	token  = "123456:TEST"
	origin = "https://zare.test"
)

type client struct {
	t   *testing.T
	srv *httptest.Server
	hc  *http.Client
}

func setup(t *testing.T, mod func(*Server)) (*client, *store.Store) {
	t.Helper()
	st := &store.Store{DB: testdb.New(t)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{Store: st, Digest: &digest.Service{Store: st, Log: log}, BotToken: token,
		BotUsername: "zare_bot", WebOrigin: origin, Log: log}
	if mod != nil {
		mod(s)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &client{t: t, srv: srv, hc: &http.Client{Jar: jar}}, st
}

// do sends a request as the website would (same origin, JSON) and returns
// the status and decoded body.
func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, rd)
	req.Header.Set("Origin", origin)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out) //nolint:errcheck
	return resp.StatusCode, out
}

func (c *client) must(code int, method, path string, body any) map[string]any {
	c.t.Helper()
	got, out := c.do(method, path, body)
	if got != code {
		c.t.Fatalf("%s %s: status %d, want %d (%v)", method, path, got, code, out)
	}
	return out
}

// widget returns a sign-in payload signed like the Telegram Login Widget.
func widget(tok string, id int64, at time.Time) json.RawMessage {
	check := fmt.Sprintf("auth_date=%d\nfirst_name=Sara\nid=%d", at.Unix(), id)
	return json.RawMessage(fmt.Sprintf(`{"id":%d,"first_name":"Sara","auth_date":%d,"hash":"%s"}`,
		id, at.Unix(), hex.EncodeToString(telegram.LoginHash(tok, check))))
}

func seed(t *testing.T, st *store.Store) (itChan int64) {
	t.Helper()
	ctx := context.Background()
	for _, c := range []struct {
		tg              int64
		title, username string
	}{{-100111, "Addis Tech Jobs", "addistech"}, {-100222, "Accounting ET", "accet"}} {
		if err := st.ChannelJoined(ctx, store.ChannelInfo{TelegramID: c.tg, Title: c.title, Username: c.username}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := st.Approve(ctx, c.tg, store.Consent{OwnerName: "o", Terms: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(time.Second)
	deadline := time.Now().AddDate(0, 0, 1).UTC().Truncate(24 * time.Hour)
	posts := []store.Post{
		{ChannelTelegramID: -100111, MessageID: 10, Text: "Backend Developer Intern at Kifiya, Addis Ababa. Python, Go.", PostedAt: at},
		{ChannelTelegramID: -100222, MessageID: 20, Text: "Junior Accountant at Dashen Bank, Hawassa.", PostedAt: at},
	}
	for _, p := range posts {
		if _, err := st.SavePost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := st.ClaimPosts(ctx, 10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]classify.Result{
		posts[0].Text: {Type: "internship", Title: "Backend Developer Intern", Organization: "Kifiya", Location: "Addis Ababa", Deadline: &deadline, Confidence: 0.9, Classifier: "test"},
		posts[1].Text: {Type: "job", Title: "Junior Accountant", Organization: "Dashen Bank", Location: "Hawassa", Confidence: 0.9, Classifier: "test"},
	}
	for _, p := range claimed {
		if _, err := st.SaveResult(ctx, p, dedupe.Compute(p.Text), results[p.Text]); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := st.ApprovedChannels(ctx, 0)
	for _, c := range list {
		if c.Username == "addistech" {
			itChan = c.ID
		}
	}
	return itChan
}

func TestWebsiteJourney(t *testing.T) {
	c, st := setup(t, nil)
	itChan := seed(t, st)

	// Public options for the forms and the sign-in button.
	opts := c.must(200, "GET", "/api/options", nil)
	if opts["bot_username"] != "zare_bot" || opts["dev_login"] != false || len(opts["types"].([]any)) != 4 {
		t.Fatalf("options: %v", opts)
	}

	// Signed-out pages are refused.
	c.must(401, "GET", "/api/me", nil)

	// A forged sign-in is refused; a real one creates the account.
	c.must(401, "POST", "/api/auth/telegram", widget("999:other", 5001, time.Now()))
	me := c.must(200, "POST", "/api/auth/telegram", widget(token, 5001, time.Now()))
	if me["telegram_id"] != float64(5001) || me["consented"] != false || me["signed_up"] != false {
		t.Fatalf("me after sign-in: %v", me)
	}

	// Nothing but consent works before consent.
	c.must(403, "GET", "/api/today", nil)
	c.must(403, "PUT", "/api/profile", map[string]any{"types": []string{"job"}, "field": "any", "location": "any", "digest_hour": 8})
	me = c.must(200, "POST", "/api/consent", nil)
	if me["consented"] != true {
		t.Fatalf("consent not saved: %v", me)
	}
	u, _ := st.GetUser(context.Background(), 5001)
	if u.Step != store.StepTypes {
		t.Fatalf("bot step after web consent = %q, want types", u.Step)
	}

	// Profile validation.
	bad := []map[string]any{
		{"types": []string{}, "field": "any", "location": "any", "digest_hour": 8},
		{"types": []string{"lottery"}, "field": "any", "location": "any", "digest_hour": 8},
		{"types": []string{"job"}, "field": "astrology", "location": "any", "digest_hour": 8},
		{"types": []string{"job"}, "field": "any", "location": "mars", "digest_hour": 8},
		{"types": []string{"job"}, "field": "any", "location": "any", "digest_hour": 24},
		{"types": []string{"job"}, "field": "any", "location": "any"},
		{"types": []string{"job"}, "field": "any", "location": "any", "digest_hour": 8, "extra": 1},
	}
	for _, b := range bad {
		c.must(400, "PUT", "/api/profile", b)
	}
	me = c.must(200, "PUT", "/api/profile", map[string]any{"types": []string{"internship", "internship"}, "field": "it", "location": "addis", "digest_hour": 18})
	if me["signed_up"] != true || me["digest_hour"] != float64(18) || me["field"] != "it" || fmt.Sprint(me["types"]) != "[internship]" {
		t.Fatalf("profile: %v", me)
	}

	// Channels are ranked by matches; the IT channel comes first.
	chs := c.must(200, "GET", "/api/channels", nil)["channels"].([]any)
	first := chs[0].(map[string]any)
	if len(chs) != 2 || first["username"] != "addistech" || first["matches"] != float64(1) || first["link"] != "https://t.me/addistech" {
		t.Fatalf("channels: %v", chs)
	}
	c.must(400, "PUT", "/api/channels/abc/follow", nil)

	// Today is empty until a channel is followed.
	today := c.must(200, "GET", "/api/today", nil)
	if len(today["items"].([]any)) != 0 {
		t.Fatalf("today before following: %v", today)
	}
	c.must(204, "PUT", fmt.Sprintf("/api/channels/%d/follow", itChan), nil)
	c.must(204, "PUT", fmt.Sprintf("/api/channels/%d/follow", itChan), nil) // idempotent
	today = c.must(200, "GET", "/api/today", nil)
	items := today["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("today: %v", today)
	}
	it := items[0].(map[string]any)
	if it["title"] != "Backend Developer Intern" || it["link"] != "https://t.me/addistech/10" ||
		it["type_label"] != "Internships" || it["deadline_text"] != "Closes tomorrow." || it["urgent"] != true {
		t.Fatalf("item: %v", it)
	}

	// The bot sees the same profile and channel.
	recs, err := st.RecommendChannels(context.Background(), u.ID, time.Now().Add(-time.Hour))
	if err != nil || !recs[0].Followed {
		t.Fatalf("bot view of channels: %v %v", recs, err)
	}

	// Pause, then unfollow.
	if me = c.must(200, "PUT", "/api/pause", map[string]bool{"paused": true}); me["paused"] != true {
		t.Fatalf("pause: %v", me)
	}
	c.must(204, "DELETE", fmt.Sprintf("/api/channels/%d/follow", itChan), nil)

	// Sign out ends the session.
	c.must(204, "POST", "/api/auth/logout", nil)
	c.must(401, "GET", "/api/me", nil)

	// Sign in again and delete everything.
	c.must(200, "POST", "/api/auth/telegram", widget(token, 5001, time.Now()))
	c.must(204, "DELETE", "/api/me", nil)
	c.must(401, "GET", "/api/me", nil)
	if _, err := st.GetUser(context.Background(), 5001); err != store.ErrNotFound {
		t.Fatalf("user still exists: %v", err)
	}
	var n int
	st.DB.QueryRow(context.Background(), `SELECT count(*) FROM sessions`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Fatalf("%d sessions left after delete", n)
	}
}

func TestBotUserSignsInOnWebsite(t *testing.T) {
	c, st := setup(t, nil)
	ctx := context.Background()
	// Finished sign-up in the bot, then blocked it.
	u, _ := st.GetOrCreateUser(ctx, 7001)
	st.SetConsent(ctx, u.ID)                                                                                            //nolint:errcheck
	st.SaveProfile(ctx, u.ID, store.Profile{Types: []string{"job"}, Field: "business", Location: "any", DigestHour: 7}) //nolint:errcheck
	st.MarkBlocked(ctx, u.ID)                                                                                           //nolint:errcheck

	me := c.must(200, "POST", "/api/auth/telegram", widget(token, 7001, time.Now()))
	if me["consented"] != true || me["signed_up"] != true || me["field"] != "business" || me["bot_blocked"] != true {
		t.Fatalf("me: %v", me)
	}
	// Signing in on the website does not unblock the bot.
	u, _ = st.GetUser(ctx, 7001)
	if u.BlockedAt == nil {
		t.Fatal("web sign-in cleared the blocked mark")
	}
}

func TestRefusesOtherSitesAndOldSignIns(t *testing.T) {
	c, _ := setup(t, nil)
	c.must(401, "POST", "/api/auth/telegram", widget(token, 1, time.Now().Add(-25*time.Hour)))
	c.must(200, "POST", "/api/auth/telegram", widget(token, 1, time.Now()))

	// A form post from another site is refused even with the cookie.
	req, _ := http.NewRequest("DELETE", c.srv.URL+"/api/me", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site delete: %d", resp.StatusCode)
	}
	// Non-JSON bodies are refused (an HTML form cannot send JSON).
	req, _ = http.NewRequest("PUT", c.srv.URL+"/api/pause", strings.NewReader("paused=true"))
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ = c.hc.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form body: %d", resp.StatusCode)
	}
	c.must(200, "GET", "/api/me", nil)

	// The session cookie is HttpOnly, Secure and SameSite=Lax.
	req, _ = http.NewRequest("POST", c.srv.URL+"/api/auth/telegram", bytes.NewReader(widget(token, 2, time.Now())))
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	ck := resp.Cookies()
	if len(ck) != 1 || !ck[0].HttpOnly || !ck[0].Secure || ck[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie: %+v", ck)
	}
}

func TestDevLogin(t *testing.T) {
	// Off by default.
	c, _ := setup(t, nil)
	c.must(404, "POST", "/api/auth/dev", map[string]int{"telegram_id": 1})

	// Refused on a real domain even when switched on.
	c, _ = setup(t, func(s *Server) { s.DevLogin = true })
	c.must(404, "POST", "/api/auth/dev", map[string]int{"telegram_id": 1})

	if DevLoginAllowed("https://localhost:3000") || DevLoginAllowed("http://zare.et") || !DevLoginAllowed("http://localhost:3000") {
		t.Fatal("DevLoginAllowed")
	}
}
