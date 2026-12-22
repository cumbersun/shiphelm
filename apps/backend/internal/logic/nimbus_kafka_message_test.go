package logic

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"

	"gateai_aicp/apps/backend/internal/types"
)

const (
	nimbusTestObjectID = "550e8400-e29b-41d4-a716-446655440001"
	nimbusTestTaskID   = "550e8400-e29b-41d4-a716-446655440002"
	nimbusTestBugID    = "550e8400-e29b-41d4-a716-446655440003"
)

func TestParseNimbusKafkaMessageMapsCloudPivotEvent(t *testing.T) {
	createdAt := time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)
	command, err := parseNimbusKafkaMessage([]byte("ignored"), []byte(`{
		"work_order_id": "40154",
		"codrive_type": "feat",
		"codrive_id": "`+nimbusTestObjectID+`",
		"codrive_task_id": "`+nimbusTestTaskID+`",
		"status": "已提交",
		"creator": "rock",
		"created_at": `+fmt.Sprintf("%d", createdAt.Unix())+`,
		"app_name": "gate-aicp",
		"app_id": 13155
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if command.TicketNo != "40154" || command.ObjectType != types.NimbusObjectTypeFeat || command.ObjectID != nimbusTestObjectID ||
		command.TaskID != nimbusTestTaskID || command.Status != types.NimbusStatusSubmitted || command.CreatorUserKey != "rock" ||
		command.AppName != "gate-aicp" || command.AppID != 13155 || !command.EventTime.Equal(createdAt) {
		t.Fatalf("command = %#v", command)
	}
}

func TestParseNimbusKafkaMessageMapsStableCommand(t *testing.T) {
	command, err := parseNimbusKafkaMessage([]byte("ignored"), []byte(`{
		"nimbus_ticket_no": "40154",
		"codrive_type": "feat",
		"codrive_id": "`+nimbusTestObjectID+`",
		"codrive_task_id": "`+nimbusTestTaskID+`",
		"status": "已提交",
		"creator_userkey": "rock",
		"event_time": "2026-10-13T10:00:00Z",
		"request_id": "trace-1"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if command.TicketNo != "40154" || command.ObjectType != types.NimbusObjectTypeFeat || command.ObjectID != nimbusTestObjectID ||
		command.TaskID != nimbusTestTaskID || command.Status != types.NimbusStatusSubmitted || command.CreatorUserKey != "rock" ||
		command.RequestID != "trace-1" || !command.EventTime.Equal(time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("command = %#v", command)
	}
}

func TestParseNimbusKafkaMessageUsesFieldAliasesAndKeyFallback(t *testing.T) {
	previous := nimbusKafkaFields
	nimbusKafkaFields = nimbusKafkaFieldMap{
		TicketNo:       []string{"data.ticket"},
		ObjectType:     []string{"data.kind"},
		ObjectID:       []string{"data.id"},
		TaskID:         []string{"data.task"},
		Status:         []string{"data.state"},
		CreatorUserKey: []string{"data.creator"},
		EventTime:      []string{"data.time"},
		RequestID:      []string{"data.trace"},
	}
	defer func() { nimbusKafkaFields = previous }()

	command, err := parseNimbusKafkaMessage([]byte("40154"), []byte(`{
		"data": {
			"kind": "bug",
			"id": "`+nimbusTestBugID+`",
			"state": "已发布",
			"creator": "rock"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if command.TicketNo != "40154" || command.ObjectType != types.NimbusObjectTypeBug || command.ObjectID != nimbusTestBugID ||
		command.TaskID != "" || command.Status != types.NimbusStatusPublished {
		t.Fatalf("command = %#v", command)
	}
}

func TestParseNimbusKafkaMessageRejectsInvalidAppID(t *testing.T) {
	_, err := parseNimbusKafkaMessage(nil, []byte(`{
		"work_order_id": "40154",
		"codrive_type": "feat",
		"codrive_id": "`+nimbusTestObjectID+`",
		"codrive_task_id": "`+nimbusTestTaskID+`",
		"status": "已提交",
		"app_id": "not-a-number"
	}`))
	if !errors.Is(err, ErrNimbusInvalidRequest) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseNimbusKafkaMessageRejectsUnknownStatus(t *testing.T) {
	_, err := parseNimbusKafkaMessage(nil, []byte(`{
		"nimbus_ticket_no": "40154",
		"codrive_type": "feat",
		"codrive_id": "`+nimbusTestObjectID+`",
		"codrive_task_id": "`+nimbusTestTaskID+`",
		"status": "rolling"
	}`))
	if !errors.Is(err, ErrNimbusInvalidRequest) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseNimbusKafkaMessageRejectsInvalidUUID(t *testing.T) {
	_, err := parseNimbusKafkaMessage(nil, []byte(`{
		"nimbus_ticket_no": "40154",
		"codrive_type": "feat",
		"codrive_id": "REQ-123",
		"codrive_task_id": "`+nimbusTestTaskID+`",
		"status": "已提交"
	}`))
	if !errors.Is(err, ErrNimbusInvalidRequest) {
		t.Fatalf("object id err = %v", err)
	}
	_, retryable, consumeErr := consumeNimbusStatusValue(context.Background(), nil, nil, []byte(`{
		"nimbus_ticket_no": "40154",
		"codrive_type": "feat",
		"codrive_id": "`+nimbusTestObjectID+`",
		"codrive_task_id": "not-a-uuid",
		"status": "已提交"
	}`))
	if !errors.Is(consumeErr, ErrNimbusInvalidRequest) || retryable {
		t.Fatalf("invalid task id must be dropped without retry: retryable=%v err=%v", retryable, consumeErr)
	}
}

func TestNimbusStatusRetryableClassifiesPoisonAndTransient(t *testing.T) {
	if nimbusStatusRetryable(ErrNimbusInvalidRequest) || nimbusStatusRetryable(ErrNimbusObjectNotFound) {
		t.Fatal("business errors must commit the offset")
	}
	if !nimbusStatusRetryable(errors.New("connection reset")) {
		t.Fatal("transient errors must retry the same message")
	}
}

func TestNimbusStatusConsumerStartsAtLatestOffset(t *testing.T) {
	if nimbusStatusStartOffset != kafka.LastOffset {
		t.Fatalf("start offset = %d, want latest", nimbusStatusStartOffset)
	}
}
