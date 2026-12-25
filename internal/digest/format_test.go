package digest

import (
	"strings"
	"testing"
	"time"

	"github.com/Ramsi97/zare/internal/match"
)

var today = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

func day(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}

func TestFormatMatchesDesignExample(t *testing.T) {
	items := []match.Opportunity{
		{ID: 1, Type: "internship", Title: "Backend intern", Location: "Addis Ababa", Deadline: day(2026, 12, 30), Link: "https://t.me/a/1"},
		{ID: 2, Type: "internship", Title: "Go developer intern", Location: "Remote", Link: "https://t.me/a/2"},
		{ID: 3, Type: "internship", Title: "IT support intern", Location: "Adama", Deadline: day(2027, 1, 5), Link: "https://t.me/a/3"},
		{ID: 4, Type: "scholarship", Title: "Master's scholarship", Deadline: day(2026, 12, 26), Link: "https://t.me/b/4"},
	}
	Sort(items)
	got := Format(items, 0, nil, today)

	for _, want := range []string{
		"<b>Zare for you: 3 internships, 1 scholarship</b>",
		`1. <a href="https://t.me/b/4">Master&#39;s scholarship</a>. <b>Closes tomorrow.</b>`,
		`2. <a href="https://t.me/a/1">Backend intern</a>, Addis Ababa. Apply by 30 Dec.`,
		`3. <a href="https://t.me/a/3">IT support intern</a>, Adama. Apply by 5 Jan.`,
		`4. <a href="https://t.me/a/2">Go developer intern</a>, Remote. No deadline given.`,
		"Always check the original post",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("digest missing %q\n---\n%s", want, got)
		}
	}
}

func TestFormatEscapesHTML(t *testing.T) {
	items := []match.Opportunity{{ID: 1, Type: "job", Title: `<script>x</script> & "co"`, Organization: "A<b>", Link: `https://t.me/x/1"onclick="y`}}
	got := Format(items, 0, nil, today)
	if strings.Contains(got, "<script>") || strings.Contains(got, `"onclick="`) || strings.Contains(got, "A<b>") {
		t.Fatalf("unescaped HTML:\n%s", got)
	}
}

func TestFormatMoreAndClosing(t *testing.T) {
	got := Format(
		[]match.Opportunity{{ID: 1, Type: "event", Title: "Hackathon", Link: "l"}}, 4,
		[]match.Opportunity{{ID: 9, Type: "scholarship", Title: "DAAD", Link: "https://t.me/s/9"}}, today)
	for _, want := range []string{"1 training or event", "…and 4 more", "<b>Closing tomorrow:</b>", `• <a href="https://t.me/s/9">DAAD</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q\n%s", want, got)
		}
	}
	only := Format(nil, 0, []match.Opportunity{{ID: 9, Title: "DAAD", Link: "l"}}, today)
	if !strings.Contains(only, "no new matches today") || !strings.Contains(only, "Closing tomorrow") {
		t.Errorf("closing-only digest:\n%s", only)
	}
	if Format(nil, 0, nil, today) != "" {
		t.Error("empty digest should be empty")
	}
}

func TestHeaderPlurals(t *testing.T) {
	got := Header([]match.Opportunity{{Type: "job"}, {Type: "event"}, {Type: "event"}, {Type: "job"}, {Type: "scholarship"}})
	if want := "2 jobs, 1 scholarship, 2 trainings and events"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
