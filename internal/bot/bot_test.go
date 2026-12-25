package bot

import (
	"context"
	"io"
	"log/slog"
	"strconv"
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

// fakeTG records what the bot would send to Telegram.
type fakeTG struct {
	msgs    []sent
	answers []string
	nextID  int64
	sendErr error
}

type sent struct {
	chatID, messageID int64
	edit              bool
	text              string
	kb                *telegram.InlineKeyboard
}

func (f *fakeTG) SendMessage(_ context.Context, chatID int64, text string, kb *telegram.InlineKeyboard) error {
	if f.sendErr != nil {
		return f.sendErr
	}
	f.nextID++
	f.msgs = append(f.msgs, sent{chatID: chatID, messageID: f.nextID, text: text, kb: kb})
	return nil
}

func (f *fakeTG) EditMessage(_ context.Context, chatID, messageID int64, text string, kb *telegram.InlineKeyboard) error {
	f.msgs = append(f.msgs, sent{chatID: chatID, messageID: messageID, edit: true, text: text, kb: kb})
	return nil
}

func (f *fakeTG) AnswerCallback(_ context.Context, _ string, text string) error {
	f.answers = append(f.answers, text)
	return nil
}

func (f *fakeTG) last() sent { return f.msgs[len(f.msgs)-1] }

// buttons returns the callback data of every button on the last message.
func (f *fakeTG) buttons() map[string]string {
	out := map[string]string{}
	if kb := f.last().kb; kb != nil {
		for _, row := range kb.Rows {
			for _, b := range row {
				out[b.Data] = b.Text
			}
		}
	}
	return out
}

const student = int64(5550001)

type harness struct {
	t   *testing.T
	st  *store.Store
	tg  *fakeTG
	bot *Bot
	dg  *digest.Service
}

func newHarness(t *testing.T) *harness {
	st := &store.Store{DB: testdb.New(t)}
	tg := &fakeTG{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dg := &digest.Service{Store: st, TG: tg, Log: log}
	return &harness{t: t, st: st, tg: tg, dg: dg, bot: &Bot{Store: st, TG: tg, Digest: dg, Log: log}}
}

func (h *harness) say(text string) sent {
	h.t.Helper()
	err := h.bot.Handle(context.Background(), telegram.Update{Message: &telegram.Message{
		MessageID: 1, From: &telegram.User{ID: student, FirstName: "Abebe"},
		Chat: telegram.Chat{ID: student, Type: "private"}, Text: text,
	}})
	if err != nil {
		h.t.Fatalf("say %q: %v", text, err)
	}
	return h.tg.last()
}

// press presses a button on the last message; it fails if the button is not there.
func (h *harness) press(data string) sent {
	h.t.Helper()
	if _, ok := h.tg.buttons()[data]; !ok {
		h.t.Fatalf("no button %q on last message; have %v\n%s", data, h.tg.buttons(), h.tg.last().text)
	}
	return h.pressAny(data)
}

// pressAny presses without checking, like a stale or repeated press.
func (h *harness) pressAny(data string) sent {
	h.t.Helper()
	err := h.bot.Handle(context.Background(), telegram.Update{CallbackQuery: &telegram.CallbackQuery{
		ID: "cb", From: telegram.User{ID: student}, Data: data,
		Message: &telegram.Message{MessageID: h.tg.last().messageID, Chat: telegram.Chat{ID: student, Type: "private"}},
	}})
	if err != nil {
		h.t.Fatalf("press %q: %v", data, err)
	}
	return h.tg.last()
}

// mustContain checks a message's text and button labels.
func mustContain(t *testing.T, s sent, parts ...string) {
	t.Helper()
	all := s.text
	if s.kb != nil {
		for _, row := range s.kb.Rows {
			for _, b := range row {
				all += "\n[" + b.Text + "]"
			}
		}
	}
	for _, p := range parts {
		if !strings.Contains(all, p) {
			t.Fatalf("message missing %q:\n%s", p, all)
		}
	}
}

// seed adds two consenting channels: one posts an IT internship in Addis
// Ababa (deadline in two days), the other an accounting job in Hawassa.
func seed(t *testing.T, st *store.Store, deadline time.Time) (itChan, accChan int64) {
	t.Helper()
	ctx := context.Background()
	chans := []struct {
		tg              int64
		title, username string
	}{{-100111, "Addis Tech Jobs", "addistech"}, {-100222, "Accounting ET", "accet"}}
	for _, c := range chans {
		if err := st.ChannelJoined(ctx, store.ChannelInfo{TelegramID: c.tg, Title: c.title, Username: c.username}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := st.Approve(ctx, c.tg, store.Consent{OwnerName: "o", Terms: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(time.Second)
	posts := []store.Post{
		{ChannelTelegramID: -100111, MessageID: 10, Text: "Backend Developer Intern at Kifiya, Addis Ababa. Python, Go.", PostedAt: at},
		{ChannelTelegramID: -100222, MessageID: 20, Text: "Junior Accountant at Dashen Bank, Hawassa.", PostedAt: at},
	}
	for _, p := range posts {
		if ok, err := st.SavePost(ctx, p); err != nil || !ok {
			t.Fatalf("save post: %v %v", ok, err)
		}
	}
	claimed, err := st.ClaimPosts(ctx, 10, time.Minute)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claim: %v %v", len(claimed), err)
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
	list, err := st.ApprovedChannels(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		switch c.Username {
		case "addistech":
			itChan = c.ID
		case "accet":
			accChan = c.ID
		}
	}
	return itChan, accChan
}

func TestStudentJourney(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	now := time.Now()
	today := digest.LocalDate(now, "Africa/Addis_Ababa")
	itChan, accChan := seed(t, h.st, today.AddDate(0, 0, 2))

	// 1. First message: consent screen, nothing else possible yet.
	mustContain(t, h.say("hello"), "Welcome to Zare", "What I don't store")
	mustContain(t, h.say("/today"), "Welcome to Zare") // commands wait until onboarding is done

	// 2. Consent, then choose types. Pressing a button twice gives the same result.
	mustContain(t, h.press("consent:yes"), "Step 1 of 5", "What are you looking for?")
	h.press("types:done")
	if got := h.tg.answers[len(h.tg.answers)-1]; got != "Choose at least one." {
		t.Fatalf("empty types should be refused, got answer %q", got)
	}
	mustContain(t, h.press("type:internship:1"), "✅ Internships")
	mustContain(t, h.pressAny("type:internship:1"), "✅ Internships") // repeated press stays on
	if _, ok := h.tg.buttons()["type:internship:0"]; !ok {
		t.Fatal("internships should now offer turning off")
	}

	// 3. Field, location, time.
	mustContain(t, h.press("types:done"), "Step 2 of 5", "What is your field?")
	mustContain(t, h.press("field:it"), "Step 3 of 5")
	mustContain(t, h.press("loc:addis"), "Step 4 of 5")
	mustContain(t, h.press("hour:6"), "Step 5 of 5", "Channels")

	// 4. Channels are ranked by matches: the IT channel first with 1 match.
	kb := h.tg.last().kb
	if first := kb.Rows[0][0]; !strings.Contains(first.Text, "Addis Tech Jobs · 1") {
		t.Fatalf("IT channel should be first with 1 match, got %q", first.Text)
	}
	if second := kb.Rows[1][0]; !strings.Contains(second.Text, "Accounting ET · 0") {
		t.Fatalf("accounting channel should have 0 matches, got %q", second.Text)
	}
	h.press("ch:all")
	mustContain(t, h.tg.last(), "✅ Addis Tech Jobs")
	if _, followed := h.tg.buttons()["ch:"+itoa(accChan)+":0"]; followed {
		t.Fatal("follow all should only follow channels with matches")
	}
	mustContain(t, h.press("ch:done"), "You're all set", "06:00 Addis Ababa time")

	// 5. /today shows the match with a link to the post in the followed channel.
	mustContain(t, h.say("/today"), "Your open matches this week: 1 internship", "Backend Developer Intern", `href="https://t.me/addistech/10"`, "Kifiya, Addis Ababa")
	if strings.Contains(h.tg.last().text, "Accountant") {
		t.Fatal("/today should not show the accounting job")
	}

	// 6. The digest is sent once a day, at or after the chosen hour.
	morning := time.Date(today.Year(), today.Month(), today.Day(), 7, 0, 0, 0, time.FixedZone("EAT", 3*3600))
	before := len(h.tg.msgs)
	if n, err := h.dg.RunOnce(ctx, morning.Add(-2*time.Hour)); err != nil || n != 0 { // 05:00, before 06:00
		t.Fatalf("too early: sent=%d err=%v", n, err)
	}
	if n, err := h.dg.RunOnce(ctx, morning); err != nil || n != 1 {
		t.Fatalf("digest: sent=%d err=%v", n, err)
	}
	mustContain(t, h.tg.last(), "Zare for you: 1 internship", "Backend Developer Intern", "Apply by")
	if n, _ := h.dg.RunOnce(ctx, morning.Add(time.Hour)); n != 0 {
		t.Fatal("second digest on the same day")
	}
	if len(h.tg.msgs) != before+1 {
		t.Fatalf("expected exactly one digest message, got %d", len(h.tg.msgs)-before)
	}

	// 7. Next day: nothing new, but the internship closes tomorrow.
	if n, err := h.dg.RunOnce(ctx, morning.AddDate(0, 0, 1)); err != nil || n != 1 {
		t.Fatalf("next-day digest: sent=%d err=%v", n, err)
	}
	mustContain(t, h.tg.last(), "no new matches today", "Closing tomorrow", "Backend Developer Intern")
	// Day after: nothing new and nothing closing tomorrow, so nothing is sent.
	if n, _ := h.dg.RunOnce(ctx, morning.AddDate(0, 0, 2)); n != 0 {
		t.Fatal("empty digest should not be sent")
	}

	// 8. Settings: change location; the summary updates.
	mustContain(t, h.say("/settings"), "IT &amp; software", "Addis Ababa", "06:00", "Channels followed: 1", "Status: Active")
	mustContain(t, h.press("set:loc"), "Where do you want")
	if strings.Contains(h.tg.last().text, "Step") {
		t.Fatal("settings screens should not show onboarding steps")
	}
	mustContain(t, h.press("loc:hawassa"), "Location: Hawassa")

	// 9. Follow the accounting channel from /channels, then unfollow.
	h.say("/channels")
	mustContain(t, h.press("ch:"+itoa(accChan)+":1"), "✅ Accounting ET")
	mustContain(t, h.press("ch:"+itoa(accChan)+":0"), "Accounting ET")
	if _, followed := h.tg.buttons()["ch:"+itoa(accChan)+":0"]; followed {
		t.Fatal("unfollow did not apply")
	}
	_ = itChan

	// 10. Pause stops digests; resume starts them.
	h.say("/pause")
	if due, _ := h.st.DueUsers(ctx, morning.AddDate(0, 0, 5)); len(due) != 0 {
		t.Fatal("paused user is due")
	}
	mustContain(t, h.say("/resume"), "Digests resumed")

	// 11. Delete: confirm, then everything is gone; /start begins again.
	mustContain(t, h.say("/delete"), "Delete your data?")
	mustContain(t, h.press("del:yes"), "Your data has been deleted")
	if _, err := h.st.GetUser(ctx, student); err != store.ErrNotFound {
		t.Fatalf("user still exists: %v", err)
	}
	var left int
	if err := h.st.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM interests) + (SELECT count(*) FROM subscriptions) + (SELECT count(*) FROM deliveries)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows left after delete: %d (err %v)", left, err)
	}
	mustContain(t, h.say("/start"), "Welcome to Zare")
}

func TestPrivacyAndHelpNeedNoAccount(t *testing.T) {
	h := newHarness(t)
	mustContain(t, h.say("/privacy"), "What Zare does not store", "never used to train")
	mustContain(t, h.say("/help@ZareBot"), "/today")
	if _, err := h.st.GetUser(context.Background(), student); err != store.ErrNotFound {
		t.Fatal("/privacy and /help should not create an account")
	}
}

func TestIgnoresGroupsAndBots(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	_ = h.bot.Handle(ctx, telegram.Update{Message: &telegram.Message{From: &telegram.User{ID: 1}, Chat: telegram.Chat{ID: -5, Type: "group"}, Text: "/start"}})
	_ = h.bot.Handle(ctx, telegram.Update{Message: &telegram.Message{From: &telegram.User{ID: 2, IsBot: true}, Chat: telegram.Chat{ID: 2, Type: "private"}, Text: "/start"}})
	if len(h.tg.msgs) != 0 {
		t.Fatalf("bot replied %d times", len(h.tg.msgs))
	}
}

func TestBlockedUserStopsDigests(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	today := digest.LocalDate(time.Now(), "Africa/Addis_Ababa")
	seed(t, h.st, today.AddDate(0, 0, 3))
	h.say("hi")
	h.press("consent:yes")
	h.press("type:internship:1")
	h.press("types:done")
	h.press("field:any")
	h.press("loc:any")
	h.press("hour:6")
	h.press("ch:all")
	h.press("ch:done")

	h.tg.sendErr = &telegram.APIError{Method: "sendMessage", Code: 403, Description: "Forbidden: bot was blocked by the user"}
	noon := time.Date(today.Year(), today.Month(), today.Day(), 12, 0, 0, 0, time.FixedZone("EAT", 3*3600))
	if n, err := h.dg.RunOnce(ctx, noon); err != nil || n != 0 {
		t.Fatalf("sent=%d err=%v", n, err)
	}
	u, err := h.st.GetUser(ctx, student)
	if err != nil || u.BlockedAt == nil || u.LastDigestOn != nil {
		t.Fatalf("user should be marked blocked with no digest recorded: %+v err=%v", u, err)
	}
	var delivered int
	_ = h.st.DB.QueryRow(ctx, `SELECT count(*) FROM deliveries`).Scan(&delivered)
	if delivered != 0 {
		t.Fatal("deliveries recorded although sending failed")
	}

	// Writing to the bot again unblocks.
	h.tg.sendErr = nil
	h.say("/start")
	if u, _ := h.st.GetUser(ctx, student); u.BlockedAt != nil {
		t.Fatal("user still blocked after writing again")
	}
	if n, _ := h.dg.RunOnce(ctx, noon); n != 1 {
		t.Fatal("digest not sent after unblocking")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
