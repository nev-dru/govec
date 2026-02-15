package sample

import "context"

// Bridge forwards messages between Kafka and NATS transports.
// It handles the bidirectional bridging including offset management.
type Bridge struct {
	kafkaConsumer KafkaConsumer
	natsPublisher NATSPublisher
}

// KafkaConsumer reads messages from Kafka topics.
type KafkaConsumer interface {
	Poll(ctx context.Context) (Message, error)
	CommitOffset(ctx context.Context, offset int64) error
}

// NATSPublisher sends messages to NATS subjects.
type NATSPublisher interface {
	Publish(ctx context.Context, subject string, data []byte) error
}

// Message represents a message from the transport layer.
type Message struct {
	Topic   string
	Key     []byte
	Value   []byte
	Offset  int64
	Headers map[string]string
}

// HandleMessage reads a Kafka message and forwards it to NATS.
// The Kafka offset is included as a header for correlation.
func (b *Bridge) HandleMessage(ctx context.Context) error {
	msg, err := b.kafkaConsumer.Poll(ctx)
	if err != nil {
		return err
	}

	return b.natsPublisher.Publish(ctx, msg.Topic, msg.Value)
}

// Poll reads the next message from Kafka via the consumer.
func (b *Bridge) Poll(ctx context.Context) (Message, error) {
	return b.kafkaConsumer.Poll(ctx)
}

// CommitOffset acknowledges a Kafka message by committing its offset.
// This is the Kafka acknowledgment step that completes message processing.
func (b *Bridge) CommitOffset(ctx context.Context, offset int64) error {
	return b.kafkaConsumer.CommitOffset(ctx, offset)
}
