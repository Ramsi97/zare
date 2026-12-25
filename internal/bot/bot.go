// Package bot is the student-facing Telegram conversation: consent,
// onboarding with buttons, channel recommendations, settings, /today,
// pause, and deleting one's data.
//
// Button data always carries the target state (e.g. "type:job:1" means
// "turn jobs on"), so pressing a button twice, or Telegram delivering a
// press twice, gives the same result.
package bot

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ramsi97/zare/internal/digest"
	"github.com/Ramsi97/zare/internal/match"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
)

// Sender is the subset of telegram.Client the bot uses.
type Sender interface {
	SendMessage(ctx context.Context, chatID int64, text string, kb *telegram.InlineKeyboard) error
	EditMessage(ctx context.Context, chatID, messageID int64, text string, kb *telegram.InlineKeyboard) error
	AnswerCallback(ctx context.Context, callbackID, text string) error
}

type Bot struct {
	Store  *store.Store
	TG     Sender
	Digest *digest.Service
	Log    *slog.Logger
	Now    func() time.Time // for tests; defaults to time.Now
}

func (b *Bot) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// Handle processes a private message or a button press. Other updates are ignored.
func (b *Bot) Handle(ctx context.Context, u telegram.Update) error {
	switch {
	case u.Message != nil && u.Message.Chat.Type == "private" && u.Message.From != nil && !u.Message.From.IsBot:
		return b.onMessage(ctx, u.Message)
	case u.CallbackQuery != nil && u.CallbackQuery.Message != nil && u.CallbackQuery.Message.Chat.Type == "private":
		return b.onCallback(ctx, u.CallbackQuery)
	}
	return nil
}

// screen is a message to show: sent new, or edited in place after a button press.
type screen struct {
	text string
	kb   *telegram.InlineKeyboard
}

// view says where to show a screen.
type view struct {
	chatID    int64
	messageID int64 // 0: send a new message
}

func (b *Bot) show(ctx context.Context, v view, s screen) error {
	if v.messageID != 0 {
		return b.TG.EditMessage(ctx, v.chatID, v.messageID, s.text, s.kb)
	}
	return b.TG.SendMessage(ctx, v.chatID, s.text, s.kb)
}

func command(text string) string {
	f := strings.Fields(text)
	if len(f) == 0 || !strings.HasPrefix(f[0], "/") {
		return ""
	}
	cmd, _, _ := strings.Cut(strings.ToLower(f[0]), "@") // "/start@ZareBot"
	return cmd
}

func (b *Bot) onMessage(ctx context.Context, m *telegram.Message) error {
	v := view{chatID: m.Chat.ID}
	cmd := command(m.Text)

	switch cmd {
	case "/privacy":
		return b.show(ctx, v, screen{text: privacyText})
	case "/help":
		return b.show(ctx, v, screen{text: helpText})
	}

	u, err := b.Store.GetOrCreateUser(ctx, m.From.ID)
	if err != nil {
		return err
	}
	if u.Step != store.StepDone {
		// Anything typed during onboarding shows the current question again.
		return b.showStep(ctx, v, u)
	}

	switch cmd {
	case "/start":
		return b.show(ctx, v, screen{text: "Welcome back! Your digest is on its way at your chosen time.\n\n" + helpText})
	case "/settings":
		return b.showSettings(ctx, v, u)
	case "/channels":
		return b.showChannels(ctx, v, u)
	case "/today":
		text, err := b.Digest.Today(ctx, u.ID, digest.LocalDate(b.now(), u.Timezone), b.now())
		if err != nil {
			return err
		}
		return b.show(ctx, v, screen{text: text})
	case "/pause":
		if err := b.Store.SetPaused(ctx, u.ID, true); err != nil {
			return err
		}
		return b.show(ctx, v, screen{text: "Digests paused. Send /resume to start again."})
	case "/resume":
		if err := b.Store.SetPaused(ctx, u.ID, false); err != nil {
			return err
		}
		return b.show(ctx, v, screen{text: fmt.Sprintf("Digests resumed. Next one at %s.", hourText(u.DigestHour))})
	case "/delete":
		return b.show(ctx, v, deleteConfirmScreen())
	}
	return b.show(ctx, v, screen{text: "I only understand commands for now.\n\n" + helpText})
}

