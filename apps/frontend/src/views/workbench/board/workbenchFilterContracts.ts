// Source: .ray/docs/traces/FEAT-a9c8-workbench-filter-display.md and
// docs/specs/FEAT-a9c8-workbench-filter-display.spec.md.

export const WORKBENCH_QUICK_FILTERS = ['all', 'task', 'bug', 'unscheduled', 'overdue', 'due_today', 'starts_today'] as const;

export type WorkbenchQuickFilter = typeof WORKBENCH_QUICK_FILTERS[number];

export const WORKBENCH_DEFAULT_QUICK_FILTER: WorkbenchQuickFilter = 'all';

export interface WorkbenchBoardFilterRequest {
    quickFilter?: WorkbenchQuickFilter;
}

/** 待回复消息筛选：reply = 人工账号发出的消息，abee = Abee 机器人发出的消息。 */
export const WORKBENCH_MESSAGE_FILTERS = ['all', 'reply', 'abee'] as const;

export type WorkbenchMessageFilter = typeof WORKBENCH_MESSAGE_FILTERS[number];

export const WORKBENCH_DEFAULT_MESSAGE_FILTER: WorkbenchMessageFilter = 'all';

/** Independent per column and rendered group; expanded is the default. */
export type WorkbenchCollapsedGroups = ReadonlySet<string>;
