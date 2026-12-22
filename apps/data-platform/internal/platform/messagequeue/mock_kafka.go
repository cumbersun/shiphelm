package messagequeue

import (
	"context"
	"fmt"
	"sync"
)

type MockResult struct {
	Acked bool
	Error error
}

type MockReceipt struct {
	done <-chan MockResult
}

func (r MockReceipt) Wait(ctx context.Context) (MockResult, error) {
	select {
	case <-ctx.Done():
		return MockResult{}, ctx.Err()
	case result := <-r.done:
		return result, nil
	}
}

type mockMessage struct {
	value []byte
	done  chan MockResult
	once  sync.Once
}

func (m *mockMessage) complete(result MockResult) error {
	completed := false
	m.once.Do(func() {
		completed = true
		m.done <- result
		close(m.done)
	})
	if !completed {
		return fmt.Errorf("mock Kafka delivery is already completed")
	}
	return nil
}

type MockKafka struct {
	messages chan *mockMessage
	closed   chan struct{}
	once     sync.Once
}

func NewMockKafka(buffer int) (*MockKafka, error) {
	if buffer <= 0 {
		return nil, fmt.Errorf("mock Kafka buffer must be positive")
	}
	return &MockKafka{messages: make(chan *mockMessage, buffer), closed: make(chan struct{})}, nil
}

func (m *MockKafka) Publish(ctx context.Context, value []byte) (MockReceipt, error) {
	if m == nil {
		return MockReceipt{}, fmt.Errorf("mock Kafka is not initialized")
	}
	message := &mockMessage{value: append([]byte(nil), value...), done: make(chan MockResult, 1)}
	select {
	case <-ctx.Done():
		return MockReceipt{}, ctx.Err()
	case <-m.closed:
		return MockReceipt{}, ErrStreamClosed
	case m.messages <- message:
		return MockReceipt{done: message.done}, nil
	}
}

func (m *MockKafka) Receive(ctx context.Context) (Delivery, error) {
	if m == nil {
		return Delivery{}, fmt.Errorf("mock Kafka is not initialized")
	}
	select {
	case <-ctx.Done():
		return Delivery{}, ctx.Err()
	case <-m.closed:
		return Delivery{}, ErrStreamClosed
	case message := <-m.messages:
		return NewDelivery(
			append([]byte(nil), message.value...),
			func() error { return message.complete(MockResult{Acked: true}) },
			func(cause error) error { return message.complete(MockResult{Error: cause}) },
		), nil
	}
}

func (m *MockKafka) Ready(context.Context) error {
	if m == nil {
		return fmt.Errorf("mock Kafka is not initialized")
	}
	select {
	case <-m.closed:
		return ErrStreamClosed
	default:
		return nil
	}
}

func (m *MockKafka) Close() error {
	if m == nil {
		return nil
	}
	m.once.Do(func() { close(m.closed) })
	return nil
}
