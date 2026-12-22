// Package contract contains importable permission reconcile contracts.
//
// Contract source: docs/specs/FEAT-c91e-permission-reconcile.spec.md
// Requirement source: production one-time permission reconciliation requested
// on 2026-08-24.
package contract

import "time"

type PermissionReconcileStatus string

const (
	PermissionReconcilePending   PermissionReconcileStatus = "pending"
	PermissionReconcileRunning   PermissionReconcileStatus = "running"
	PermissionReconcileCompleted PermissionReconcileStatus = "completed"
	PermissionReconcileFailed    PermissionReconcileStatus = "failed"
)

type PermissionReconcileJob struct {
	Env             string
	Generation      string
	Status          PermissionReconcileStatus
	LeaseOwner      string
	LeaseUntil      *time.Time
	GroupCursor     string
	UserCursor      string
	GroupsProcessed int64
	UsersProcessed  int64
	LastError       string
	StartedAt       *time.Time
	CompletedAt     *time.Time
	UpdatedAt       time.Time
}
