package telegram

import "testing"

func TestPostLink(t *testing.T) {
	if got, want := PostLink(-1001234567890, "jobs_et", 42), "https://t.me/jobs_et/42"; got != want {
		t.Errorf("public: got %q, want %q", got, want)
	}
	if got, want := PostLink(-1001234567890, "", 42), "https://t.me/c/1234567890/42"; got != want {
		t.Errorf("private: got %q, want %q", got, want)
	}
}

func TestMessageBody(t *testing.T) {
	if got := (&Message{Text: "t", Caption: "c"}).Body(); got != "t" {
		t.Errorf("got %q, want text", got)
	}
	if got := (&Message{Caption: "c"}).Body(); got != "c" {
		t.Errorf("got %q, want caption", got)
	}
}

func TestEditedAtFallsBackToDate(t *testing.T) {
	m := &Message{Date: 100}
	if !m.EditedAt().Equal(m.PostedAt()) {
		t.Error("EditedAt should equal PostedAt when edit_date is missing")
	}
}
