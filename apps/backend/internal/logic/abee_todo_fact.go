package logic

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoTaskGetter interface {
	GetTodoTask(context.Context, string) (*larktask.Task, error)
}

type AbeeTodoRemoteStatus string

const (
	AbeeTodoRemoteOpen AbeeTodoRemoteStatus = "todo"
	AbeeTodoRemoteDone AbeeTodoRemoteStatus = "done"
)

// AbeeTodoTaskFact is a read-only snapshot for the next daily summary. It
// represents the remote status at CheckedAt, never a group-chat assertion.
type AbeeTodoTaskFact struct {
	TaskGUID          string
	Status            AbeeTodoRemoteStatus
	CheckedAt         time.Time
	CompletedAt       time.Time
	CreatedAt         time.Time
	AssigneeOpenIDs   []string
	AssigneesVerified bool
	DueDate           string
	DueAt             *time.Time
	DeadlineVerified  bool
}

func ReadAbeeTodoTaskFact(ctx context.Context, getter abeeTodoTaskGetter, guid string, now time.Time) (AbeeTodoTaskFact, error) {
	guid = strings.TrimSpace(guid)
	if getter == nil || guid == "" || now.IsZero() {
		return AbeeTodoTaskFact{}, fmt.Errorf("Abee TODO task fact requires remote reader, GUID and check time")
	}
	task, err := getter.GetTodoTask(ctx, guid)
	if err != nil {
		return AbeeTodoTaskFact{}, fmt.Errorf("read Lark TODO task: %w", err)
	}
	if task == nil || task.Guid == nil || strings.TrimSpace(*task.Guid) != guid || task.Status == nil {
		return AbeeTodoTaskFact{}, fmt.Errorf("Lark TODO task identity or status is absent or mismatched")
	}
	fact := AbeeTodoTaskFact{TaskGUID: guid, CheckedAt: now.UTC()}
	if task.CreatedAt != nil && strings.TrimSpace(*task.CreatedAt) != "" {
		millis, parseErr := strconv.ParseInt(*task.CreatedAt, 10, 64)
		// Creation time is an optional fact, independent of verified status,
		// ownership and due date. An invalid clock cannot hide those facts.
		if parseErr == nil && millis > 0 {
			fact.CreatedAt = time.UnixMilli(millis).UTC()
		}
	}
	switch strings.TrimSpace(*task.Status) {
	case string(AbeeTodoRemoteOpen):
		fact.Status = AbeeTodoRemoteOpen
	case string(AbeeTodoRemoteDone):
		fact.Status = AbeeTodoRemoteDone
		if task.CompletedAt != nil && strings.TrimSpace(*task.CompletedAt) != "" {
			millis, parseErr := strconv.ParseInt(*task.CompletedAt, 10, 64)
			if parseErr != nil || millis <= 0 {
				return AbeeTodoTaskFact{}, fmt.Errorf("Lark TODO completion timestamp is invalid")
			}
			fact.CompletedAt = time.UnixMilli(millis).UTC()
		}
	default:
		return AbeeTodoTaskFact{}, fmt.Errorf("Lark TODO task status is unknown")
	}

	if task.Members != nil {
		fact.AssigneesVerified = true
		seen := map[string]bool{}
		for _, member := range task.Members {
			if member == nil || member.Id == nil || member.Role == nil || member.Type == nil {
				fact.AssigneesVerified = false
				break
			}
			if *member.Role != "assignee" {
				continue
			}
			if *member.Type != "user" || !strings.HasPrefix(*member.Id, "ou_") {
				fact.AssigneesVerified = false
				break
			}
			if !seen[*member.Id] {
				fact.AssigneeOpenIDs = append(fact.AssigneeOpenIDs, *member.Id)
				seen[*member.Id] = true
			}
		}
		if !fact.AssigneesVerified {
			fact.AssigneeOpenIDs = nil
		}
	}
	if task.Due == nil {
		fact.DeadlineVerified = true
	} else if task.Due.Timestamp != nil && task.Due.IsAllDay != nil {
		millis, err := strconv.ParseInt(*task.Due.Timestamp, 10, 64)
		if err == nil && millis > 0 {
			due := time.UnixMilli(millis).UTC()
			fact.DueDate = due.In(abeeDailyZone).Format(time.DateOnly)
			if !*task.Due.IsAllDay {
				fact.DueAt = &due
			}
			fact.DeadlineVerified = true
		}
	}
	return fact, nil
}
