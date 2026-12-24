// Package queue moves raw Telegram updates from the ingest service to workers
// through a Redis Stream with a consumer group, so an update is not lost if a
// worker stops before finishing it.
package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	DefaultStream = "zare:updates"
	DefaultGroup  = "workers"
	maxLen        = 100_000 // approximate cap; processed entries are kept for a while for debugging
)

// Publisher appends updates to the stream.
type Publisher interface {
	Publish(ctx context.Context, updateID int64, payload []byte) error
}

type RedisPublisher struct {
	RDB    *redis.Client
	Stream string
}

func (p *RedisPublisher) Publish(ctx context.Context, updateID int64, payload []byte) error {
	return p.RDB.XAdd(ctx, &redis.XAddArgs{
		Stream: p.Stream,
		MaxLen: maxLen,
		Approx: true,
		Values: map[string]any{"update_id": updateID, "payload": payload},
	}).Err()
}

// Message is one stream entry delivered to a handler.
type Message struct {
	ID      string
	Payload []byte
}

// ErrPermanent marks a handler failure that retrying will not fix (for
// example malformed JSON). Such messages are acknowledged and dropped.
var ErrPermanent = errors.New("permanent failure")

// Handler processes one message. Returning nil or an error wrapping
// ErrPermanent acknowledges it; any other error leaves it pending so it is
// redelivered after ClaimIdle.
type Handler func(ctx context.Context, m Message) error

type Consumer struct {
	RDB       *redis.Client
	Stream    string
	Group     string
	Name      string        // unique per worker process
	ClaimIdle time.Duration // pending entries idle this long are re-claimed and retried
	Block     time.Duration
	Batch     int64
	Log       *slog.Logger
}

// EnsureGroup creates the stream and consumer group if they do not exist.
// A new group starts from the beginning of the stream so nothing already
// queued is skipped.
func (c *Consumer) EnsureGroup(ctx context.Context) error {
	err := c.RDB.XGroupCreateMkStream(ctx, c.Stream, c.Group, "0").Err()
	if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("create consumer group: %w", err)
	}
	return nil
}

// Run consumes until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context, h Handler) error {
	if err := c.EnsureGroup(ctx); err != nil {
		return err
	}
	claimStart := "0-0"
	for ctx.Err() == nil {
		// 1. Retry entries that have been pending too long: ones this worker
		//    failed on, or ones a stopped worker never acknowledged.
		msgs, next, err := c.RDB.XAutoClaim(ctx, &redis.XAutoClaimArgs{
			Stream: c.Stream, Group: c.Group, Consumer: c.Name,
			MinIdle: c.ClaimIdle, Start: claimStart, Count: c.Batch,
		}).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			if c.sleepOnError(ctx, "autoclaim", err) {
				continue
			}
			break
		}
		claimStart = next
		if claimStart == "" {
			claimStart = "0-0"
		}
		c.handleAll(ctx, h, msgs)

		// 2. Read new entries.
		streams, err := c.RDB.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: c.Group, Consumer: c.Name, Streams: []string{c.Stream, ">"},
			Count: c.Batch, Block: c.Block,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue // block timed out with nothing new
			}
			if c.sleepOnError(ctx, "readgroup", err) {
				continue
			}
			break
		}
		for _, s := range streams {
			c.handleAll(ctx, h, s.Messages)
		}
	}
	return ctx.Err()
}

func (c *Consumer) handleAll(ctx context.Context, h Handler, msgs []redis.XMessage) {
	for _, xm := range msgs {
		payload, _ := xm.Values["payload"].(string)
		err := h(ctx, Message{ID: xm.ID, Payload: []byte(payload)})
		switch {
		case err == nil:
		case errors.Is(err, ErrPermanent):
			c.Log.Warn("dropping message", "id", xm.ID, "err", err)
		default:
			c.Log.Error("message failed; will retry", "id", xm.ID, "err", err)
			continue // leave pending
		}
		if err := c.RDB.XAck(ctx, c.Stream, c.Group, xm.ID).Err(); err != nil {
			c.Log.Error("ack failed", "id", xm.ID, "err", err)
		}
	}
}

// sleepOnError logs and waits briefly. It returns false if ctx was cancelled.
func (c *Consumer) sleepOnError(ctx context.Context, op string, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	c.Log.Error("redis error", "op", op, "err", err)
	select {
	case <-ctx.Done():
		return false
	case <-time.After(2 * time.Second):
		return true
	}
}
