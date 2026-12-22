package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestProjectStakeholderRunContinuesAfterRequestEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	result := &ProjectStakeholderAnalysis{ProjectStakeholderConclusion: ProjectStakeholderConclusion{Readable: 1}}
	finished := make(chan bson.M, 1)
	runProjectStakeholderInBackground(ctx, func(work context.Context) (*ProjectStakeholderAnalysis, error) {
		<-release
		return result, work.Err()
	}, func(ctx context.Context, fields bson.M) {
		if ctx.Err() != nil {
			t.Error("result persistence canceled with the request")
		}
		finished <- fields
	})
	cancel()
	select {
	case <-finished:
		t.Fatal("analysis completed before the dependency was released")
	default:
	}
	release <- struct{}{}
	select {
	case fields := <-finished:
		if fields["status"] != "succeeded" || fields["result"] != result {
			t.Fatalf("unexpected result fields: %+v", fields)
		}
	case <-time.After(time.Second):
		t.Fatal("background result was not persisted")
	}
}

func TestProjectStakeholderRunReportsModelDeadline(t *testing.T) {
	finished := make(chan bson.M, 1)
	runProjectStakeholderInBackground(context.Background(), func(context.Context) (*ProjectStakeholderAnalysis, error) {
		return nil, context.DeadlineExceeded
	}, func(_ context.Context, fields bson.M) {
		finished <- fields
	})
	select {
	case fields := <-finished:
		if fields["status"] != "failed" || fields["message"] != projectStakeholderRunExpiredMessage {
			t.Fatalf("unexpected error fields: %+v", fields)
		}
	case <-time.After(time.Second):
		t.Fatal("background error was not persisted")
	}
}

func TestProjectStakeholderRunDoesNotStartDuplicateWork(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, sameActor := range []bool{true, false} {
		name := "different actor"
		if sameActor {
			name = "same actor retry"
		}
		mt.Run(name, func(mt *mtest.T) {
			var batch []bson.D
			if sameActor {
				batch = append(batch, bson.D{{Key: "runId", Value: "existing-run"}, {Key: "status", Value: "running"}})
			}
			mt.AddMockResponses(
				mtest.CreateWriteErrorsResponse(mtest.WriteError{Index: 0, Code: 11000, Message: "active run"}),
				mtest.CreateCursorResponse(0, mt.Coll.Database().Name()+"."+mt.Coll.Name(), mtest.FirstBatch, batch...),
			)
			run, err := startProjectStakeholderRun(context.Background(), mt.Coll, "project", "actor", nil)
			if sameActor {
				if err != nil || run.RunID != "existing-run" {
					mt.Fatalf("existing run=%+v, error=%v", run, err)
				}
			} else if !errors.Is(err, ErrProjectStakeholderAnalysisRunning) {
				mt.Fatalf("unexpected error=%v", err)
			}
		})
	}
}
