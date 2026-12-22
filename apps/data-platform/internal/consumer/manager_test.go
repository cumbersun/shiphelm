package consumer_test

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/data-platform/internal/consumer"
)

type fakeConsumer struct {
	name     string
	started  bool
	stopped  bool
	startErr error
}

func (f *fakeConsumer) Name() string { return f.name }
func (f *fakeConsumer) Start(context.Context) error {
	if f.startErr != nil {
		return f.startErr
	}
	f.started = true
	return nil
}
func (f *fakeConsumer) Stop(context.Context) error {
	f.stopped = true
	f.started = false
	return nil
}
func (f *fakeConsumer) Ready(context.Context) error {
	if !f.started {
		return errors.New("not started")
	}
	return nil
}

func TestManagerLifecycle(t *testing.T) {
	manager := consumer.NewManager()
	item := &fakeConsumer{name: "context"}
	if err := manager.Register(item); err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := manager.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := manager.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !item.stopped {
		t.Fatal("consumer was not stopped")
	}
}

func TestManagerRejectsDuplicateName(t *testing.T) {
	manager := consumer.NewManager()
	if err := manager.Register(&fakeConsumer{name: "context"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Register(&fakeConsumer{name: "context"}); err == nil {
		t.Fatal("duplicate Register() error = nil")
	}
}
