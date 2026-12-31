// Package digest builds and sends each student's daily message.
package digest

import (
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"github.com/Ramsi97/zare/internal/match"
)

// MaxItems keeps a digest short and well under Telegram's 4096-character
// limit. The rest are left for the next digest and /today.
const MaxItems = 10

var plural = map[string][2]string{
	"internship":  {"internship", "internships"},
	"job":         {"job", "jobs"},
	"scholarship": {"scholarship", "scholarships"},
	"event":       {"training or event", "trainings and events"},
}

var typeOrder = []string{"internship", "job", "scholarship", "event"}

// Sort orders items by deadline (soonest first, none last), then by ID.
func Sort(items []match.Opportunity) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Deadline, items[j].Deadline
		switch {
		case a != nil && b != nil && !a.Equal(*b):
			return a.Before(*b)
		case (a == nil) != (b == nil):
			return a != nil
		}
		return items[i].ID < items[j].ID
	})
}

// Header summarizes counts by type, e.g. "3 internships, 1 scholarship".
func Header(items []match.Opportunity) string {
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Type]++
	}
	var parts []string
	for _, t := range typeOrder {
		if n := counts[t]; n > 0 {
			word := plural[t][1]
			if n == 1 {
				word = plural[t][0]
			}
			parts = append(parts, fmt.Sprintf("%d %s", n, word))
		}
	}
	return strings.Join(parts, ", ")
}

// DeadlineText is "Apply by 30 Dec." or "No deadline given." It never
// guesses. Deadlines today or tomorrow are bold.
func DeadlineText(d *time.Time, today time.Time) string {
	text, urgent := DeadlineLabel(d, today)
	if urgent {
		return "<b>" + text + "</b>"
	}
	return text
}

// DeadlineLabel is DeadlineText as plain text, plus whether it closes
// today or tomorrow.
func DeadlineLabel(d *time.Time, today time.Time) (string, bool) {
	if d == nil {
		return "No deadline given.", false
	}
	switch days := int(d.Sub(dateOnly(today)).Hours() / 24); days {
	case 0:
		return "Closes today.", true
	case 1:
		return "Closes tomorrow.", true
	}
	return "Apply by " + d.Format("2 Jan") + ".", false
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Line formats one opportunity: a linked title, who and where, and the deadline.
func Line(o match.Opportunity, today time.Time) string {
	var b strings.Builder
	title := o.Title
	if title == "" {
		title = "Opportunity"
	}
	fmt.Fprintf(&b, `<a href="%s">%s</a>`, html.EscapeString(o.Link), html.EscapeString(title))
	var where []string
	if o.Organization != "" {
		where = append(where, html.EscapeString(o.Organization))
	}
	if o.Location != "" {
		where = append(where, html.EscapeString(o.Location))
	}
	if len(where) > 0 {
		b.WriteString(", " + strings.Join(where, ", "))
	}
	b.WriteString(". " + DeadlineText(o.Deadline, today))
	return b.String()
}

// Format builds the digest message. items are new matches (already capped
// and sorted); more is how many matches did not fit; closing are matches
// sent before whose deadline is tomorrow. It returns "" when there is nothing.
func Format(items []match.Opportunity, more int, closing []match.Opportunity, today time.Time) string {
	if len(items) == 0 && len(closing) == 0 {
		return ""
	}
	var b strings.Builder
	if len(items) > 0 {
		fmt.Fprintf(&b, "<b>Zare for you: %s</b>\n", Header(items))
		for i, it := range items {
			fmt.Fprintf(&b, "\n%d. %s", i+1, Line(it, today))
		}
		if more > 0 {
			fmt.Fprintf(&b, "\n\n…and %d more. Send /today to see them.", more)
		}
	} else {
		b.WriteString("<b>Zare for you: no new matches today</b>")
	}
	if len(closing) > 0 {
		b.WriteString("\n\n<b>Closing tomorrow:</b>")
		for _, c := range closing {
			title := c.Title
			if title == "" {
				title = "Opportunity"
			}
			fmt.Fprintf(&b, "\n• <a href=\"%s\">%s</a>", html.EscapeString(c.Link), html.EscapeString(title))
		}
	}
	b.WriteString("\n\n<i>Always check the original post before applying.</i>")
	return b.String()
}
