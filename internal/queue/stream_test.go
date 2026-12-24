package queue

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func newRedis(t *testing.T) (*redis.Client, string) {
	t.Helper()
	url := os.Getenv("ZARE_TEST_REDIS_URL")
	if url == "" {
		t.Skip("ZARE_TEST_REDIS_URL not set")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opts)
	stream := fmt.Sprintf("zare:test:%d", time.Now().UnixNano())
	t.Cleanup(func() {
		rdb.Del(context.Background(), stream)
		rdb.Close()
	})
	return rdb, stream
}

// TestRetryAndPermanent checks that a transient failure is redelivered and
// a permanent one is acknowledged and dropped.
func TestRetryAndPermanent(t *testing.T) {
	rdb, stream := newRedis(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pub := &RedisPublisher{RDB: rdb, Stream: stream}
	for i, p := range []string{"ok", "flaky", "bad"} {
		if err := pub.Publish(ctx, int64(i+1), []byte(p)); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	seen := map[string]int{}
	done := make(chan struct{})
	c := &Consumer{
		RDB: rdb, Stream: stream, Group: "g", Name: "c1",
		ClaimIdle: 200 * time.Millisecond, Block: 100 * time.Millisecond, Batch: 10,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	go c.Run(ctx, func(_ context.Context, m Message) error { //nolint:errcheck
		mu.Lock()
		defer mu.Unlock()
		p := string(m.Payload)
		seen[p]++
		switch {
		case p == "bad":
			return fmt.Errorf("%w: nope", ErrPermanent)
		case p == "flaky" && seen[p] == 1:
			return errors.New("transient")
		}
		if seen["ok"] >= 1 && seen["flaky"] >= 2 {
			select {
			case <-done:
			default:
				close(done)
			}
		}
		return nil
	})

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatalf("timed out; seen=%v", seen)
	}
	// Give the final ack a moment, then check nothing is left pending.
	deadline := time.Now().Add(2 * time.Second)
	for {
		pending, err := rdb.XPending(ctx, stream, "g").Result()
		if err != nil {
			t.Fatal(err)
		}
		if pending.Count == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending = %d, want 0", pending.Count)
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if seen["bad"] != 1 || seen["ok"] != 1 || seen["flaky"] != 2 {
		t.Fatalf("deliveries = %v, want ok:1 flaky:2 bad:1", seen)
	}
}
