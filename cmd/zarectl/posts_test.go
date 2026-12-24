package main

import (
	"strings"
	"testing"
)

func TestEvaluate(t *testing.T) {
	csvText := strings.Join([]string{
		strings.Join(reviewHeader, ","),
		`1,l,t,,internship,,,,2026-12-30,0.9,groq,internship,2026-12-30,`, // all correct
		`2,l,t,,job,,,,,0.9,groq,internship,none,`,                        // type wrong
		`3,l,t,,job,,,,2027-01-05,0.9,groq,job,2027-01-06,`,               // deadline wrong
		`4,l,t,,event,,,,,0.9,groq,event,,`,                               // deadline not checked
		`5,l,t,,other,,,,,0.9,groq,,,`,                                    // not checked
	}, "\n")
	rep, err := evaluate(strings.NewReader(csvText))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Checked != 4 || rep.TypeOK != 3 || rep.DeadlineChecked != 3 || rep.DeadlineOK != 2 || rep.AllOK != 2 {
		t.Fatalf("got %+v", rep)
	}
	if rep.Confusion["job -> internship"] != 1 {
		t.Fatalf("confusion = %v", rep.Confusion)
	}
}
