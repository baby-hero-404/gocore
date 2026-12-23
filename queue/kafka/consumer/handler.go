package consumer

import "context"

// Handler is a callback function invoked for each consumed Kafka message.
// If Handler returns nil, the consumer automatically commits the message offset.
// If Handler returns an error, the same message is handled again after a delay, so Handler must tolerate
// repeats. To give up on a message, store or publish it elsewhere (a dead-letter topic) and return nil.
type Handler func(ctx context.Context, msg Message) error
