package match

import (
	"slices"
	"testing"
)

func TestFieldsIn(t *testing.T) {
	tests := []struct {
		text string
		want []string
	}{
		{"Backend Developer Intern at Kifiya", []string{"it"}},
		{"Junior Accountant, Dashen Bank", []string{"business"}},
		{"Software developer at a commercial bank, accounting background a plus", []string{"it", "business"}},
		{"Civil engineering graduates wanted", []string{"engineering"}},
		{"Clinical nurse, Black Lion hospital", []string{"health"}},
		{"Fully funded Master's scholarship, open to all fields of study", nil},
		// Generic phrases must not label a post with a field.
		{"Driver wanted. Good communication skills. Health insurance provided. Nice work environment.", nil},
		{"Scholarship for higher education with financial support", nil},
		{"We will review it and contact you", nil}, // the word "it" is not IT
		{"ክፍት የስራ ቦታ: የሂሳብ ባለሙያ", []string{"business"}},
	}
	for _, tt := range tests {
		if got := FieldsIn(tt.text); !slices.Equal(got, tt.want) {
			t.Errorf("FieldsIn(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestMatches(t *testing.T) {
	itAddis := Interest{Types: []string{"internship", "job"}, Field: "it", Location: "addis"}
	tests := []struct {
		name string
		in   Interest
		o    Opportunity
		want bool
	}{
		{"exact fit", itAddis, Opportunity{Type: "internship", Title: "Backend Developer Intern", Location: "Addis Ababa"}, true},
		{"type not followed", itAddis, Opportunity{Type: "scholarship", Title: "Software scholarship"}, false},
		{"other field", itAddis, Opportunity{Type: "job", Title: "Accountant", Location: "Addis Ababa"}, false},
		{"field not named suits everyone", itAddis, Opportunity{Type: "job", Title: "Graduate trainee", Location: "Addis Ababa"}, true},
		{"other city", itAddis, Opportunity{Type: "job", Title: "Python developer", Location: "Hawassa"}, false},
		{"unknown location suits everyone", itAddis, Opportunity{Type: "job", Title: "Python developer"}, true},
		{"remote suits everyone", itAddis, Opportunity{Type: "job", Title: "React developer", Location: "Remote"}, true},
		{"amharic city", itAddis, Opportunity{Type: "job", Title: "Software developer", Location: "አዲስ አበባ"}, true},
		{"field from post text", itAddis, Opportunity{Type: "job", Title: "Officer", Text: "Requirements: BSc in Computer Science, Python", Location: "Addis"}, true},
		{"scholarship skips location", Interest{Types: []string{"scholarship"}, Field: "any", Location: "adama"},
			Opportunity{Type: "scholarship", Title: "DAAD", Location: "Germany"}, true},
		{"remote-only user", Interest{Types: []string{"job"}, Field: "any", Location: "remote"},
			Opportunity{Type: "job", Title: "x", Location: "Addis Ababa"}, false},
		{"any field any place", Interest{Types: []string{"event"}, Field: "any", Location: "any"},
			Opportunity{Type: "event", Title: "Civil engineering workshop", Location: "Mekelle"}, true},
	}
	for _, tt := range tests {
		if got := Matches(tt.in, tt.o); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestMatchesAny(t *testing.T) {
	ins := []Interest{
		{Types: []string{"job"}, Field: "business", Location: "any"},
		{Types: []string{"internship"}, Field: "it", Location: "any"},
	}
	if !MatchesAny(ins, Opportunity{Type: "internship", Title: "Data analyst intern"}) {
		t.Error("second interest should match")
	}
	if MatchesAny(ins, Opportunity{Type: "internship", Title: "Accounting intern"}) {
		t.Error("no interest should match")
	}
}
