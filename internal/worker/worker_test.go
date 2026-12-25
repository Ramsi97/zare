package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Ramsi97/zare/internal/queue"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
)

type fakeStore struct {
	joined, left []int64
	posts, edits []store.Post
	err          error
}

func (f *fakeStore) ChannelJoined(_ context.Context, c store.ChannelInfo, _ time.Time) error {
	f.joined = append(f.joined, c.TelegramID)
	return f.err
}
func (f *fakeStore) ChannelLeft(_ context.Context, id int64) error {
	f.left = append(f.left, id)
	return f.err
}
func (f *fakeStore) RefreshChannelInfo(context.Context, store.ChannelInfo) error { return f.err }
func (f *fakeStore) SavePost(_ context.Context, p store.Post) (bool, error) {
	f.posts = append(f.posts, p)
	return true, f.err
}
func (f *fakeStore) SaveEdit(_ context.Context, p store.Post) (bool, error) {
	f.edits = append(f.edits, p)
	return true, f.err
}

func newWorker(s *fakeStore) *Worker {
	return &Worker{Store: s, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func handle(t *testing.T, w *Worker, payload string) error {
	t.Helper()
	return w.Handle(context.Background(), queue.Message{ID: "1-0", Payload: []byte(payload)})
}

func TestChannelPost(t *testing.T) {
	s := &fakeStore{}
	err := handle(t, newWorker(s), `{"update_id":1,"channel_post":{"message_id":5,"date":1766563200,
		"chat":{"id":-1001,"type":"channel","title":"Jobs"},"text":"Backend intern"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.posts) != 1 || s.posts[0].MessageID != 5 || s.posts[0].Text != "Backend intern" || s.posts[0].EditedAt != nil {
		t.Fatalf("unexpected posts: %+v", s.posts)
	}
}

func TestCaptionUsedAndEmptySkipped(t *testing.T) {
	s := &fakeStore{}
	w := newWorker(s)
	_ = handle(t, w, `{"update_id":1,"channel_post":{"message_id":1,"date":1,"chat":{"id":-1,"type":"channel"},"caption":"Poster text"}}`)
	_ = handle(t, w, `{"update_id":2,"channel_post":{"message_id":2,"date":1,"chat":{"id":-1,"type":"channel"}}}`)
	if len(s.posts) != 1 || s.posts[0].Text != "Poster text" {
		t.Fatalf("unexpected posts: %+v", s.posts)
	}
}

func TestEditedPost(t *testing.T) {
	s := &fakeStore{}
	_ = handle(t, newWorker(s), `{"update_id":1,"edited_channel_post":{"message_id":5,"date":100,"edit_date":200,
		"chat":{"id":-1,"type":"channel"},"text":"fixed"}}`)
	if len(s.edits) != 1 || s.edits[0].EditedAt == nil || s.edits[0].EditedAt.Unix() != 200 {
		t.Fatalf("unexpected edits: %+v", s.edits)
	}
}

func TestMembership(t *testing.T) {
	s := &fakeStore{}
	w := newWorker(s)
	_ = handle(t, w, `{"update_id":1,"my_chat_member":{"chat":{"id":-7,"type":"channel"},"date":1,
		"old_chat_member":{"status":"left"},"new_chat_member":{"status":"administrator"}}}`)
	_ = handle(t, w, `{"update_id":2,"my_chat_member":{"chat":{"id":-7,"type":"channel"},"date":2,
		"old_chat_member":{"status":"administrator"},"new_chat_member":{"status":"administrator"}}}`)
	_ = handle(t, w, `{"update_id":3,"my_chat_member":{"chat":{"id":-7,"type":"channel"},"date":3,
		"old_chat_member":{"status":"administrator"},"new_chat_member":{"status":"kicked"}}}`)
	_ = handle(t, w, `{"update_id":4,"my_chat_member":{"chat":{"id":-8,"type":"group"},"date":3,
		"old_chat_member":{"status":"left"},"new_chat_member":{"status":"member"}}}`)
	if len(s.joined) != 1 || len(s.left) != 1 {
		t.Fatalf("joined=%v left=%v, want one each", s.joined, s.left)
	}
}

func TestErrors(t *testing.T) {
	if err := handle(t, newWorker(&fakeStore{}), `{bad`); !errors.Is(err, queue.ErrPermanent) {
		t.Errorf("malformed payload: got %v, want ErrPermanent", err)
	}
	s := &fakeStore{err: errors.New("db down")}
	err := handle(t, newWorker(s), `{"update_id":1,"channel_post":{"message_id":1,"date":1,"chat":{"id":-1,"type":"channel"},"text":"x"}}`)
	if err == nil || errors.Is(err, queue.ErrPermanent) {
		t.Errorf("db error should be retryable, got %v", err)
	}
}

type fakeBot struct {
	calls int
	err   error
}

func (f *fakeBot) Handle(context.Context, telegram.Update) error {
	f.calls++
	return f.err
}

func TestStudentUpdatesGoToBot(t *testing.T) {
	b := &fakeBot{}
	w := newWorker(&fakeStore{})
	w.Bot = b
	_ = handle(t, w, `{"update_id":1,"message":{"message_id":1,"date":1,"chat":{"id":5,"type":"private"},"from":{"id":5},"text":"/start"}}`)
	_ = handle(t, w, `{"update_id":2,"callback_query":{"id":"x","from":{"id":5},"data":"consent:yes"}}`)
	if b.calls != 2 {
		t.Fatalf("bot calls = %d, want 2", b.calls)
	}
	// Bot errors are not retried, so a student never gets a repeated reply.
	b.err = errors.New("telegram down")
	if err := handle(t, w, `{"update_id":3,"message":{"message_id":1,"date":1,"chat":{"id":5,"type":"private"},"from":{"id":5},"text":"hi"}}`); !errors.Is(err, queue.ErrPermanent) {
		t.Fatalf("got %v, want ErrPermanent", err)
	}
	// Without a bot token, student messages are ignored.
	if err := handle(t, newWorker(&fakeStore{}), `{"update_id":4,"message":{"message_id":1,"date":1,"chat":{"id":5,"type":"private"},"text":"hi"}}`); err != nil {
		t.Fatal(err)
	}
}
