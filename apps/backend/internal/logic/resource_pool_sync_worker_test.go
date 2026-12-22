package logic

import (
	"context"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
)

type resourcePoolWorkerContext struct {
	context.Context
	subscribed chan struct{}
	done       chan struct{}
	once       sync.Once
}

func (c *resourcePoolWorkerContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.subscribed) })
	return c.done
}

type resourcePoolWorkerSyncStub struct {
	svc.ResourcePoolSyncService
	t *testing.T
}

func (s resourcePoolWorkerSyncStub) Trigger(context.Context, repo.ResourcePoolSyncTrigger) (uuid.UUID, error) {
	s.t.Error("future daily schedule must not trigger during this startup test")
	return uuid.Nil, nil
}

// Observe whether the real worker subscribes to cancellation. This checks the
// startup boundary without waiting for a daily timer or mocking its scheduler.
func TestResourcePoolSyncWorkerUsesLiveEnabledAtStartup(t *testing.T) {
	for _, liveEnabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "live_disabled", true: "live_enabled"}[liveEnabled], func(t *testing.T) {
			workerCtx := &resourcePoolWorkerContext{Context: context.Background(), subscribed: make(chan struct{}), done: make(chan struct{})}
			defer close(workerCtx.done)
			service := &svc.ServiceContext{Config: config.Config{ResourcePoolSync: config.ResourcePoolSyncConf{Enabled: !liveEnabled, Timezone: "UTC", Schedule: "00:00"}}, ResourcePoolSyncService: resourcePoolWorkerSyncStub{t: t}}
			service.SetLiveConfig(&config.Config{ResourcePoolSync: config.ResourcePoolSyncConf{Enabled: liveEnabled, Timezone: "UTC", Schedule: "00:00"}})
			StartResourcePoolSyncWorker(workerCtx, service)
			select {
			case <-workerCtx.subscribed:
				if !liveEnabled {
					t.Fatal("worker started from stale startup Config despite disabled live configuration")
				}
			case <-time.After(600 * time.Millisecond):
				if liveEnabled {
					t.Fatal("worker ignored enabled live configuration")
				}
			}
		})
	}
}
