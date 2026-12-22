package logic

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestTodoThirtyHungGroupsReleaseSlotsForFollowingSeventy(t *testing.T) {
	ids := make([]string, 100)
	for i := range ids {
		ids[i] = fmt.Sprintf("oc_%03d", i)
	}
	parent, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := runAbeeTodoGroupBatch(parent, ids, 30, func(ctx context.Context, id string) (bool, error) {
		if id < "oc_030" {
			<-ctx.Done()
			return false, ctx.Err()
		}
		return true, nil
	}, 20*time.Millisecond)
	if err == nil || r.ProcessedGroups != 70 || r.FailedGroups != 30 || parent.Err() != nil {
		t.Fatalf("result=%+v error=%v parent=%v", r, err, parent.Err())
	}
}
