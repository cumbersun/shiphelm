package domain

import "time"

type Outcome string

const (
	OutcomeCreated               Outcome = "CREATED"
	OutcomeUpdated               Outcome = "UPDATED"
	OutcomeDeleted               Outcome = "DELETED"
	OutcomeUnchanged             Outcome = "UNCHANGED"
	OutcomeUnsupported           Outcome = "UNSUPPORTED"
	OutcomeStaleDuringProcessing Outcome = "STALE_DURING_PROCESSING"
)

type ProcessResult struct {
	Outcome           Outcome
	Ref               ObjectRef
	SourceFingerprint string
	ParseID           string
	UnitsWritten      int
	ChunksWritten     int
	Duration          time.Duration
}
