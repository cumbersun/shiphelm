/**
 * @file src/components/advanced-entity/entityListTagModel.ts
 * @module advanced-entity
 * @description 高级实体列表标签的状态映射与展示模型。
 * @owner Steve-Tools-FE, beckham-be, miquel-fe, wick-fe
 */
import type { TagPriorityTone, TagStatusTone } from '@/ui';

/** Bug 状态标签可用的 tone：三档状态色 + 强调用的 P0 红。 */
export type BugStatusTagTone = TagStatusTone | 'p0';
import type { BugSeverity, BugStatus } from '@/types/bug';
import type { Priority, RequirementWorkflowStatus } from '@/types/requirementWorkflow';
import { PRIORITY_MAP, REQUIREMENT_STATUS_MAP } from '@/views/requirement-lifecycle/constants';
import { getProjectListStatusMeta } from '@/views/project-space/project-manage/table/ProjectSpaceProjectsPageModel';

/**
 * Bug 状态标签真源：列表标签、需求详情 Bug 面板、Bug 详情页状态图标共用。
 * 「已解决」用 P0 红以便和终态「已关闭」的灰区分开。
 */
export const BUG_STATUS_LABELS: Record<BugStatus, { label: string; tone: BugStatusTagTone }> = {
    new: { label: '新建', tone: 'warning' },
    handling: { label: '处理中', tone: 'success' },
    resolved: { label: '已解决', tone: 'p0' },
    verifying: { label: '验证中', tone: 'success' },
    closed: { label: '已关闭', tone: 'muted' },
    reopened: { label: '重新打开', tone: 'warning' },
    rejected: { label: '已拒绝', tone: 'muted' },
    suspended: { label: '已挂起', tone: 'warning' },
};

export const BUG_SEVERITY_TONE: Record<BugSeverity, TagPriorityTone> = {
    blocker: 'p0',
    critical: 'p1',
    major: 'p2',
    minor: 'p3',
    trivial: 'p3',
};

export const BUG_SEVERITY_CODE: Record<BugSeverity, string> = {
    blocker: 'P0',
    critical: 'P1',
    major: 'P2',
    minor: 'P3',
    trivial: 'P4',
};

const TASK_STATUS_META: Record<string, { label: string; tone: TagStatusTone }> = {
    pending: { label: '待处理', tone: 'warning' },
    in_progress: { label: '处理中', tone: 'success' },
    completed: { label: '已完成', tone: 'muted' },
    skipped: { label: '已跳过', tone: 'muted' },
};

export function resolveTaskStatusMeta(status: string, displayLabel?: string): { label: string; tone: TagStatusTone } {
    return TASK_STATUS_META[status] ?? { label: displayLabel || status, tone: 'muted' };
}

export function resolveRequirementNodeStatusMeta(
    status: string,
    statusText?: string,
): { label: string; tone: TagStatusTone } {
    if (status === 'completed') return { label: REQUIREMENT_STATUS_MAP.completed.label, tone: 'muted' };
    if (status === 'terminated') return { label: REQUIREMENT_STATUS_MAP.terminated.label, tone: 'muted' };
    return { label: statusText?.trim() || REQUIREMENT_STATUS_MAP.in_progress.label, tone: 'success' };
}

export const CLIENT_TYPE_VISIBLE_COUNT = 2;

export function parseEntityClientTypes(raw: unknown): string[] {
    if (Array.isArray(raw)) {
        return raw.map((value) => String(value).trim()).filter(Boolean);
    }
    if (typeof raw === 'string' && raw.trim()) {
        return raw.split(/[,、]/).map((value) => value.trim()).filter(Boolean);
    }
    return [];
}

export function resolveClientTypeLabels(
    types: string[],
    dict?: Record<string, string>,
): string[] {
    return types.map((type) => dict?.[type] ?? type);
}

export function resolvePriorityTone(priority: string): TagPriorityTone {
    const normalized = String(priority ?? 'P3').toLowerCase();
    if (normalized === 'p0' || normalized === 'p1' || normalized === 'p2' || normalized === 'p3') {
        return normalized;
    }
    return 'p3';
}

export function resolveEntityPriorityMeta(priority: string) {
    return PRIORITY_MAP[priority as Priority];
}

export function resolveProjectStatusTone(status: string): TagStatusTone {
    const meta = getProjectListStatusMeta(status);
    if (meta.key === 'in_progress') return 'success';
    if (meta.key === 'planning') return 'warning';
    return 'muted';
}

export function resolveRequirementQueryViewStatusMeta(
    raw: string,
    display: string,
    lifecycleStatus?: string,
): { label: string; tone: TagStatusTone } | null {
    const lifecycleMeta = lifecycleStatus
        ? REQUIREMENT_STATUS_MAP[lifecycleStatus as RequirementWorkflowStatus]
        : undefined;

    if (lifecycleMeta && (lifecycleMeta.label === '已完成' || lifecycleMeta.label === '已终止')) {
        return { label: lifecycleMeta.label, tone: 'muted' };
    }

    const statusMeta = REQUIREMENT_STATUS_MAP[raw as RequirementWorkflowStatus];
    if (statusMeta) {
        return {
            label: statusMeta.label,
            tone: raw === 'in_progress' ? 'success' : 'muted',
        };
    }

    if (raw.trim()) {
        return resolveRequirementNodeStatusMeta(lifecycleStatus || 'in_progress', display);
    }

    if (lifecycleMeta) {
        return {
            label: lifecycleMeta.label,
            tone: lifecycleStatus === 'in_progress' ? 'success' : 'muted',
        };
    }

    if (display === '-') return null;
    return resolveRequirementNodeStatusMeta(lifecycleStatus || 'in_progress', display);
}
