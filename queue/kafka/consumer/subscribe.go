package consumer

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
)

const (
	defaultRetryBackoff = 200 * time.Millisecond
	maxRetryBackoff     = 30 * time.Second
)

// Subscribe starts an automated consume loop invoking handler for each message.
// Auto-commits offset when handler returns nil.
//
// When handler returns an error, the same message is handled again after a growing delay (200ms up to 30s)
// until handler returns nil or ctx ends. A Kafka commit covers every earlier offset of the partition, so
// moving on would lose the failed message. While it is retried this consumer handles nothing else;
// to give up on a message, store or publish it elsewhere and return nil.
//
// Call Subscribe once per Consumer. Concurrent calls could commit past each other's failed messages, and
// a later call continues after the message that was being retried; a new Consumer gets it again.
func (c *impl) Subscribe(ctx context.Context, handler Handler) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		raw, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				return nil
			}
			return stderr.Wrap(stderr.CodeUnavailable, err, "kafka subscriber fetch failed")
		}

		msg := fromKafkaMessage(raw)
		if err := c.handleUntilDone(ctx, handler, msg); err != nil {
			return err
		}

		if err := c.reader.CommitMessages(ctx, raw); err != nil {
			stdlog.WithContext(ctx).Error("kafka auto-commit failed",
				"topic", msg.Topic,
				"offset", msg.Offset,
				"error", err.Error(),
			)
		}
	}
}

// handleUntilDone calls handler until it returns nil. It fails only with the error of an ended ctx.
func (c *impl) handleUntilDone(ctx context.Context, handler Handler, msg Message) error {
	backoff := c.retryBackoff
	for attempt := 1; ; attempt++ {
		err := handler(ctx, msg)
		if err == nil {
			return nil
		}
		stdlog.WithContext(ctx).Error("kafka message handler failed",
			"topic", msg.Topic,
			"partition", msg.Partition,
			"offset", msg.Offset,
			"attempt", attempt,
			"retry_in", backoff.String(),
			"error", err.Error(),
		)

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff = min(backoff*2, maxRetryBackoff)
	}
}
