package repo

import "time"

// AbeeTodoCompletionStart records the actual remote pre-read and attempt time.
// AlreadyDone is observational; it must never authorize another PATCH.
type AbeeTodoCompletionStart struct {
	TaskUpdatedAt time.Time
	ActivationAt  time.Time
	AttemptAt     time.Time
	AlreadyDone   bool
}