func (b *Bot) onCallback(ctx context.Context, cb *telegram.CallbackQuery) error {
	v := view{chatID: cb.Message.Chat.ID, messageID: cb.Message.MessageID}
	answer := ""
	defer func() {
		if err := b.TG.AnswerCallback(ctx, cb.ID, answer); err != nil {
			b.Log.Warn("answer callback", "err", err)
		}
	}()

	// Deleting works even if the user row is gone already.
	switch cb.Data {
	case "del:yes":
		if _, err := b.Store.DeleteUser(ctx, cb.From.ID); err != nil {
			return err
		}
		return b.show(ctx, v, screen{text: "Your data has been deleted: profile, goals, followed channels and history.\n\nSend /start if you want to begin again."})
	case "del:ask":
		return b.show(ctx, v, deleteConfirmScreen())
	}

	u, err := b.Store.GetOrCreateUser(ctx, cb.From.ID)
	if err != nil {
		return err
	}
	in, err := b.Store.MainInterest(ctx, u.ID)
	if err != nil {
		return err
	}
	kind, arg, _ := strings.Cut(cb.Data, ":")
	onboarding := u.Step != store.StepDone

	// next moves onboarding forward, or returns to settings afterwards.
	next := func(step string) error {
		if onboarding {
			if err := b.Store.SetStep(ctx, u.ID, step); err != nil {
				return err
			}
			u.Step = step
			return b.showStep(ctx, v, u)
		}
		return b.showSettings(ctx, v, u)
	}

	switch kind {
	case "consent":
		if err := b.Store.SetConsent(ctx, u.ID); err != nil {
			return err
		}
		return next(store.StepTypes)

	case "type": // type:<id>:<0|1>
		id, on, ok := parseToggle(arg)
		if !ok || !validOption(match.Types, id) {
			return nil
		}
		in.Types = setMember(in.Types, id, on)
		if err := b.Store.SaveInterest(ctx, in); err != nil {
			return err
		}
		return b.show(ctx, v, typesScreen(in, onboarding))
	case "types":
		if len(in.Types) == 0 {
			answer = "Choose at least one."
			return nil
		}
		return next(store.StepField)

	case "field":
		if !validOption(match.Fields, arg) {
			return nil
		}
		in.Field = arg
		if err := b.Store.SaveInterest(ctx, in); err != nil {
			return err
		}
		return next(store.StepLocation)

	case "loc":
		if !validOption(match.Locations, arg) {
			return nil
		}
		in.Location = arg
		if err := b.Store.SaveInterest(ctx, in); err != nil {
			return err
		}
		return next(store.StepTime)

	case "hour":
		h, err := strconv.Atoi(arg)
		if err != nil || h < 0 || h > 23 {
			return nil
		}
		if err := b.Store.SetDigestHour(ctx, u.ID, h); err != nil {
			return err
		}
		u.DigestHour = h
		return next(store.StepChannels)

	case "ch": // ch:<channel id>:<0|1>, ch:all, ch:done
		switch arg {
		case "done":
			if onboarding {
				if err := b.Store.SetStep(ctx, u.ID, store.StepDone); err != nil {
					return err
				}
				u.Step = store.StepDone
				return b.show(ctx, v, doneScreen(u))
			}
			return b.showSettings(ctx, v, u)
		case "all":
			recs, err := b.recommend(ctx, u)
			if err != nil {
				return err
			}
			for _, r := range recs {
				if r.matches > 0 {
					if err := b.Store.Follow(ctx, u.ID, r.ID); err != nil {
						return err
					}
				}
			}
		default:
			idStr, on, ok := parseToggle(arg)
			id, err := strconv.ParseInt(idStr, 10, 64)
			if !ok || err != nil {
				return nil
			}
			if on {
				err = b.Store.Follow(ctx, u.ID, id)
			} else {
				err = b.Store.Unfollow(ctx, u.ID, id)
			}
			if err != nil {
				return err
			}
		}
		return b.showChannels(ctx, v, u)

	case "set": // open one setting from the settings screen
		if onboarding {
			return b.showStep(ctx, v, u)
		}
		switch arg {
		case "types":
			return b.show(ctx, v, typesScreen(in, false))
		case "field":
			return b.show(ctx, v, fieldScreen(in, false))
		case "loc":
			return b.show(ctx, v, locationScreen(in, false))
		case "hour":
			return b.show(ctx, v, timeScreen(u, false))
		case "channels":
			return b.showChannels(ctx, v, u)
		case "back":
			return b.showSettings(ctx, v, u)
		}
		return nil

	case "pause":
		paused := arg == "1"
		if err := b.Store.SetPaused(ctx, u.ID, paused); err != nil {
			return err
		}
		u.Paused = paused
		return b.showSettings(ctx, v, u)

	case "del":
		if arg == "no" {
			if onboarding {
				return b.showStep(ctx, v, u)
			}
			return b.showSettings(ctx, v, u)
		}
	}
	return nil
}

