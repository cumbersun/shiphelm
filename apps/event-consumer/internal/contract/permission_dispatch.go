// Package contract contains importable permission dispatch contracts.
//
// Contract source: docs/specs/FEAT-b7e2-permission-dispatch-throttle.spec.md
// Requirement source: protect Nexus from permission reconcile bursts requested
// on 2026-08-25.
package contract

import "time"

type PermissionDispatchLane string

const (
	PermissionBackfillLane            PermissionDispatchLane = "backfill"
	DefaultPermissionBackfillInterval                        = time.Second
)
