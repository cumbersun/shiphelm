package logic

import (
	"gateai_aicp/apps/backend/internal/model"
	"testing"
)

func TestAcceptanceBatchProjectionPreservesIdentity(t *testing.T) {
	l := &BatchAPILogic{}
	data := l.assembleMissionList(&model.Mission{ID: "m", SpaceID: "s", TaskType: "acceptance"}, nil, nil, nil)
	if data.TaskType != "acceptance" || data.SpaceID != "s" {
		t.Fatalf("batch lost acceptance identity %+v", data)
	}
}
