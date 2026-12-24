package classify

import (
	"context"
	"testing"
	"time"
)

var posted = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

func date(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}

func TestFindDeadline(t *testing.T) {
	tests := []struct {
		text string
		want *time.Time
	}{
		{"Deadline: 30 December 2026", date(2026, 12, 30)},
		{"Apply by Dec 30, 2026.", date(2026, 12, 30)},
		{"Closing date: 05/01/2027", date(2027, 1, 5)},
		{"Last date of application 2027-01-15", date(2027, 1, 15)},
		{"Apply before 10th January", date(2027, 1, 10)}, // no year: next occurrence
		{"Deadline: 28 Dec", date(2026, 12, 28)},         // no year, same year
		{"Deadline: 20 December", date(2026, 12, 20)},    // a few days ago: still this year
		{"Deadline 30/04/2019", nil},                     // Ethiopian-calendar year: not converted
		{"Founded on 12 March 2020. Join us!", nil},      // a date, but not a deadline
		{"No deadline. Call 0911223344", nil},            // digits but no date
		{"Deadline: 31 June 2027", nil},                  // impossible date
		{"የመጨረሻ ቀን: 15/01/2027", date(2027, 1, 15)},      // Amharic keyword, Gregorian date
		{"Interviews on 2 Jan. Deadline: 29 Dec 2026", date(2026, 12, 29)},
		{"Register by Jan 3, 2027. Limited seats!", date(2027, 1, 3)}, // found by the live test
		{"Registration closes on 4 January 2027", date(2027, 1, 4)},
	}
	for _, tt := range tests {
		got := FindDeadline(tt.text, posted)
		if (got == nil) != (tt.want == nil) || (got != nil && !got.Equal(*tt.want)) {
			t.Errorf("FindDeadline(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestRulesClassify(t *testing.T) {
	tests := []struct {
		text     string
		wantType string
		wantLoc  string
	}{
		{"Backend developer internship at Kifiya, Addis Ababa. We are hiring interns! Deadline: 30 Dec 2026", Internship, "Addis Ababa"},
		{"Vacancy: Accountant, full-time, Hawassa. Salary negotiable.", Job, "Hawassa"},
		{"Fully funded Master's scholarship in Germany", Scholarship, ""},
		{"Join our free Python bootcamp and hackathon this weekend. Remote.", Event, "Remote"},
		{"Happy holidays from our team!", Other, ""},
		{"We need an experienced sales person in Bole. Send your CV to hr@example.com", Job, ""}, // found by the live test
		{"ክፍት የስራ ቦታ: የሂሳብ ባለሙያ አዲስ አበባ", Job, "አዲስ አበባ"},
		{"የስራ ልምምድ ዕድል ለተመራቂ ተማሪዎች", Internship, ""},
	}
	for _, tt := range tests {
		r, err := Rules{}.Classify(context.Background(), Input{Text: tt.text, PostedAt: posted})
		if err != nil {
			t.Fatal(err)
		}
		if r.Type != tt.wantType || r.Location != tt.wantLoc {
			t.Errorf("%q: got type=%s loc=%q, want type=%s loc=%q", tt.text, r.Type, r.Location, tt.wantType, tt.wantLoc)
		}
		if r.Confidence <= 0 || r.Confidence >= 1 || r.Classifier != "rules" || r.Title == "" {
			t.Errorf("%q: bad result %+v", tt.text, r)
		}
	}
}

func TestRulesDeadlineOnlyForOpportunities(t *testing.T) {
	r, _ := Rules{}.Classify(context.Background(), Input{Text: "Deadline: 30 Dec 2026", PostedAt: posted})
	if r.Type != Other || r.Deadline != nil {
		t.Fatalf("got %+v", r)
	}
	r, _ = Rules{}.Classify(context.Background(), Input{Text: "Internship. Deadline: 30 Dec 2026", PostedAt: posted})
	if r.Deadline == nil || !r.Deadline.Equal(*date(2026, 12, 30)) {
		t.Fatalf("got %+v", r.Deadline)
	}
}

func TestValidate(t *testing.T) {
	in := Input{Text: "Job at X\nApply now", PostedAt: posted}
	r := Validate(Result{Type: "JOB ", Confidence: 7, Deadline: date(2026, 12, 30)}, in)
	if r.Type != Job || r.Confidence != 1 || r.Title != "Job at X" {
		t.Errorf("normalize: %+v", r)
	}
	if r.Deadline != nil {
		t.Error("deadline kept although the post contains no date")
	}
	if r := Validate(Result{Type: "spam"}, in); r.Type != Other {
		t.Errorf("unknown type: got %s", r.Type)
	}
	in2 := Input{Text: "Job. Deadline 5 Jan", PostedAt: posted}
	if r := Validate(Result{Type: Job, Deadline: date(2031, 1, 5)}, in2); r.Deadline != nil {
		t.Error("deadline years away kept")
	}
	if r := Validate(Result{Type: Job, Deadline: date(2027, 1, 5)}, in2); r.Deadline == nil {
		t.Error("plausible deadline dropped")
	}
}
