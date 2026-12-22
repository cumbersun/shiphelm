import type { MissionTaskType, MissionAcceptanceData, AcceptanceResult } from '@/api/taskMissionApi';
import type { EntityViewConfig, FilterGroup } from '@/components/advanced-entity/advancedEntityTypes';
import type { BusinessLineCascaderOption } from '@/api/parentBusinessApi';
export const TASK_STATUSES = { pending: '待处理', in_progress: '处理中', completed: '已完成', canceled: '已取消' } as const;
export const TASK_STATUS_OPTIONS = { pending: TASK_STATUSES.pending, in_progress: TASK_STATUSES.in_progress, completed: TASK_STATUSES.completed };
export type TaskStatus = keyof typeof TASK_STATUSES;
export interface TaskContext { spaceId: string; userId: string; userName: string; admin?: boolean; }
export interface TaskDraft {
    title: string; description: string; status: TaskStatus; priority: 'P0' | 'P1' | 'P2' | 'P3';
    businessLineId: string; collaborationBusinessIds: string[]; iterationId: string | null; assigneeId: string; participantIds: string[]; estimate: number | null;
    startDate: string | null; endDate: string | null; followerIds: string[];
}
export interface TaskFile { id: string; name: string; url: string; kind: 'input' | 'document'; protected: boolean; }
export interface TaskActivity { id: string; authorId: string; authorName: string; content: string; createdAt: string; parentId?: string; mentionIds: string[]; kind: 'comment' | 'event'; }
export interface TaskPerson { value: string; label?: string; avatarUrl?: string; }
export interface IndependentTask extends TaskDraft {
    taskType?: MissionTaskType;
    acceptanceResult?: AcceptanceResult | null;
    acceptance?: MissionAcceptanceData | null;
    missionNo?: string;
    creatorName?: string; creatorAvatarUrl?: string;
    assigneeName?: string; assigneeAvatarUrl?: string;
    id: string; source: 'independent'; spaceId: string;
    creatorId: string; createdAt: string; updatedAt: string; completedAt?: string; version: number;
    people?: TaskPerson[];
    files: TaskFile[]; activity: TaskActivity[]; permissions: { edit: boolean; delete: boolean };
}
export interface TaskOptions { users: { value: string; label: string; avatarUrl?: string }[]; businessLines: BusinessLineCascaderOption[]; iterations: { value: string; label: string; startDate?: string; endDate?: string }[]; canCreate: boolean; }
export function newTaskDraft(context: TaskContext): TaskDraft {
    return { title: '', description: '', status: 'pending', priority: 'P2', businessLineId: '', collaborationBusinessIds: [], iterationId: null, assigneeId: context.userId, participantIds: [], estimate: null, startDate: null, endDate: null, followerIds: [] };
}
/** 排期首次填写完整时补默认人天；已有预估工时（含 0）保留，允许人工调整。 */
export function withTaskScheduleEstimate(task: TaskDraft): TaskDraft {
    if (task.estimate !== null || !task.startDate || !task.endDate) return task;
    const days = (Date.parse(task.endDate) - Date.parse(task.startDate)) / 86_400_000 + 1;
    return Number.isFinite(days) && days >= 1 ? { ...task, estimate: days } : task;
}
export function validateTask(task: TaskDraft): Record<string, string> {
    const errors: Record<string, string> = {};
    if (!task.title.trim() || Array.from(task.title.trim()).length > 100) errors.title = '任务名称必填，最多 100 字';
    if (!task.businessLineId) errors.businessLineId = '请选择主导业务线';
    if (!task.assigneeId) errors.assigneeId = '请选择经办人';
    if (!['P0', 'P1', 'P2', 'P3'].includes(task.priority)) errors.priority = '请选择优先级';
    if (task.estimate !== null && (!Number.isFinite(task.estimate) || task.estimate < 0 || Math.abs(task.estimate * 10 - Math.round(task.estimate * 10)) > 1e-8)) errors.estimate = '预估工时须为非负数，最小单位 0.1 人天';
    if (Boolean(task.startDate) !== Boolean(task.endDate) || (task.startDate && task.endDate && task.endDate < task.startDate)) errors.schedule = '请填写完整排期，完成日期不得早于开始日期';
    return errors;
}
export function canTransition(from: TaskStatus, to: TaskStatus) { return !['completed', 'canceled'].includes(from) && from !== to && to in TASK_STATUSES; }
export function taskPermissions(task: IndependentTask, context: TaskContext) {
    if (task.spaceId !== context.spaceId) return { edit: false, delete: false };
    return { edit: task.permissions.edit, delete: task.permissions.delete };
}
export function matchesTaskFilter(task: IndependentTask, group: FilterGroup): boolean {
    const matches = group.children.map(node => {
        if (node.type === 'group') return matchesTaskFilter(task, node);
        const value = node.field === 'taskType' ? task.taskType ?? 'normal' : node.field === 'acceptanceResult' && task.taskType === 'acceptance' ? task.acceptanceResult ?? task.acceptance?.result ?? 'unselected' : task[node.field as keyof IndependentTask];
        const values = Array.isArray(node.value) ? node.value : [node.value];
        const comparable = (input: unknown): string | number => {
            if (node.field === 'createdAt') {
                const date = new Date(typeof input === 'number' ? input : String(input));
                return Number.isNaN(date.getTime()) ? '' : date.toISOString().slice(0, 10);
            }
            return node.field === 'estimate' ? Number(input) : String(input ?? '');
        };
        const actual = comparable(value);
        const expected = comparable(node.value);
        const compare = typeof actual === 'number' && typeof expected === 'number' ? actual - expected : String(actual).localeCompare(String(expected));
        switch (node.op) {
            case 'eq': return String(value ?? '') === String(node.value ?? '');
            case 'neq': return String(value ?? '') !== String(node.value ?? '');
            case 'in': return values.includes(value);
            case 'notIn': return !values.includes(value);
            case 'contains': return String(value ?? '').toLocaleLowerCase().includes(String(node.value ?? '').toLocaleLowerCase());
            case 'notContains': return !String(value ?? '').includes(String(node.value ?? ''));
            case 'empty': return value == null || value === '';
            case 'notEmpty': return value != null && value !== '';
            case 'gt': return value != null && compare > 0;
            case 'gte': return value != null && compare >= 0;
            case 'lt': return value != null && compare < 0;
            case 'lte': return value != null && compare <= 0;
            case 'between': return value != null && actual >= comparable(values[0]) && actual <= comparable(values[1]);
            default: return false;
        }
    });
    return group.logic === 'or' ? matches.some(Boolean) : matches.every(Boolean);
}
export function queryTasks(tasks: IndependentTask[], context: TaskContext, config: EntityViewConfig) {
    const rows = tasks.filter(task => task.spaceId === context.spaceId
        && (!config.keyword || task.title.toLocaleLowerCase().includes(config.keyword.trim().toLocaleLowerCase()))
        && (config.baseView !== 'created' || task.creatorId === context.userId)
        && (config.baseView !== 'participating' || task.assigneeId === context.userId || task.participantIds.includes(context.userId))
        && (config.baseView !== 'following' || task.followerIds.includes(context.userId))
        && (!config.filter || matchesTaskFilter(task, config.filter)));
    return rows.sort((a, b) => {
        for (const rule of config.sort ?? [{ field: 'createdAt', order: 'desc' }]) {
            const av = a[rule.field as keyof IndependentTask], bv = b[rule.field as keyof IndependentTask];
            const delta = typeof av === 'number' && typeof bv === 'number' ? av - bv : String(av ?? '').localeCompare(String(bv ?? ''));
            if (delta) return rule.order === 'asc' ? delta : -delta;
        }
        return a.id.localeCompare(b.id);
    });
}