// showStep shows the question for the user's current onboarding step.
func (b *Bot) showStep(ctx context.Context, v view, u store.User) error {
	if u.Step == store.StepChannels {
		return b.showChannels(ctx, v, u)
	}
	in, err := b.Store.MainInterest(ctx, u.ID)
	if err != nil {
		return err
	}
	switch u.Step {
	case store.StepTypes:
		return b.show(ctx, v, typesScreen(in, true))
	case store.StepField:
		return b.show(ctx, v, fieldScreen(in, true))
	case store.StepLocation:
		return b.show(ctx, v, locationScreen(in, true))
	case store.StepTime:
		return b.show(ctx, v, timeScreen(u, true))
	}
	return b.show(ctx, v, consentScreen())
}

func (b *Bot) showSettings(ctx context.Context, v view, u store.User) error {
	in, err := b.Store.MainInterest(ctx, u.ID)
	if err != nil {
		return err
	}
	chans, err := b.Store.ApprovedChannels(ctx, u.ID)
	if err != nil {
		return err
	}
	followed := 0
	for _, c := range chans {
		if c.Followed {
			followed++
		}
	}
	return b.show(ctx, v, settingsScreen(u, in, followed))
}

type rec struct {
	store.ChannelChoice
	matches int
}

// RecommendWindow is the period over which channels are scored.
const RecommendWindow = 30 * 24 * time.Hour

// recommend ranks approved channels by how many of their recent
// opportunities match the user's goals.
func (b *Bot) recommend(ctx context.Context, u store.User) ([]rec, error) {
	chans, err := b.Store.ApprovedChannels(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	ins, err := b.Store.Interests(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	opps, err := b.Store.RecentOpportunities(ctx, b.now().Add(-RecommendWindow))
	if err != nil {
		return nil, err
	}
	counts := map[int64]int{}
	for _, o := range opps {
		if match.MatchesAny(ins, o) {
			counts[o.ChannelID]++
		}
	}
	recs := make([]rec, len(chans))
	for i, c := range chans {
		recs[i] = rec{c, counts[c.ID]}
	}
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].matches > recs[j].matches })
	return recs, nil
}

// MaxChannelButtons keeps the channel list readable on a phone.
const MaxChannelButtons = 12

func (b *Bot) showChannels(ctx context.Context, v view, u store.User) error {
	recs, err := b.recommend(ctx, u)
	if err != nil {
		return err
	}
	return b.show(ctx, v, channelsScreen(recs, u.Step != store.StepDone))
}

// --- screens ---

func kb(rows ...[]telegram.Button) *telegram.InlineKeyboard {
	return &telegram.InlineKeyboard{Rows: rows}
}

func btn(text, data string) telegram.Button { return telegram.Button{Text: text, Data: data} }

func check(on bool, label string) string {
	if on {
		return "✅ " + label
	}
	return label
}

