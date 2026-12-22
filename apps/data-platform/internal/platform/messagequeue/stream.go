package messagequeue

import (
	"context"
	"errors"
)

var ErrStreamClosed = errors.New("message stream is closed")

type Delivery struct {
	Topic   string
	Key     []byte
	Value   []byte
	Headers []Header
	ack     func() error
	reject  func(error) error
}

func NewDelivery(value []byte, ack func() error, reject func(error) error) Delivery {
	return Delivery{Value: value, ack: ack, reject: reject}
}

func NewDeliveryWithMetadata(topic string, key, value []byte, headers []Header, ack func() error, reject func(error) error) Delivery {
	return Delivery{
		Topic:   topic,
		Key:     append([]byte(nil), key...),
		Value:   append([]byte(nil), value...),
		Headers: cloneHeaders(headers),
		ack:     ack,
		reject:  reject,
	}
}

func (d Delivery) Ack() error {
	if d.ack == nil {
		return nil
	}
	return d.ack()
}

func (d Delivery) Reject(cause error) error {
	if d.reject == nil {
		return nil
	}
	return d.reject(cause)
}

type Stream interface {
	Receive(ctx context.Context) (Delivery, error)
	Ready(ctx context.Context) error
	Close() error
}

type Header struct {
	Key   string
	Value []byte
}

type Message struct {
	Topic   string
	Key     []byte
	Value   []byte
	Headers []Header
}

type Producer interface {
	Send(ctx context.Context, message Message) error
	Ready(ctx context.Context) error
	Close() error
}

func cloneHeaders(headers []Header) []Header {
	cloned := make([]Header, len(headers))
	for index, header := range headers {
		cloned[index] = Header{Key: header.Key, Value: append([]byte(nil), header.Value...)}
	}
	return cloned
}
