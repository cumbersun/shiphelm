// Source: .ray/docs/traces/FEAT-d230-workbench-bugs.md and
// docs/specs/FEAT-d230-workbench-bugs.spec.md.

export const WORKBENCH_BUG_CARD_ID_PREFIX = 'bug:';

/** Only these existing platform states are included in this release. */
export const WORKBENCH_BUG_STATUSES = ['new', 'reopened', 'suspended', 'handling', 'resolved', 'closed'] as const;
export type WorkbenchBugStatus = typeof WORKBENCH_BUG_STATUSES[number];

export const WORKBENCH_BUG_COLUMN_BY_STATUS = {
    new: 'pending',
    reopened: 'pending',
    suspended: 'pending',
    handling: 'in_progress',
    resolved: 'pending_review',
    closed: 'completed',
} as const;

/** Target selection still requires the existing Bug FSM's legality check. */
export const WORKBENCH_BUG_TARGET_STATUS = {
    pending: 'reopened',
    in_progress: 'handling',
    pending_review: 'resolved',
    completed: 'closed',
} as const;

/** Mirrors backend types.AllowedBugStatusTransitions; never bypass it. */
export const WORKBENCH_BUG_ALLOWED_TRANSITIONS = {
    new: ['handling', 'resolved', 'suspended'],
    handling: ['resolved', 'suspended'],
    resolved: ['closed', 'reopened', 'suspended'],
    closed: ['reopened'],
    reopened: ['resolved', 'suspended'],
    suspended: ['handling', 'resolved'],
} as const satisfies Record<WorkbenchBugStatus, readonly WorkbenchBugStatus[]>;

export const WORKBENCH_PRODUCTION_BUG_PHASE = 'prod';
export const WORKBENCH_BUG_PRIORITY_BY_SEVERITY = {
    blocker: 'P0',
    critical: 'P1',
    major: 'P2',
    minor: 'P3',
    trivial: 'P4',
} as const;

/** Fixed groups cannot share the generic unlinked-requirement identity. */
export type WorkbenchBoardGroupKind = 'requirement' | 'production_bug' | 'unlinked_bug' | 'independent';
