package messagequeue_test

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
)

func TestMockKafkaAckAndReject(t *testing.T) {
	stream, err := messagequeue.NewMockKafka(2)
	if err != nil {
		t.Fatal(err)
	}
	ackReceipt, err := stream.Publish(context.Background(), []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	delivery, err := stream.Receive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := delivery.Ack(); err != nil {
		t.Fatal(err)
	}
	result, err := ackReceipt.Wait(context.Background())
	if err != nil || !result.Acked || result.Error != nil {
		t.Fatalf("ack result = %#v, error = %v", result, err)
	}

	rejectReceipt, err := stream.Publish(context.Background(), []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	delivery, err = stream.Receive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("processing failed")
	if err := delivery.Reject(wantErr); err != nil {
		t.Fatal(err)
	}
	result, err = rejectReceipt.Wait(context.Background())
	if err != nil || !errors.Is(result.Error, wantErr) || result.Acked {
		t.Fatalf("reject result = %#v, error = %v", result, err)
	}
}
