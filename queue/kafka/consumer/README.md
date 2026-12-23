# Kafka Consumer Package

Production-ready Kafka consumer group reader for Go microservices powered by `segmentio/kafka-go`.

## Features
- **Decoupled Message Struct**: Exposes `consumer.Message` with JSON unmarshaling helper.
- **Handler-Driven Worker**: `Subscribe(ctx, handler)` auto-commits offsets on success (`return nil`) and handles the same message again on error, see [Failed messages](#failed-messages).
- **Manual Offset Control**: `FetchMessage` and `CommitMessages` available for advanced manual commit patterns.
- **Pre-built `consumermock.Consumer`**: Fast in-memory mock for testing business event handlers without Kafka containers.

## Usage

```go
package main

import (
	"context"
	"log"

	"github.com/baby-hero-404/gocore/queue/kafka/consumer"
)

func main() {
	c, err := consumer.New(consumer.Config{
		Brokers: []string{"localhost:9092"},
		Topic:   "user-events",
		GroupID: "notification-service",
	})
	if err != nil {
		log.Fatalf("failed to create consumer: %v", err)
	}
	defer c.Close()

	log.Println("Listening for events...")
	err = c.Subscribe(context.Background(), func(ctx context.Context, msg consumer.Message) error {
		log.Printf("Received message [key=%s, offset=%d]: %s\n", string(msg.Key), msg.Offset, string(msg.Value))
		return nil
	})
	if err != nil {
		log.Fatalf("consumer loop error: %v", err)
	}
}
```

## Failed messages

A Kafka commit covers every earlier offset of the partition, so `Subscribe` never moves past a message whose handler returned an error. It logs the error and calls the handler with the same message again after 200ms, then after twice the previous delay up to 30s, until the handler returns nil or the context ends.

- The handler can see a message more than once, so make it idempotent.
- While a message is retried, this consumer handles nothing else, including its other partitions.
- A message that can never succeed blocks the consumer. Detect it in the handler, publish it to a dead-letter topic (or store it), and return nil:

```go
err = c.Subscribe(ctx, func(ctx context.Context, msg consumer.Message) error {
	var event UserEvent
	if err := msg.BindJSON(&event); err != nil {
		return deadLetters.Publish(ctx, msg.Key, msg.Value) // nil once stored, so the offset is committed
	}
	return handle(ctx, event)
})
```

Call `Subscribe` once per `Consumer`; for parallel work create more consumers in the group. After its context ended during a retry, create a new `Consumer` to get that message again. With `FetchMessage` and `CommitMessages` the same rule is yours to keep: do not commit a later offset of a partition before the earlier ones are done.