func bit(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

func parseToggle(arg string) (id string, on, ok bool) {
	i := strings.LastIndex(arg, ":")
	if i < 0 {
		return "", false, false
	}
	switch arg[i+1:] {
	case "1":
		return arg[:i], true, true
	case "0":
		return arg[:i], false, true
	}
	return "", false, false
}

func validOption(opts []match.Option, id string) bool {
	return slices.ContainsFunc(opts, func(o match.Option) bool { return o.ID == id })
}

func setMember(list []string, id string, on bool) []string {
	out := slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == id })
	if on {
		out = append(out, id)
	}
	return out
}

// grid lays options out two per row.
func grid(opts []match.Option, data func(match.Option) string, label func(match.Option) string) [][]telegram.Button {
	var rows [][]telegram.Button
	for i := 0; i < len(opts); i += 2 {
		row := []telegram.Button{btn(label(opts[i]), data(opts[i]))}
		if i+1 < len(opts) {
			row = append(row, btn(label(opts[i+1]), data(opts[i+1])))
		}
		rows = append(rows, row)
	}
	return rows
}

func hourText(h int) string { return fmt.Sprintf("%02d:00 Addis Ababa time", h) }

func stepLabel(n int) string { return fmt.Sprintf("<i>Step %d of 5</i>\n", n) }

func stepIf(onboarding bool, n int) string {
	if onboarding {
		return stepLabel(n)
	}
	return ""
}

func consentScreen() screen {
	return screen{
		text: "<b>Welcome to Zare (ዛሬ)</b>\nWhat happened today, for you.\n\n" +
			"Each day I send you one short message with new internships, jobs, scholarships and events from Telegram channels that agreed to take part, with a link to every original post.\n\n" +
			"<b>What I store:</b> your Telegram ID, the choices you make with buttons, the channels you follow, and which opportunities I sent you.\n" +
			"<b>What I don't store:</b> your name, phone number or messages.\n" +
			"You can delete everything at any time with /delete. Details: /privacy",
		kb: kb([]telegram.Button{btn("I agree, let's start", "consent:yes")}),
	}
}

func typesScreen(in store.Interest, onboarding bool) screen {
	rows := grid(match.Types,
		func(o match.Option) string { return "type:" + o.ID + ":" + bit(!slices.Contains(in.Types, o.ID)) },
		func(o match.Option) string { return check(slices.Contains(in.Types, o.ID), o.Label) })
	done := "Done"
	prefix := ""
	if onboarding {
		done, prefix = "Next ➡️", stepLabel(1)
	}
	rows = append(rows, []telegram.Button{btn(done, "types:done")})
	return screen{text: prefix + "<b>What are you looking for?</b>\nChoose one or more, then press " + done + ".", kb: kb(rows...)}
}

func fieldScreen(in store.Interest, onboarding bool) screen {
	rows := grid(match.Fields,
		func(o match.Option) string { return "field:" + o.ID },
		func(o match.Option) string { return check(in.Field == o.ID, o.Label) })
	return screen{text: stepIf(onboarding, 2) + "<b>What is your field?</b>\nI use it to skip posts meant for other fields. Posts open to all fields always reach you.", kb: kb(rows...)}
}

func locationScreen(in store.Interest, onboarding bool) screen {
	rows := grid(match.Locations,
		func(o match.Option) string { return "loc:" + o.ID },
		func(o match.Option) string { return check(in.Location == o.ID, o.Label) })
	return screen{text: stepIf(onboarding, 3) + "<b>Where do you want to work or study?</b>\nRemote roles, scholarships abroad, and posts with no location always reach you.", kb: kb(rows...)}
}

var digestHours = []int{6, 7, 8, 9, 12, 15, 18, 20, 21}

func timeScreen(u store.User, onboarding bool) screen {
	var rows [][]telegram.Button
	var row []telegram.Button
	for _, h := range digestHours {
		row = append(row, btn(check(u.DigestHour == h, fmt.Sprintf("%02d:00", h)), fmt.Sprintf("hour:%d", h)))
		if len(row) == 3 {
			rows, row = append(rows, row), nil
		}
	}
	return screen{text: stepIf(onboarding, 4) + "<b>When should your daily digest arrive?</b>\nTimes are Addis Ababa time.", kb: kb(rows...)}
}

