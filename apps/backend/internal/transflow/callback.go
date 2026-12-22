package transflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CallbackEnum accepts the numeric enum values used by Transflow while
// remaining compatible with string values during contract rollout.
type CallbackEnum string

func (value *CallbackEnum) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return errors.New("enum value is empty")
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		*value = CallbackEnum(strings.TrimSpace(text))
		return nil
	}
	var number json.Number
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&number); err != nil {
		return errors.New("enum value must be a string or integer")
	}
	parsed, err := strconv.ParseInt(number.String(), 10, 64)
	if err != nil || parsed < 0 {
		return errors.New("enum value must be a non-negative integer")
	}
	*value = CallbackEnum(number.String())
	return nil
}

type CallbackTask struct {
	RequirementID string       `json:"requirementId"`
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	TaskType      CallbackEnum `json:"taskType"`
	Status        CallbackEnum `json:"status"`
	StatusLabel   string       `json:"statusLabel"`
	TaskTypeLabel string       `json:"taskTypeLabel"`
	Deadline      *int64       `json:"deadline"`
	MCMOwner      string       `json:"mcmOwner"`
	Creator       string       `json:"creator"`
	DetailURL     string       `json:"detailUrl"`
}

type TranslationOrderCallback struct {
	Task CallbackTask `json:"task"`
}

func (callback TranslationOrderCallback) ToSnapshot(status AssociationStatus, fallbackRequirementID string, receivedAt time.Time) (Snapshot, error) {
	if status != AssociationActive && status != AssociationUnlinked {
		return Snapshot{}, errors.New("invalid association status")
	}
	requirementID := strings.TrimSpace(callback.Task.RequirementID)
	fallbackRequirementID = strings.TrimSpace(fallbackRequirementID)
	if requirementID == "" {
		requirementID = fallbackRequirementID
	} else if fallbackRequirementID != "" && requirementID != fallbackRequirementID {
		return Snapshot{}, errors.New("task.requirementId does not match requirement")
	}
	orderID := strings.TrimSpace(callback.Task.ID)
	taskType := strings.TrimSpace(string(callback.Task.TaskType))
	taskStatus := strings.TrimSpace(string(callback.Task.Status))
	if !ValidIdentifier(requirementID, 128) || !ValidIdentifier(orderID, 128) {
		return Snapshot{}, errors.New("task.requirementId and task.id are required")
	}
	if !ValidIdentifier(callback.Task.Name, 512) || !ValidIdentifier(taskType, 64) || !ValidIdentifier(taskStatus, 64) {
		return Snapshot{}, errors.New("task.name, task.taskType and task.status are required")
	}
	if !ValidIdentifier(callback.Task.TaskTypeLabel, 128) || !ValidIdentifier(callback.Task.StatusLabel, 128) {
		return Snapshot{}, errors.New("task.taskTypeLabel and task.statusLabel are required")
	}
	if !ValidIdentifier(callback.Task.Creator, 128) {
		return Snapshot{}, errors.New("task.creator is required")
	}
	deadline, err := callbackMillis(callback.Task.Deadline, "task.deadline")
	if err != nil {
		return Snapshot{}, err
	}
	receivedAt = receivedAt.UTC().Truncate(time.Millisecond)
	linkedAt := (*time.Time)(nil)
	unlinkedAt := (*time.Time)(nil)
	if status == AssociationActive {
		linkedAt = &receivedAt
	} else {
		unlinkedAt = &receivedAt
	}
	return Snapshot{
		RequirementID: requirementID, OrderID: orderID, AssociationStatus: status,
		UpdatedAt: receivedAt, LinkedAt: linkedAt, UnlinkedAt: unlinkedAt,
		Order: OrderSnapshot{
			TaskTitle: strings.TrimSpace(callback.Task.Name), TaskTypeCode: taskType, StatusCode: taskStatus,
			ExpectedDeadline: deadline, MCMOwner: callbackOrderUser(callback.Task.MCMOwner),
			Creator: callbackOrderUser(callback.Task.Creator), DetailURL: strings.TrimSpace(callback.Task.DetailURL),
			CreatedAt: receivedAt,
		},
		TaskTypeLabel: strings.TrimSpace(callback.Task.TaskTypeLabel), StatusLabel: strings.TrimSpace(callback.Task.StatusLabel),
	}, nil
}

type TranslationOrderStatusCallback struct {
	Task CallbackStatusTask `json:"task"`
}

type CallbackStatusTask struct {
	RequirementID string       `json:"requirementId"`
	ID            string       `json:"id"`
	Status        CallbackEnum `json:"status"`
	StatusLabel   string       `json:"statusLabel"`
}

func (callback TranslationOrderStatusCallback) Values() (requirementID, orderID, status, statusLabel string, err error) {
	requirementID = strings.TrimSpace(callback.Task.RequirementID)
	orderID = strings.TrimSpace(callback.Task.ID)
	status = strings.TrimSpace(string(callback.Task.Status))
	if !ValidIdentifier(requirementID, 128) || !ValidIdentifier(orderID, 128) || !ValidIdentifier(status, 64) {
		return "", "", "", "", errors.New("task.requirementId, task.id and task.status are required")
	}
	statusLabel = strings.TrimSpace(callback.Task.StatusLabel)
	if !ValidIdentifier(statusLabel, 128) {
		return "", "", "", "", errors.New("task.statusLabel is required")
	}
	return requirementID, orderID, status, statusLabel, nil
}

func callbackMillis(value *int64, field string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if *value <= 0 {
		return nil, fmt.Errorf("%s must be a positive millisecond timestamp", field)
	}
	result := time.UnixMilli(*value).UTC()
	return &result, nil
}

func callbackOrderUser(userKey string) *OrderUser {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return nil
	}
	return &OrderUser{UserKey: userKey}
}
