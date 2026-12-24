package dedupe

import (
	"strings"
	"testing"
)

const original = `🚀 We are hiring! Backend Developer Intern at Kifiya, Addis Ababa.
Requirements: Go or Python, SQL, a final-year CS student or recent graduate.
Deadline: 30 December 2026. Apply via https://kifiya.example/jobs/123`

func TestNormalize(t *testing.T) {
	got := Normalize("Hello, WORLD!! 🚀 see https://x.y/z @channel — ሰላም።")
	if want := "hello world see ሰላም"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestExactRepostSameHash(t *testing.T) {
	repost := "We are HIRING!!  Backend Developer Intern at Kifiya, Addis Ababa. " +
		"Requirements: Go or Python, SQL, a final-year CS student or recent graduate. " +
		"Deadline: 30 December 2026. Apply via https://other.link/abc @addisjobs"
	a, b := Compute(original), Compute(repost)
	if a.Hash != b.Hash {
		t.Fatalf("formatting-only repost should hash the same\n%q\n%q", Normalize(original), Normalize(repost))
	}
}

func TestNearDuplicate(t *testing.T) {
	repost := original + "\n\nJoin @addisjobs for more opportunities every day"
	a, b := Compute(original), Compute(repost)
	if a.Hash == b.Hash {
		t.Fatal("expected different exact hashes")
	}
	if d := Distance(a.SimHash, b.SimHash); d > CandidateDistance {
		t.Fatalf("near-duplicate distance = %d, want <= %d", d, CandidateDistance)
	}
	if !IsNearDuplicate(original, repost) || !IsNearDuplicate(repost, original) {
		t.Fatal("repost with a footer should be a near-duplicate in both directions")
	}
}

func TestOneWordChangeIsNotDuplicate(t *testing.T) {
	for _, changed := range []string{
		strings.Replace(original, "Kifiya", "Safaricom", 1),
		strings.Replace(original, "30 December", "31 December", 1),
		strings.Replace(original, "Addis Ababa", "Adama", 1),
	} {
		if IsNearDuplicate(original, changed) {
			t.Errorf("one changed fact must not merge:\n%s", changed)
		}
	}
}

func TestShortTextIsNotNearDuplicate(t *testing.T) {
	if IsNearDuplicate("We are hiring! Apply now", original) {
		t.Fatal("a short generic text must not match a longer post")
	}
}

func TestDifferentPostsFar(t *testing.T) {
	other := `Fully funded Master's scholarship in Germany for Ethiopian students.
Covers tuition, living costs and travel. Open to all fields of study.
Applications close on 15 January 2027. Read more on the DAAD website.`
	if IsNearDuplicate(original, other) {
		t.Fatal("unrelated posts merged")
	}
}

func TestSameTemplateDifferentJobFar(t *testing.T) {
	// Channels often reuse a template; a different role and company must not
	// be merged.
	other := `🚀 We are hiring! Accountant at Dashen Bank, Hawassa.
Requirements: BA in Accounting, two years of experience, IFRS knowledge.
Deadline: 12 January 2027. Apply via https://dashen.example/careers`
	if IsNearDuplicate(original, other) {
		t.Fatal("different job in the same template merged")
	}
}