// Acceptance metadata never revalidates the generated title, source or schedule.
export function validateAcceptanceMetadata(draft: TaskDraft): Record<string, string> {
    const errors: Record<string,string> = {};
    if (!['P0','P1','P2','P3'].includes(draft.priority)) errors.priority = '请选择优先级';
    if (draft.estimate !== null && (!Number.isFinite(draft.estimate) || draft.estimate < 0 || Math.abs(draft.estimate * 10 - Math.round(draft.estimate * 10)) > 1e-8)) errors.estimate = '估分须为非负数，最小单位 0.1 人天';
    return errors;
}

export const TASK_TYPES = {normal: '普通任务', acceptance: '验收任务'} as const;
export const ACCEPTANCE_RESULTS = {passed: '通过', conditional_passed: '条件通过', failed: '不通过', not_required: '不需要复验', unselected: '未选择'} as const;
export function acceptanceResultLabel(task: IndependentTask): string {
    if (task.taskType !== 'acceptance') return '—';
    return ACCEPTANCE_RESULTS[task.acceptance?.result ?? task.acceptanceResult ?? 'unselected'];
}

export function missionExecutionDisabledReason(task: IndependentTask, context: TaskContext, busy: boolean): string {
    return busy ? '请先保存任务修改' : task.status === 'completed' ? '任务已完成'
        : task.status === 'canceled' ? '任务已取消' : !context.userId ? '当前用户未登录'
        : !task.assigneeId ? '未分配负责人' : task.assigneeId !== context.userId ? '非本人任务，无法执行' : '';
}
