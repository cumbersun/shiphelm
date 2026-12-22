import type {
    CardLifecycleStatus,
    Requirement,
    WorkItem,
} from '@/types/requirementWorkflow';
import { parseWorkItemScheduleDate, serializeWorkItemScheduleDate } from './workItemScheduleDate';

const DAY_MS = 24 * 60 * 60 * 1000;

interface RequirementNodeContext {
    cardId: string;
    nodeId: string;
    title: string;
    phaseName: string;
    phaseOrder: number;
    sortOrder: number;
}

export interface RequirementScheduleGanttTask {
    id: string;
    workItemId: string;
    cardId: string;
    nodeId: string;
    taskTitle: string;
    assigneeUserId: string;
    assigneeName: string;
    assigneeAvatarUrl?: string;
    nodeTitle: string;
    phaseName: string;
    phaseOrder: number;
    sortOrder: number;
    status: CardLifecycleStatus;
    statusText: string;
    plannedStartAt: number;
    plannedEndAt: number;
    durationDays: number;
    startDate: Date;
    endDate: Date;
    isUnscheduled: boolean;
}

export interface RequirementScheduleGanttNode {
    id: string;
    cardId: string;
    nodeId: string;
    title: string;
    phaseName: string;
    phaseOrder: number;
    sortOrder: number;
    taskIds: string[];
    taskCount: number;
    completedCount: number;
    progress: number;
    startDate: Date;
    endDate: Date;
}

export interface RequirementScheduleGanttModel {
    nodes: RequirementScheduleGanttNode[];
    tasks: RequirementScheduleGanttTask[];
    taskCount: number;
    links: Array<{
        id: string;
        source: string;
        target: string;
        type: string;
    }>;
}

export interface ScheduleTaskDateChange {
    taskId: string;
    startDate: Date;
    endDate: Date;
}

export interface WorkItemSchedulePatchFromGantt {
    workItemId: string;
    plannedStartAt: string;
    plannedEndAt: string;
}

export function buildRequirementScheduleGanttModelFromWorkItems(
    requirement: Requirement,
    workItems: WorkItem[],
    fallbackStartDate = new Date(),
): RequirementScheduleGanttModel {
    const contextMap = buildRequirementNodeContextMap(requirement);
    const fallbackStartAt = dateToUnixSeconds(startOfLocalDay(fallbackStartDate));
    const tasks = workItems
        .map((item) => buildGanttTask(item, contextMap, fallbackStartAt))
        .filter((task): task is RequirementScheduleGanttTask => Boolean(task))
        .sort(compareGanttTasks);

    return {
        nodes: buildGanttNodes(tasks),
        tasks,
        taskCount: tasks.length,
        links: [],
    };
}

export function buildWorkItemSchedulePatchFromTaskDateChange(
    model: RequirementScheduleGanttModel,
    change: ScheduleTaskDateChange,
): WorkItemSchedulePatchFromGantt | null {
    const task = model.tasks.find((item) => item.id === change.taskId);
    if (!task) return null;

    const startDate = startOfLocalDay(change.startDate);
    const exclusiveEndDate = startOfLocalDay(change.endDate);
    const inclusiveEndDate = addCalendarDays(exclusiveEndDate, -1);
    const safeEndDate = inclusiveEndDate.getTime() < startDate.getTime()
        ? startDate
        : inclusiveEndDate;

    return {
        workItemId: task.workItemId,
        plannedStartAt: serializeWorkItemScheduleDate(formatDateForPatch(startDate), 'start')!,
        plannedEndAt: serializeWorkItemScheduleDate(formatDateForPatch(safeEndDate), 'end')!,
    };
}

