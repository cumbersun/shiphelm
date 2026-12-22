package platformws

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"testing"
	"time"
)

type projectionRepository struct {
	localconversation.Repository
	ack localconversation.EventBatchACK
	err error
}

func (r projectionRepository) PersistEventBatch(context.Context, string, string, []protocol.RunEvent) (localconversation.EventBatchACK, error) {
	return r.ack, r.err
}
func TestCompletedEventsWakeProjectionWithoutWaitingForSweeper(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	b := &SQLBackend{runs: projectionRepository{ack: localconversation.EventBatchACK{Status: localconversation.RunCompleted, PersistedThroughSeq: 3}}, projectionWake: make(chan struct{}, 1), projectCompleted: func(context.Context) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		return errors.New("temporary projection failure")
	}}
	b.StartOfflineSweeper(ctx)
	ack, err := b.Events(ctx, "gateway", "run", nil)
	if err != nil || ack.PersistedThroughSeq != 3 {
		t.Fatalf("ACK changed: %+v %v", ack, err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("completed Run still waits for periodic projection")
	}
	for n := 0; n < 100; n++ {
		if _, err := b.Events(ctx, "gateway", "run", nil); err != nil {
			t.Fatal(err)
		}
	}
}
func TestProjectionWakeRequiresPersistedCompletion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status localconversation.RunStatus
		err    error
	}{{"running", localconversation.RunRunning, nil}, {"persist failed", localconversation.RunCompleted, errors.New("db unavailable")}} {
		t.Run(tc.name, func(t *testing.T) {
			b := &SQLBackend{runs: projectionRepository{ack: localconversation.EventBatchACK{Status: tc.status}, err: tc.err}, projectionWake: make(chan struct{}, 1)}
			_, err := b.Events(context.Background(), "gateway", "run", nil)
			if !errors.Is(err, tc.err) {
				t.Fatal(err)
			}
			if len(b.projectionWake) != 0 {
				t.Fatal("uncommitted or incomplete Run woke projector")
			}
		})
	}
}

func TestWorkflowToolDispatchFlagIsOptional(t *testing.T) {
	run := localconversation.Run{}
	if dispatchForRun(run, "request").Payload.WorkflowArtifacts {
		t.Fatal("ordinary run got artifact tools")
	}
	revision := int64(1)
	run.WorkflowInputRevision = &revision
	if !dispatchForRun(run, "request").Payload.WorkflowArtifacts {
		t.Fatal("workflow run missing tool capability")
	}
}
