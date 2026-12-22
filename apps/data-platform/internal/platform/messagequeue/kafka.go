package messagequeue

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
	kafkaClientID        = "gateai-aicp-data"
	kafkaDialTimeout     = 10 * time.Second
	kafkaFetchMaxWait    = time.Second
	kafkaMaxMessageBytes = 8 * 1024 * 1024
	kafkaReadinessTTL    = 5 * time.Second
)

type KafkaStreamConfig struct {
	Brokers []string
	Topic   string
	GroupID string
}

// KafkaStream uses FetchMessage plus synchronous CommitMessages. A stream must
// be owned by exactly one worker so offsets from the same partition cannot be
// committed out of processing order. Horizontal concurrency is achieved by
// creating multiple streams with the same consumer group.
type KafkaStream struct {
	config  KafkaStreamConfig
	reader  *kafka.Reader
	dialer  *kafka.Dialer
	ready   atomic.Bool
	readyAt atomic.Int64
	closed  atomic.Bool
	close   sync.Once
	readyMu sync.Mutex
}

func NewKafkaStream(cfg KafkaStreamConfig) (*KafkaStream, error) {
	if len(cfg.Brokers) == 0 {
		return nil, fmt.Errorf("Kafka brokers are required")
	}
	for _, broker := range cfg.Brokers {
		if strings.TrimSpace(broker) == "" {
			return nil, fmt.Errorf("Kafka broker cannot be empty")
		}
	}
	if strings.TrimSpace(cfg.Topic) == "" {
		return nil, fmt.Errorf("Kafka topic is required")
	}
	if strings.TrimSpace(cfg.GroupID) == "" {
		return nil, fmt.Errorf("Kafka consumer group is required")
	}
	dialer := &kafka.Dialer{ClientID: kafkaClientID, Timeout: kafkaDialTimeout, DualStack: true}
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:               append([]string(nil), cfg.Brokers...),
		GroupID:               cfg.GroupID,
		Topic:                 cfg.Topic,
		Dialer:                dialer,
		QueueCapacity:         1,
		MinBytes:              1,
		MaxBytes:              kafkaMaxMessageBytes,
		MaxWait:               kafkaFetchMaxWait,
		CommitInterval:        0,
		WatchPartitionChanges: true,
		StartOffset:           kafka.FirstOffset,
		MaxAttempts:           5,
	})
	return &KafkaStream{config: cfg, reader: reader, dialer: dialer}, nil
}

func (s *KafkaStream) Receive(ctx context.Context) (Delivery, error) {
	if s == nil || s.reader == nil {
		return Delivery{}, fmt.Errorf("Kafka stream is not initialized")
	}
	if s.closed.Load() {
		return Delivery{}, ErrStreamClosed
	}
	message, err := s.reader.FetchMessage(ctx)
	if err != nil {
		if s.closed.Load() {
			return Delivery{}, ErrStreamClosed
		}
		return Delivery{}, err
	}
	headers := make([]Header, len(message.Headers))
	for index, header := range message.Headers {
		headers[index] = Header{Key: header.Key, Value: append([]byte(nil), header.Value...)}
	}
	return NewDeliveryWithMetadata(
		message.Topic,
		message.Key,
		message.Value,
		headers,
		func() error { return s.reader.CommitMessages(ctx, message) },
		func(cause error) error { return cause },
	), nil
}

func (s *KafkaStream) Ready(ctx context.Context) error {
	if s == nil || s.reader == nil || s.dialer == nil {
		return fmt.Errorf("Kafka stream is not initialized")
	}
	if s.closed.Load() {
		return ErrStreamClosed
	}
	if readinessFresh(s.ready.Load(), s.readyAt.Load()) {
		return nil
	}
	s.readyMu.Lock()
	defer s.readyMu.Unlock()
	if readinessFresh(s.ready.Load(), s.readyAt.Load()) {
		return nil
	}
	if _, err := s.dialer.LookupPartitions(ctx, "tcp", s.config.Brokers[0], s.config.Topic); err != nil {
		s.ready.Store(false)
		s.readyAt.Store(0)
		return fmt.Errorf("lookup Kafka topic %q: %w", s.config.Topic, err)
	}
	s.readyAt.Store(time.Now().UnixNano())
	s.ready.Store(true)
	return nil
}

func (s *KafkaStream) Close() error {
	if s == nil || s.reader == nil {
		return nil
	}
	var closeErr error
	s.close.Do(func() {
		s.closed.Store(true)
		s.ready.Store(false)
		s.readyAt.Store(0)
		closeErr = s.reader.Close()
	})
	return closeErr
}

