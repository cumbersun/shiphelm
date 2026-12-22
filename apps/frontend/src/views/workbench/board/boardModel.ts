import type { BoardCard, BoardStatus } from '@/api/workbenchApi';
import { parseWorkItemScheduleDate } from '@/views/requirement-lifecycle/workItemScheduleDate';

export const BOARD_COLUMNS: Array<{ status: BoardStatus; label: string; hint: string }> = [
    { status: 'pending', label: '待处理', hint: '尚未开始的工作' },
    { status: 'in_progress', label: '处理中', hint: '正在推进的工作' },
    { status: 'pending_review', label: '待完成', hint: '已产出交付物，等待验收' },
    { status: 'completed', label: '已完成', hint: '最近 7 天完成的工作项，不代表整个需求已完成' },
];

const TRANSITIONS: Record<BoardStatus, BoardStatus[]> = {
    pending: ['in_progress', 'completed'],
    in_progress: ['completed'],
    pending_review: ['completed'],
    completed: [],
};

export function canMoveCard(from: BoardStatus, to: BoardStatus, source?: 'independent', taskKind?: string) {
    if (source === 'independent') return from !== 'completed' && to !== 'pending_review' && from !== to;
    if (taskKind === 'operation') return from !== 'completed' && to === 'completed';
    return from !== to && TRANSITIONS[from].includes(to);
}

export function formatSchedule(start?: string | null, end?: string | null, taskKind?: string) {
    if (taskKind === 'operation') return end ? `${toDateInput(end).slice(5, 10)} 完成` : '设置排期';
    const short = (value?: string | null) => toDateInput(value).slice(5, 10).replace('-', '/');
    if (!start && !end) return '设置排期';
    if (start && end) return `${short(start)} - ${short(end)}`;
    return short(start || end);
}

export function toDateInput(value?: string | null) {
    return parseWorkItemScheduleDate(value)?.format('YYYY-MM-DD') ?? '';
}

export function isWorkbenchCardOverdue(card: BoardCard, referenceDay: string) {
    if (card.status === 'completed') return false;
    if (card.overdueHint) return true;
    if (card.kind === 'bug') return false;
    const scheduleDay = toDateInput(card.scheduleEnd || card.scheduleStart);
    return Boolean(scheduleDay && scheduleDay < referenceDay);
}
