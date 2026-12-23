package consumer

import (
	"context"
	"strings"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/segmentio/kafka-go"
)

// reader is the subset of *kafka.Reader the consumer uses; it is the test seam for a fake broker.
type reader interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
	Close() error
}

type impl struct {
	reader       reader
	topic        string
	retryBackoff time.Duration // first delay before a failed message is handled again
}

// New initializes a Kafka consumer group reader implementing the Consumer interface.
func New(cfg Config, opts ...Option) (Consumer, error) {
	if len(cfg.Brokers) == 0 {
		return nil, stderr.NewValidation("kafka consumer configuration invalid").
			WithDetails(stderr.FieldError{Field: "brokers", Message: "brokers list cannot be empty", Tag: "required"})
	}
	if strings.TrimSpace(cfg.Topic) == "" {
		return nil, stderr.NewValidation("kafka consumer configuration invalid").
			WithDetails(stderr.FieldError{Field: "topic", Message: "topic cannot be empty", Tag: "required"})
	}
	if strings.TrimSpace(cfg.GroupID) == "" {
		return nil, stderr.NewValidation("kafka consumer configuration invalid").
			WithDetails(stderr.FieldError{Field: "group_id", Message: "group_id cannot be empty", Tag: "required"})
	}

	cfg.applyDefaults()
	if cfg.MinBytes > cfg.MaxBytes { // kafka.NewReader panics on it
		return nil, stderr.NewValidation("kafka consumer configuration invalid").
			WithDetails(stderr.FieldError{Field: "min_bytes", Message: "min_bytes cannot be greater than max_bytes", Tag: "max"})
	}

	co := &options{
		startOffset: cfg.StartOffset,
	}
	for _, opt := range opts {
		opt(co)
	}

	if co.startOffset != kafka.FirstOffset && co.startOffset != kafka.LastOffset && co.startOffset != 0 { // kafka.NewReader panics on it
		return nil, stderr.NewValidation("kafka consumer configuration invalid").
			WithDetails(stderr.FieldError{Field: "start_offset", Message: "start_offset must be -2 (first) or -1 (last)", Tag: "oneof"})
	}

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:     cfg.Brokers,
		Topic:       cfg.Topic,
		GroupID:     cfg.GroupID,
		MinBytes:    cfg.MinBytes,
		MaxBytes:    cfg.MaxBytes,
		MaxWait:     cfg.MaxWait,
		StartOffset: co.startOffset,
	})

	return &impl{
		reader:       reader,
		topic:        cfg.Topic,
		retryBackoff: defaultRetryBackoff,
	}, nil
}