type KafkaProducer struct {
	brokers []string
	topics  []string
	writer  *kafka.Writer
	dialer  *kafka.Dialer
	ready   atomic.Bool
	readyAt atomic.Int64
	closed  atomic.Bool
	close   sync.Once
	readyMu sync.Mutex
}

func NewKafkaProducer(brokers []string, topics ...string) (*KafkaProducer, error) {
	if len(brokers) == 0 {
		return nil, fmt.Errorf("Kafka brokers are required")
	}
	for _, broker := range brokers {
		if strings.TrimSpace(broker) == "" {
			return nil, fmt.Errorf("Kafka broker cannot be empty")
		}
	}
	for _, topic := range topics {
		if strings.TrimSpace(topic) == "" {
			return nil, fmt.Errorf("Kafka producer topic cannot be empty")
		}
	}
	dialer := &kafka.Dialer{ClientID: kafkaClientID, Timeout: kafkaDialTimeout, DualStack: true}
	writer := &kafka.Writer{
		Addr:                   kafka.TCP(brokers...),
		Balancer:               &kafka.Hash{},
		MaxAttempts:            5,
		BatchBytes:             kafkaMaxMessageBytes,
		BatchTimeout:           10 * time.Millisecond,
		ReadTimeout:            10 * time.Second,
		WriteTimeout:           10 * time.Second,
		RequiredAcks:           kafka.RequireAll,
		Async:                  false,
		AllowAutoTopicCreation: false,
	}
	return &KafkaProducer{
		brokers: append([]string(nil), brokers...),
		topics:  append([]string(nil), topics...),
		writer:  writer,
		dialer:  dialer,
	}, nil
}

func (p *KafkaProducer) Send(ctx context.Context, message Message) error {
	if p == nil || p.writer == nil {
		return fmt.Errorf("Kafka producer is not initialized")
	}
	if p.closed.Load() {
		return ErrStreamClosed
	}
	if strings.TrimSpace(message.Topic) == "" {
		return fmt.Errorf("Kafka message topic is required")
	}
	headers := make([]kafka.Header, len(message.Headers))
	for index, header := range message.Headers {
		headers[index] = kafka.Header{Key: header.Key, Value: append([]byte(nil), header.Value...)}
	}
	err := p.writer.WriteMessages(ctx, kafka.Message{
		Topic:   message.Topic,
		Key:     append([]byte(nil), message.Key...),
		Value:   append([]byte(nil), message.Value...),
		Headers: headers,
	})
	if err != nil {
		return fmt.Errorf("write Kafka message to %q: %w", message.Topic, err)
	}
	return nil
}

func (p *KafkaProducer) Ready(ctx context.Context) error {
	if p == nil || p.writer == nil || p.dialer == nil {
		return fmt.Errorf("Kafka producer is not initialized")
	}
	if p.closed.Load() {
		return ErrStreamClosed
	}
	if readinessFresh(p.ready.Load(), p.readyAt.Load()) {
		return nil
	}
	p.readyMu.Lock()
	defer p.readyMu.Unlock()
	if readinessFresh(p.ready.Load(), p.readyAt.Load()) {
		return nil
	}
	for _, topic := range p.topics {
		if _, err := p.dialer.LookupPartitions(ctx, "tcp", p.brokers[0], topic); err != nil {
			p.ready.Store(false)
			p.readyAt.Store(0)
			return fmt.Errorf("lookup Kafka producer topic %q: %w", topic, err)
		}
	}
	if len(p.topics) == 0 {
		connection, err := p.dialer.DialContext(ctx, "tcp", p.brokers[0])
		if err != nil {
			p.ready.Store(false)
			p.readyAt.Store(0)
			return fmt.Errorf("connect Kafka broker: %w", err)
		}
		if err := connection.Close(); err != nil {
			return fmt.Errorf("close Kafka readiness connection: %w", err)
		}
	}
	p.readyAt.Store(time.Now().UnixNano())
	p.ready.Store(true)
	return nil
}

func (p *KafkaProducer) Close() error {
	if p == nil || p.writer == nil {
		return nil
	}
	var closeErr error
	p.close.Do(func() {
		p.closed.Store(true)
		p.ready.Store(false)
		p.readyAt.Store(0)
		closeErr = p.writer.Close()
	})
	return closeErr
}

func readinessFresh(ready bool, readyAt int64) bool {
	if !ready || readyAt <= 0 {
		return false
	}
	return time.Since(time.Unix(0, readyAt)) < kafkaReadinessTTL
}
