package producer

import (
	"context"
	"strings"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
	"github.com/segmentio/kafka-go"
)

// writer is the subset of *kafka.Writer the producer uses; it is the test seam for a fake broker.
type writer interface {
	WriteMessages(ctx context.Context, msgs ...kafka.Message) error
	Close() error
}

type impl struct {
	writer writer
	topic  string
}

// New initializes a Kafka producer implementing the Producer interface.
func New(cfg Config, opts ...Option) (Producer, error) {
	if len(cfg.Brokers) == 0 {
		return nil, stderr.NewValidation("kafka producer configuration invalid").
			WithDetails(stderr.FieldError{Field: "brokers", Message: "brokers list cannot be empty", Tag: "required"})
	}
	if strings.TrimSpace(cfg.Topic) == "" {
		return nil, stderr.NewValidation("kafka producer configuration invalid").
			WithDetails(stderr.FieldError{Field: "topic", Message: "topic cannot be empty", Tag: "required"})
	}

	cfg.applyDefaults()

	po := &options{
		balancer: &kafka.LeastBytes{},
		async:    cfg.Async,
	}
	for _, opt := range opts {
		opt(po)
	}

	writer := &kafka.Writer{
		Addr:         kafka.TCP(cfg.Brokers...),
		Topic:        cfg.Topic,
		Balancer:     po.balancer,
		BatchSize:    cfg.BatchSize,
		BatchTimeout: cfg.BatchTimeout,
		RequiredAcks: kafka.RequiredAcks(cfg.RequiredAcks),
		Async:        po.async,
	}

	if po.async {
		// Publish has returned by now, so the log is the only place where this failure shows.
		writer.Completion = func(msgs []kafka.Message, err error) {
			if err != nil {
				stdlog.Error("kafka async delivery failed", "topic", cfg.Topic, "messages", len(msgs), "error", err.Error())
			}
		}
	}

	return &impl{
		writer: writer,
		topic:  cfg.Topic,
	}, nil
}
