package logic

import (
	"fmt"
	"strings"
	"time"
)

// AbeeTodoSchedule is frozen on first recognition and persisted with the TODO.
// The source day defines a default deadline; the first valid recognition
// defines the creation batch. Retries and edits must not shift either.
type AbeeTodoSchedule struct {
	AssigneeOpenID string
	DueDate        string
	CreateAfter    time.Time
}

// PrepareAbeeTodoSchedule applies the PRD's UTC+8 defaults. Explicit relative
// dates must already have been resolved against the source message time.
// Afternoon recognitions become eligible at the next 06:00–08:00 window.
func PrepareAbeeTodoSchedule(sourceCreated, recognized time.Time, senderOpenID, assigneeOpenID, dueDate string) (AbeeTodoSchedule, error) {
	if sourceCreated.IsZero() || recognized.IsZero() || sourceCreated.After(recognized) {
		return AbeeTodoSchedule{}, fmt.Errorf("Abee TODO requires ordered source and recognition times")
	}
	assigneeOpenID = strings.TrimSpace(assigneeOpenID)
	if assigneeOpenID == "" {
		assigneeOpenID = strings.TrimSpace(senderOpenID)
	}
	if assigneeOpenID == "" {
		return AbeeTodoSchedule{}, fmt.Errorf("Abee TODO requires an assignee or source sender")
	}
	local := recognized.In(abeeDailyZone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, abeeDailyZone)
	sourceLocal := sourceCreated.In(abeeDailyZone)
	sourceDay := time.Date(sourceLocal.Year(), sourceLocal.Month(), sourceLocal.Day(), 0, 0, 0, 0, abeeDailyZone)
	dueDate = strings.TrimSpace(dueDate)
	if dueDate == "" {
		dueDate = sourceDay.AddDate(0, 0, 1).Format(time.DateOnly)
	} else if parsed, err := time.Parse(time.DateOnly, dueDate); err != nil || parsed.Format(time.DateOnly) != dueDate {
		return AbeeTodoSchedule{}, fmt.Errorf("Abee TODO due date must be YYYY-MM-DD")
	}
	createAfter := day.Add(13 * time.Hour)
	if local.Hour() >= 12 {
		createAfter = day.AddDate(0, 0, 1).Add(6 * time.Hour)
	}
	return AbeeTodoSchedule{AssigneeOpenID: assigneeOpenID, DueDate: dueDate, CreateAfter: createAfter}, nil
}