func channelsScreen(recs []rec, onboarding bool) screen {
	var b strings.Builder
	if onboarding {
		b.WriteString(stepLabel(5))
	}
	b.WriteString("<b>Channels</b>\n")
	if len(recs) == 0 {
		b.WriteString("No channels have joined Zare yet. I will tell you when they do.")
	} else {
		b.WriteString("These channels agreed to take part. Follow the ones you want in your digest; the number is how many posts from the past month matched your goals.")
	}
	var rows [][]telegram.Button
	anyMatches := false
	for i, r := range recs {
		if i == MaxChannelButtons {
			break
		}
		label := r.Title
		if label == "" {
			label = "@" + r.Username
		}
		label = check(r.Followed, fmt.Sprintf("%s · %d", label, r.matches))
		rows = append(rows, []telegram.Button{btn(label, fmt.Sprintf("ch:%d:%s", r.ID, bit(!r.Followed)))})
		anyMatches = anyMatches || r.matches > 0
	}
	if anyMatches {
		rows = append(rows, []telegram.Button{btn("Follow all with matches", "ch:all")})
	}
	done := "Done"
	if onboarding {
		done = "Finish ✅"
	}
	rows = append(rows, []telegram.Button{btn(done, "ch:done")})
	return screen{text: b.String(), kb: kb(rows...)}
}

func doneScreen(u store.User) screen {
	return screen{text: fmt.Sprintf("<b>You're all set!</b>\nYour first digest arrives at %s.\n\n", hourText(u.DigestHour)) + helpText}
}

func labels(opts []match.Option, ids []string) string {
	var out []string
	for _, o := range opts { // display order
		if slices.Contains(ids, o.ID) {
			out = append(out, o.Label)
		}
	}
	if len(out) == 0 {
		return "nothing yet"
	}
	return strings.Join(out, ", ")
}

func settingsScreen(u store.User, in store.Interest, followed int) screen {
	status := "Active"
	pause := btn("⏸ Pause digests", "pause:1")
	if u.Paused {
		status = "Paused"
		pause = btn("▶️ Resume digests", "pause:0")
	}
	text := fmt.Sprintf("<b>Your Zare settings</b>\n\n"+
		"Looking for: %s\nField: %s\nLocation: %s\nDigest time: %s\nChannels followed: %d\nStatus: %s",
		html.EscapeString(labels(match.Types, in.Types)),
		html.EscapeString(match.Label(match.Fields, in.Field)),
		html.EscapeString(match.Label(match.Locations, in.Location)),
		hourText(u.DigestHour), followed, status)
	return screen{text: text, kb: kb(
		[]telegram.Button{btn("What I'm looking for", "set:types"), btn("Field", "set:field")},
		[]telegram.Button{btn("Location", "set:loc"), btn("Digest time", "set:hour")},
		[]telegram.Button{btn("Channels", "set:channels"), pause},
		[]telegram.Button{btn("🗑 Delete my data", "del:ask")},
	)}
}

func deleteConfirmScreen() screen {
	return screen{
		text: "<b>Delete your data?</b>\nThis removes your profile, goals, followed channels and history. It cannot be undone.",
		kb:   kb([]telegram.Button{btn("Yes, delete everything", "del:yes"), btn("Cancel", "del:no")}),
	}
}

const helpText = `<b>Commands</b>
/today: matches from the past week
/settings: change goals, field, location, time
/channels: follow or unfollow channels
/pause and /resume: stop or restart digests
/delete: delete all your data
/privacy: what is stored and why`

const privacyText = `<b>Privacy</b>

<b>What Zare stores about you</b>
• Your Telegram user ID, so I can message you.
• The choices you make with buttons: what you are looking for, your field, location and digest time.
• The channels you follow, and which opportunities I sent you, so nothing is sent twice.

<b>What Zare does not store</b>
Your name, username, phone number, contacts or messages.

<b>Where posts come from</b>
Only from channels whose owners agreed in writing. Each post is read once by an AI service (Groq) to find the type, deadline and other details. Telegram data is never used to train AI models.

<b>Your control</b>
/pause stops digests. /delete removes everything about you at once.`
