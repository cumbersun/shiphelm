package logic

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gateai_aicp/apps/backend/internal/types"
)

// Kafka JSON keys and status literals live only in this file.
// Domain code uses types.NimbusReleaseStatusCommand. When 云枢 renames a field,
// add or replace an alias here; do not change ApplyReleaseStatus.
var nimbusKafkaFields = nimbusKafkaFieldMap{
	TicketNo:       []string{"work_order_id", "nimbus_ticket_no", "ticket_no"},
	ObjectType:     []string{"codrive_type", "object_type"},
	ObjectID:       []string{"codrive_id", "object_id"},
	TaskID:         []string{"codrive_task_id", "task_id"},
	Status:         []string{"status"},
	CreatorUserKey: []string{"creator", "creator_userkey"},
	EventTime:      []string{"created_at", "event_time"},
	RequestID:      []string{"request_id"},
	AppName:        []string{"app_name"},
	AppID:          []string{"app_id"},
}

type nimbusKafkaFieldMap struct {
	TicketNo       []string
	ObjectType     []string
	ObjectID       []string
	TaskID         []string
	Status         []string
	CreatorUserKey []string
	EventTime      []string
	RequestID      []string
	AppName        []string
	AppID          []string
}

var nimbusKafkaStatusValues = map[string]string{
	"已提交":                       types.NimbusStatusSubmitted,
	"已审批":                       types.NimbusStatusApproved,
	"已发布":                       types.NimbusStatusPublished,
	"发布失败":                      types.NimbusStatusFailed,
	"发布撤销":                      types.NimbusStatusCancelled,
	types.NimbusStatusSubmitted: types.NimbusStatusSubmitted,
	types.NimbusStatusApproved:  types.NimbusStatusApproved,
	types.NimbusStatusPublished: types.NimbusStatusPublished,
	types.NimbusStatusFailed:    types.NimbusStatusFailed,
	types.NimbusStatusCancelled: types.NimbusStatusCancelled,
}

var nimbusKafkaObjectTypeValues = map[string]string{
	types.NimbusObjectTypeFeat: types.NimbusObjectTypeFeat,
	types.NimbusObjectTypeBug:  types.NimbusObjectTypeBug,
}

func parseNimbusKafkaMessage(key, value []byte) (types.NimbusReleaseStatusCommand, error) {
	raw := map[string]any{}
	if len(value) == 0 {
		return types.NimbusReleaseStatusCommand{}, fmt.Errorf("%w: empty Kafka payload", ErrNimbusInvalidRequest)
	}
	if err := json.Unmarshal(value, &raw); err != nil {
		return types.NimbusReleaseStatusCommand{}, fmt.Errorf("%w: invalid Kafka JSON: %v", ErrNimbusInvalidRequest, err)
	}
	cmd := types.NimbusReleaseStatusCommand{
		TicketNo:       nimbusKafkaPick(raw, nimbusKafkaFields.TicketNo),
		ObjectType:     nimbusKafkaPick(raw, nimbusKafkaFields.ObjectType),
		ObjectID:       nimbusKafkaPick(raw, nimbusKafkaFields.ObjectID),
		TaskID:         nimbusKafkaPick(raw, nimbusKafkaFields.TaskID),
		Status:         nimbusKafkaPick(raw, nimbusKafkaFields.Status),
		CreatorUserKey: nimbusKafkaPick(raw, nimbusKafkaFields.CreatorUserKey),
		RequestID:      nimbusKafkaPick(raw, nimbusKafkaFields.RequestID),
	}
	if cmd.TicketNo == "" {
		cmd.TicketNo = strings.TrimSpace(string(key))
	}
	objectType, ok := nimbusKafkaObjectTypeValues[strings.ToLower(strings.TrimSpace(cmd.ObjectType))]
	if !ok {
		return types.NimbusReleaseStatusCommand{}, fmt.Errorf("%w: unsupported object type %q", ErrNimbusInvalidRequest, cmd.ObjectType)
	}
	cmd.ObjectType = objectType
	status, ok := nimbusKafkaStatusValues[strings.TrimSpace(cmd.Status)]
	if !ok {
		status, ok = nimbusKafkaStatusValues[strings.ToUpper(strings.TrimSpace(cmd.Status))]
	}
	if !ok {
		return types.NimbusReleaseStatusCommand{}, fmt.Errorf("%w: unsupported Nimbus status %q", ErrNimbusInvalidRequest, cmd.Status)
	}
	cmd.Status = status
	objectID, err := nimbusRequireUUID("object_id", cmd.ObjectID)
	if err != nil {
		return types.NimbusReleaseStatusCommand{}, err
	}
	cmd.ObjectID = objectID
	if cmd.TaskID != "" {
		taskID, err := nimbusRequireUUID("task_id", cmd.TaskID)
		if err != nil {
			return types.NimbusReleaseStatusCommand{}, err
		}
		cmd.TaskID = taskID
	}
	if rawTime := nimbusKafkaPick(raw, nimbusKafkaFields.EventTime); rawTime != "" {
		eventTime, err := parseNimbusKafkaTime(rawTime)
		if err != nil {
			return types.NimbusReleaseStatusCommand{}, fmt.Errorf("%w: invalid created_at: %v", ErrNimbusInvalidRequest, err)
		}
		cmd.EventTime = eventTime
	}
	cmd.AppName = nimbusKafkaPick(raw, nimbusKafkaFields.AppName)
	if rawAppID := nimbusKafkaPick(raw, nimbusKafkaFields.AppID); rawAppID != "" {
		appID, err := strconv.ParseInt(rawAppID, 10, 64)
		if err != nil {
			return types.NimbusReleaseStatusCommand{}, fmt.Errorf("%w: invalid app_id: %v", ErrNimbusInvalidRequest, err)
		}
		cmd.AppID = appID
	}
	return cmd, nil
}

func nimbusKafkaPick(raw map[string]any, keys []string) string {
	for _, key := range keys {
		if value := nimbusKafkaLookup(raw, key); value != "" {
			return value
		}
	}
	return ""
}

func nimbusKafkaLookup(raw map[string]any, path string) string {
	current := any(raw)
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = object[part]
	}
	return nimbusKafkaString(current)
}

func nimbusKafkaString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return strings.TrimSpace(typed.String())
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strings.TrimSpace(strconv.FormatFloat(typed, 'f', -1, 64))
	case bool:
		return strconv.FormatBool(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func parseNimbusKafkaTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	if unix, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if unix > 1e12 {
			return time.UnixMilli(unix).UTC(), nil
		}
		return time.Unix(unix, 0).UTC(), nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		parsed, err := time.Parse(layout, raw)
		if err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized time %q", raw)
}

func nimbusRequireUUID(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%w: %s is required", ErrNimbusInvalidRequest, field)
	}
	parsed, err := uuid.Parse(value)
	if err != nil {
		return "", fmt.Errorf("%w: %s is not a UUID", ErrNimbusInvalidRequest, field)
	}
	return parsed.String(), nil
}
