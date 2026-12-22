import type { BoardCard } from '@/api/workbenchApi';
import { taskPermissions, type IndependentTask, type TaskContext } from './taskManagementModel';
export function independentBoardCards(tasks: IndependentTask[], context: TaskContext, users: { value: string; label: string }[]): BoardCard[] {
    const cutoff = Date.now() - 7 * 86400000;
    return tasks.filter(task => task.status !== 'canceled' && task.spaceId === context.spaceId && task.assigneeId === context.userId && (task.status !== 'completed' || Boolean(task.completedAt && Date.parse(task.completedAt) >= cutoff))).map(task => ({
        id: task.id, kind: 'task', source: 'independent', canEdit: taskPermissions(task, context).edit, title: task.title, priority: task.priority, status: task.status as BoardCard['status'], hasMaterials: task.files.some(file => file.kind === 'document'), updatedAt: task.updatedAt, completedAt: task.completedAt, scheduleStart: task.startDate ?? undefined, scheduleEnd: task.endDate ?? undefined, assignee: { id: task.assigneeId, name: users.find(user => user.value === task.assigneeId)?.label ?? context.userName },
    }));
}
export function independentScheduleRows(tasks: IndependentTask[], filter: { start: string; end: string; userIds: string[]; restrictUsers?: boolean; keyword: string; includeCompleted: boolean }) {
    return tasks.filter(task => task.status !== 'canceled' && (filter.includeCompleted || task.status !== 'completed') && (!(filter.restrictUsers || filter.userIds.length) || filter.userIds.includes(task.assigneeId)) && task.title.toLocaleLowerCase().includes(filter.keyword.trim().toLocaleLowerCase()) && (!task.startDate || (task.startDate <= filter.end && task.endDate! >= filter.start))).map(task => ({ task, scheduled: Boolean(task.startDate && task.endDate), start: task.startDate && task.startDate < filter.start ? filter.start : task.startDate, end: task.endDate && task.endDate > filter.end ? filter.end : task.endDate }));
}