function buildRequirementNodeContextMap(requirement: Requirement): Map<string, RequirementNodeContext> {
    const map = new Map<string, RequirementNodeContext>();
    const remember = (key: unknown, context: RequirementNodeContext) => {
        const normalized = normalizeId(key);
        if (normalized) map.set(normalized, context);
    };

    for (const phase of requirement.phases ?? []) {
        for (const card of phase.cards ?? []) {
            const cardId = normalizeId(card.cardId) || normalizeId(card.id) || normalizeId(card.nodeCode);
            if (!cardId) continue;
            const state = requirement.cards?.[cardId];
            const context: RequirementNodeContext = {
                cardId,
                nodeId: normalizeId(card.requirementNodeId) || normalizeId(card.nodeId) || normalizeId(state?.requirementNodeId),
                title: card.title || state?.title || cardId,
                phaseName: card.phaseName || state?.phaseName || phase.phaseName || '未分组',
                phaseOrder: state?.phaseOrder ?? phase.phaseOrder ?? Number.MAX_SAFE_INTEGER,
                sortOrder: state?.sortOrder ?? card.sortOrder ?? Number.MAX_SAFE_INTEGER,
            };
            remember(cardId, context);
            remember(card.id, context);
            remember(card.nodeId, context);
            remember(card.nodeCode, context);
            remember(card.requirementNodeId, context);
            remember(state?.id, context);
            remember(state?.cardId, context);
            remember(state?.nodeId, context);
            remember(state?.nodeCode, context);
            remember(state?.requirementNodeId, context);
        }
    }

    for (const [cardId, state] of Object.entries(requirement.cards ?? {})) {
        if (map.has(cardId)) continue;
        const context: RequirementNodeContext = {
            cardId,
            nodeId: normalizeId(state.requirementNodeId) || normalizeId(state.nodeId),
            title: state.title || cardId,
            phaseName: state.phaseName || '未分组',
            phaseOrder: state.phaseOrder ?? Number.MAX_SAFE_INTEGER,
            sortOrder: state.sortOrder ?? Number.MAX_SAFE_INTEGER,
        };
        remember(cardId, context);
        remember(state.id, context);
        remember(state.cardId, context);
        remember(state.nodeId, context);
        remember(state.nodeCode, context);
        remember(state.requirementNodeId, context);
    }

    return map;
}

function buildGanttTask(
    item: WorkItem,
    contextMap: Map<string, RequirementNodeContext>,
    fallbackStartAt: number,
): RequirementScheduleGanttTask | null {
    if (!item.id) return null;
    const cardId = resolveWorkItemCardId(item);
    const context = resolveWorkItemContext(item, contextMap);
    const sourceStartAt = normalizeDateToUnixSeconds(item.plannedStartAt);
    const sourceEndAt = normalizeDateToUnixSeconds(item.plannedEndAt);
    const isUnscheduled = sourceStartAt == null;
    const plannedStartAt = sourceStartAt ?? fallbackStartAt;
    const plannedEndAt = Math.max(plannedStartAt, sourceEndAt ?? plannedStartAt);
    const nodeId = normalizeId(item.requirementNodeId) || context?.nodeId || cardId;
    const nodeTitle = item.nodeTitle || context?.title || cardId || '未关联节点';

    return {
        id: item.id,
        workItemId: item.id,
        cardId: cardId || context?.cardId || nodeId,
        nodeId,
        taskTitle: item.title || nodeTitle,
        assigneeUserId: item.assigneeUserId || '',
        assigneeName: item.assigneeName || item.assigneeUserKey || '未分配',
        assigneeAvatarUrl: item.assigneeAvatarUrl || undefined,
        nodeTitle,
        phaseName: context?.phaseName || '未分组',
        phaseOrder: context?.phaseOrder ?? Number.MAX_SAFE_INTEGER,
        sortOrder: context?.sortOrder ?? Number.MAX_SAFE_INTEGER,
        status: normalizeWorkItemStatus(item.status),
        statusText: workItemStatusText(item.status),
        plannedStartAt,
        plannedEndAt,
        durationDays: getInclusiveDurationDays(plannedStartAt, plannedEndAt),
        startDate: new Date(plannedStartAt * 1000),
        endDate: addCalendarDays(new Date(plannedEndAt * 1000), 1),
        isUnscheduled,
    };
}

function resolveWorkItemContext(
    item: WorkItem,
    contextMap: Map<string, RequirementNodeContext>,
): RequirementNodeContext | undefined {
    return [
        item.nodeCode,
        item.extra?.cardId,
        item.requirementNodeId,
    ]
        .map((value) => contextMap.get(normalizeId(value)))
        .find(Boolean);
}

function resolveWorkItemCardId(item: WorkItem): string {
    const extraCardId = item.extra?.cardId;
    return normalizeId(item.nodeCode)
        || normalizeId(typeof extraCardId === 'string' ? extraCardId : '')
        || normalizeId(item.requirementNodeId);
}

