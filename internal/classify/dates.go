package classify

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var months = map[string]time.Month{
	"jan": 1, "january": 1, "feb": 2, "february": 2, "mar": 3, "march": 3,
	"apr": 4, "april": 4, "may": 5, "jun": 6, "june": 6, "jul": 7, "july": 7,
	"aug": 8, "august": 8, "sep": 9, "sept": 9, "september": 9, "oct": 10, "october": 10,
	"nov": 11, "november": 11, "dec": 12, "december": 12,
}

const monthRe = `(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`

var (
	// 2026-12-30
	isoRe = regexp.MustCompile(`\b(20\d\d)-(\d{1,2})-(\d{1,2})\b`)
	// 30/12/2026, 30.12.2026, 30-12-2026 (day first, as written in Ethiopia)
	numRe = regexp.MustCompile(`\b(\d{1,2})[/.\-](\d{1,2})[/.\-](\d{2}|\d{4})\b`)
	// 30 Dec 2026, 30th of December, 2026, 30 December
	dmyRe = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)?\s+(?:of\s+)?` + monthRe + `\.?,?(?:\s+(\d{4}))?\b`)
	// December 30, 2026, Dec 30th
	mdyRe = regexp.MustCompile(`(?i)\b` + monthRe + `\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?(?:\s+(\d{4}))?\b`)

	// Words that introduce a deadline. A date counts as the deadline only when
	// it follows one of these closely.
	monthWordRe = regexp.MustCompile(`(?i)\b` + monthRe + `\b`)

	deadlineKeyRe = regexp.MustCompile(`(?i)(deadline|apply\s+(?:by|before|until|on\s+or\s+before)|clos(?:es|ing)(?:\s+date)?|last\s+(?:date|day)|due\s+(?:date|by)?|no\s+later\s+than|until|till|applications?\s+(?:end|close)s?|submit\s+(?:by|before)|register\s+(?:by|before)|registration\s+(?:closes|ends|deadline)|የመጨረሻ\s*ቀን|እስከ)`)
)

// deadlineWindow is how far after a deadline keyword a date may appear.
const deadlineWindow = 80

// mentionsDate reports whether text contains anything that looks like a
// date: a digit, or a month name.
func mentionsDate(text string) bool {
	if strings.ContainsAny(text, "0123456789") {
		return true
	}
	return monthWordRe.MatchString(text)
}

// FindDeadline returns the first date that closely follows a deadline
// keyword, or nil. A date with no year takes the year that puts it nearest
// after the post date. Dates whose year looks like the Ethiopian calendar
// (several years behind) are not converted; they return nil rather than a
// wrong date.
func FindDeadline(text string, posted time.Time) *time.Time {
	for _, loc := range deadlineKeyRe.FindAllStringIndex(text, -1) {
		end := min(loc[1]+deadlineWindow, len(text))
		if d := firstDate(text[loc[1]:end], posted); d != nil {
			return d
		}
	}
	return nil
}

type match struct {
	at int
	t  *time.Time
}

// firstDate returns the earliest-positioned parseable date in s.
func firstDate(s string, posted time.Time) *time.Time {
	var best *match
	consider := func(at int, t *time.Time) {
		if t != nil && (best == nil || at < best.at) {
			best = &match{at, t}
		}
	}
	for _, m := range isoRe.FindAllStringSubmatchIndex(s, -1) {
		y, mo, d := atoi(s, m, 1), atoi(s, m, 2), atoi(s, m, 3)
		consider(m[0], mkDate(y, mo, d, posted))
	}
	for _, m := range numRe.FindAllStringSubmatchIndex(s, -1) {
		d, mo, y := atoi(s, m, 1), atoi(s, m, 2), atoi(s, m, 3)
		if y < 100 {
			y += 2000
		}
		consider(m[0], mkDate(y, mo, d, posted))
	}
	for _, m := range dmyRe.FindAllStringSubmatchIndex(s, -1) {
		d := atoi(s, m, 1)
		mo := int(months[strings.ToLower(s[m[4]:m[5]])])
		consider(m[0], mkDate(atoi(s, m, 3), mo, d, posted))
	}
	for _, m := range mdyRe.FindAllStringSubmatchIndex(s, -1) {
		mo := int(months[strings.ToLower(s[m[2]:m[3]])])
		consider(m[0], mkDate(atoi(s, m, 3), mo, atoi(s, m, 2), posted))
	}
	if best == nil {
		return nil
	}
	return best.t
}

func atoi(s string, m []int, group int) int {
	if m[2*group] < 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[m[2*group]:m[2*group+1]])
	return n
}

// mkDate validates a calendar date. year 0 means "not written".
func mkDate(year, month, day int, posted time.Time) *time.Time {
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return nil
	}
	posted = posted.UTC()
	if year == 0 {
		year = posted.Year()
		// "30 Dec" in a January post means last month only if very recent;
		// otherwise it is next year's date.
		if time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC).Before(posted.AddDate(0, 0, -7)) {
			year++
		}
	}
	// Ethiopian-calendar years run 7-8 behind; do not misread them.
	if year < posted.Year()-1 || year > posted.Year()+2 {
		return nil
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day { // e.g. 31 June rolled into July
		return nil
	}
	return &t
}
