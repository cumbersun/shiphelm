package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
	"github.com/redis/go-redis/v9"
)

// Embed the command interface so a call beyond the intended dependency boundary
// fails the test, while Ping and Close can be controlled without external services.
type taskEngineRedisStub struct {
	redis.UniversalClient
	pingError, closeError error
	pingCalls, closeCalls int
	hasDeadline           bool
}

func (r *taskEngineRedisStub) Ping(ctx context.Context) *redis.StatusCmd {
	r.pingCalls++
	_, r.hasDeadline = ctx.Deadline()
	return redis.NewStatusResult("", r.pingError)
}

func (r *taskEngineRedisStub) Close() error {
	r.closeCalls++
	return r.closeError
}

func TestTaskEngineRedisFailureStopsRuntimeStartup(t *testing.T) {
	cause := errors.New("redis unavailable")
	client := &taskEngineRedisStub{pingError: cause}
	dependencies := &Dependencies{TaskEngineRedis: client}
	_, err := buildTaskEngineRuntime(context.Background(), config.DefaultConfig(), dependencies)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "AI permits and daily scan lock") {
		t.Fatalf("Redis startup error not preserved: %v", err)
	}
	if client.pingCalls != 1 || !client.hasDeadline || dependencies.Postgres != nil {
		t.Fatal("startup must stop at the bounded Redis probe")
	}
	if err := dependencies.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if client.closeCalls != 1 || dependencies.TaskEngineRedis != nil {
		t.Fatal("client not released")
	}
}

func TestDependenciesClosesRedisInterfaceOnceAndPreservesError(t *testing.T) {
	cause := errors.New("close failed")
	client := &taskEngineRedisStub{closeError: cause}
	dependencies := &Dependencies{TaskEngineRedis: client}
	if err := dependencies.Close(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("close error=%v", err)
	}
	if err := dependencies.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if client.closeCalls != 1 || dependencies.TaskEngineRedis != nil {
		t.Fatal("Redis interface must be cleared after close")
	}
}