function normalizeWorkItemStatus(status: string): CardLifecycleStatus {
    if (status === 'completed') return 'done';
    if (status === 'in_progress' || status === 'running') return 'active';
    if (status === 'skipped') return 'skipped';
    return 'pending';
}

function workItemStatusText(status: string): string {
    if (status === 'completed') return '已完成';
    if (status === 'in_progress' || status === 'running') return '进行中';
    if (status === 'skipped') return '已跳过';
    return '待开始';
}

function compareGanttTasks(a: RequirementScheduleGanttTask, b: RequirementScheduleGanttTask): number {
    if (a.phaseOrder !== b.phaseOrder) return a.phaseOrder - b.phaseOrder;
    if (a.sortOrder !== b.sortOrder) return a.sortOrder - b.sortOrder;
    if (a.nodeTitle !== b.nodeTitle) return a.nodeTitle.localeCompare(b.nodeTitle);
    if (a.plannedStartAt !== b.plannedStartAt) return a.plannedStartAt - b.plannedStartAt;
    return a.taskTitle.localeCompare(b.taskTitle);
}

function buildGanttNodes(tasks: RequirementScheduleGanttTask[]): RequirementScheduleGanttNode[] {
    const map = new Map<string, {
        cardId: string;
        nodeId: string;
        title: string;
        phaseName: string;
        phaseOrder: number;
        sortOrder: number;
        tasks: RequirementScheduleGanttTask[];
    }>();

    for (const task of tasks) {
        const key = task.nodeId || task.cardId || task.nodeTitle;
        const existing = map.get(key);
        if (existing) {
            existing.tasks.push(task);
            continue;
        }
        map.set(key, {
            cardId: task.cardId,
            nodeId: task.nodeId,
            title: task.nodeTitle,
            phaseName: task.phaseName,
            phaseOrder: task.phaseOrder,
            sortOrder: task.sortOrder,
            tasks: [task],
        });
    }

    return [...map.entries()]
        .map(([key, group]) => {
            const firstTask = group.tasks[0];
            const startDate = group.tasks.reduce((min, task) => (
                task.startDate.getTime() < min.getTime() ? task.startDate : min
            ), firstTask.startDate);
            const endDate = group.tasks.reduce((max, task) => (
                task.endDate.getTime() > max.getTime() ? task.endDate : max
            ), firstTask.endDate);
            const completedCount = group.tasks.filter((task) => task.status === 'done').length;
            return {
                id: `node:${key}`,
                cardId: group.cardId,
                nodeId: group.nodeId,
                title: group.title,
                phaseName: group.phaseName,
                phaseOrder: group.phaseOrder,
                sortOrder: group.sortOrder,
                taskIds: group.tasks.map((task) => task.id),
                taskCount: group.tasks.length,
                completedCount,
                progress: group.tasks.length === 0 ? 0 : completedCount / group.tasks.length,
                startDate,
                endDate,
            };
        })
        .sort((a, b) => {
            if (a.phaseOrder !== b.phaseOrder) return a.phaseOrder - b.phaseOrder;
            if (a.sortOrder !== b.sortOrder) return a.sortOrder - b.sortOrder;
            return a.title.localeCompare(b.title);
        });
}

function normalizeDateToUnixSeconds(value?: string | number | null): number | undefined {
    const date = parseWorkItemScheduleDate(value);
    return date ? date.unix() : undefined;
}

function dateToUnixSeconds(date: Date): number {
    return Math.floor(date.getTime() / 1000);
}

function addCalendarDays(date: Date, days: number): Date {
    const next = new Date(date.getTime());
    next.setDate(next.getDate() + days);
    return next;
}

function getInclusiveDurationDays(plannedStartAt: number, plannedEndAt: number): number {
    const diffDays = Math.round((plannedEndAt - plannedStartAt) / (DAY_MS / 1000));
    return Math.max(1, diffDays + 1);
}

function startOfLocalDay(date: Date): Date {
    const next = new Date(date.getTime());
    next.setHours(0, 0, 0, 0);
    return next;
}

function formatDateForPatch(date: Date): string {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
}

function normalizeId(value: unknown): string {
    if (value == null) return '';
    return String(value).trim();
}
