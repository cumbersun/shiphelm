package contextsync

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/segmentio/kafka-go"
)

const (
	kafkaClientID        = "gateai-aicp-backend-context-sync"
	kafkaMaxMessageBytes = 1 << 20
)

// Message is the transport-neutral unit emitted by the Context sync worker.
// Value is a Data Platform envelope; Key preserves per-source Kafka ordering.
type Message struct {
	Key   []byte
	Value []byte
}

type Publisher interface {
	Publish(context.Context, Message) error
	Close() error
}

type KafkaPublisher struct {
	topic     string
	writer    *kafka.Writer
	transport *kafka.Transport
	closed    atomic.Bool
	close     sync.Once
}

func NewKafkaPublisher(brokers []string, topic string) (*KafkaPublisher, error) {
	if len(brokers) == 0 {
		return nil, fmt.Errorf("Context sync Kafka brokers are required")
	}
	cleaned := make([]string, 0, len(brokers))
	for _, broker := range brokers {
		broker = strings.TrimSpace(broker)
		if broker == "" {
			return nil, fmt.Errorf("Context sync Kafka broker cannot be empty")
		}
		cleaned = append(cleaned, broker)
	}
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return nil, fmt.Errorf("Context sync Kafka topic is required")
	}
	transport := &kafka.Transport{ClientID: kafkaClientID}
	return &KafkaPublisher{
		topic:     topic,
		transport: transport,
		writer: &kafka.Writer{
			Addr:                   kafka.TCP(cleaned...),
			Balancer:               &kafka.Hash{},
			MaxAttempts:            5,
			BatchBytes:             kafkaMaxMessageBytes,
			BatchTimeout:           10 * time.Millisecond,
			ReadTimeout:            10 * time.Second,
			WriteTimeout:           10 * time.Second,
			RequiredAcks:           kafka.RequireAll,
			Async:                  false,
			AllowAutoTopicCreation: false,
			Transport:              transport,
		},
	}, nil
}

func (p *KafkaPublisher) Publish(ctx context.Context, message Message) error {
	if p == nil || p.writer == nil {
		return fmt.Errorf("Context sync Kafka publisher is not initialized")
	}
	if p.closed.Load() {
		return fmt.Errorf("Context sync Kafka publisher is closed")
	}
	if len(message.Key) == 0 || len(message.Value) == 0 {
		return fmt.Errorf("Context sync Kafka key and value are required")
	}
	if err := p.writer.WriteMessages(ctx, kafka.Message{
		Topic: p.topic,
		Key:   append([]byte(nil), message.Key...),
		Value: append([]byte(nil), message.Value...),
	}); err != nil {
		return fmt.Errorf("publish Context sync Kafka message: %w", err)
	}
	return nil
}

func (p *KafkaPublisher) Close() error {
	if p == nil || p.writer == nil {
		return nil
	}
	var closeErr error
	p.close.Do(func() {
		p.closed.Store(true)
		closeErr = p.writer.Close()
		if p.transport != nil {
			p.transport.CloseIdleConnections()
		}
	})
	return closeErr
}
