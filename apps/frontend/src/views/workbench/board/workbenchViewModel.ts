import dayjs from 'dayjs';
import type { BoardCard, BoardColumn } from '@/api/workbenchApi';
import { BOARD_COLUMNS, isWorkbenchCardOverdue, toDateInput } from './boardModel';
import { workbenchCardProgress } from './workbenchProgressPresentation';
import { serializeWorkItemScheduleDate } from '@/views/requirement-lifecycle/workItemScheduleDate';
import { taskProgressStatusLabel } from '@/utils/taskProgressPresentation';

export const modes = { board: '看板', list: '列表', calendar: '日历' } as const;
export type WorkbenchMode = keyof typeof modes;
export const modePreference = 'workbench.personal.display-mode';
export function initialMode(): WorkbenchMode {
    try {
        const saved = localStorage.getItem(modePreference);
        if (saved === 'list' || saved === 'calendar') return saved;
    } catch { /* Storage is optional. */ }
    return 'board';
}

export const statusLabel = (card: BoardCard) => BOARD_COLUMNS.find(s => s.status === card.status)?.label;
export const cardKey = (card: BoardCard) => (card.source ?? card.kind) + ':' + card.id;
export const itemNumber = (card: BoardCard) => card.bug?.bugNo || card.missionNo || card.workItemNo;
/** Search the shared snapshot without changing its recommendation or group order. */
export function searchWorkbenchColumns(columns: BoardColumn[], keyword: string): BoardColumn[] {
    const query = keyword.trim().toLocaleLowerCase();
    if (!query) return columns;
    return columns.map(column => {
        const groups = column.groups.map(group => ({ ...group, cards: group.cards.filter(card =>
            [card.title, itemNumber(card), card.parentRequirementTitle, card.parentRequirementNo, group.requirementTitle]
                .some(value => value?.toLocaleLowerCase().includes(query))) })).filter(group => group.cards.length > 0);
        return { ...column, groups, count: groups.reduce((total, group) => total + group.cards.length, 0) };
    });
}

/** Filter the complete personal snapshot, preserving server ordering and cached data. */
export function filterWorkbenchFocusColumns(columns: BoardColumn[], now: number): BoardColumn[] {
    const referenceDay = toDateInput(new Date(now).toISOString());
    const visible = (card: BoardCard) => {
        if (card.kind === 'bug') {
            if (card.status === 'completed') return false;
            if (card.overdueHint) return true;
            const progress = card.bugProgress;
            if (progress?.calculationState !== 'VALID' || !progress.deadlineAt) return false;
            const deadline = Date.parse(progress.deadlineAt);
            if (!Number.isFinite(deadline)) return false;
            // A midnight deadline denotes the preceding day's 24:00 (Bug SLA B09/B10).
            return deadline <= now || toDateInput(new Date(deadline - 1).toISOString()) === referenceDay;
        }
        if (isWorkbenchCardOverdue(card, referenceDay)) return true;
        const start = toDateInput(card.scheduleStart);
        const end = toDateInput(card.scheduleEnd);
        return Boolean(start && end && start <= referenceDay && referenceDay <= end);
    };
    return columns.map(column => {
        const groups = column.groups.map(group => ({ ...group, cards: group.cards.filter(visible) }))
            .filter(group => group.cards.length > 0);
        return { ...column, groups, count: groups.reduce((total, group) => total + group.cards.length, 0) };
    });
}

export const editable = (card: BoardCard) => card.canEdit !== false && (card.status !== 'completed' || card.source === 'independent' || card.kind === 'bug');
export const deadlineOnly = (card: BoardCard) => card.kind === 'task' && card.source !== 'independent' && card.taskKind === 'operation';
export const aiReview = (card: BoardCard) => card.kind === 'task' && card.source !== 'independent' && card.workItemType?.trim().toLowerCase() === 'review';
export const canSchedule = (card: BoardCard) => editable(card) && card.kind !== 'bug' && !aiReview(card);
export function advice(card: BoardCard) {
    const p = workbenchCardProgress(card);
    if (!p) return '';
    if (card.kind === 'bug' && p.calculationState !== 'VALID') return p.calculationState === 'DATA_ERROR' ? '判断信息异常' : '正在更新判断';
    return [taskProgressStatusLabel(p), p.actionText].filter(Boolean).join(' · ');
}

export interface Dates { start: string; end: string }
export const today = () => toDateInput(new Date().toISOString());
export const shiftDay = (day: string, offset: number) => dayjs(day).add(offset, 'day').format('YYYY-MM-DD');
export function datesOf(card: BoardCard): Dates {
    return { start: deadlineOnly(card) ? '' : toDateInput(card.scheduleStart), end: toDateInput(card.scheduleEnd) };
}
/** Bugs appear on their creation day; this is not an editable schedule. */
export function calendarDatesOf(card: BoardCard): Dates {
    if (card.kind !== 'bug') return datesOf(card);
    const day = toDateInput(card.createdAt);
    return { start: day, end: day };
}
export function periodWeeks(anchor: string, month: boolean) {
    const date = dayjs(anchor);
    const monday = (d: dayjs.Dayjs) => d.subtract((d.day() + 6) % 7, 'day');
    const first = monday(month ? date.startOf('month') : date);
    const count = month ? Math.floor(date.endOf('month').startOf('day').diff(first, 'day') / 7) + 1 : 1;
    return Array.from({ length: count }, (_, w) => Array.from({ length: 7 }, (_, d) => first.add(7 * w + d, 'day').format('YYYY-MM-DD')));
}

/** Keep weekday alignment; cells outside the selected interval are masked by the view. */
export function rangeWeeks(range: Dates) {
    const first = periodWeeks(range.start, false)[0][0];
    const count = Math.floor(dayjs(range.end).diff(dayjs(first), 'day') / 7) + 1;
    return Array.from({ length: count }, (_, week) => Array.from({ length: 7 }, (_, day) => shiftDay(first, week * 7 + day)));
}

export interface CalendarItem extends Dates { card: BoardCard }
export interface Segment { item: CalendarItem; from: number; to: number; lane: number }
/** A day's membership is always in board order. Month segments may join only at the same visible rank. */
export function layoutWeek(items: CalendarItem[], days: string[], month: boolean) {
    const byDay: CalendarItem[][] = days.map(() => []);
    const segments: Segment[] = [];
    const nextLane = Array<number>(7).fill(0);
    for (const item of items) {
        const first = item.start || item.end;
        const last = item.end || item.start;
        if (!first || last < days[0] || first > days[6]) continue;
        const from = days.findIndex(d => d >= first);
        const to = days.filter(d => d <= last).length - 1;
        if (from > to) continue;
        const lane = Math.max(...nextLane.slice(from, to + 1));
        for (let i = from; i <= to; i++) byDay[i].push(item);
        if (!month) {
            segments.push({ item, from, to, lane });
            nextLane.fill(lane + 1, from, to + 1);
        }
    }
    if (month) for (let lane = 0; lane < 3; lane++) {
        for (let from = 0; from < 7; from++) {
            const item = byDay[from][lane];
            if (!item) continue;
            let to = from;
            while (to < 6 && byDay[to + 1][lane] === item) to++;
            segments.push({ item, from, to, lane });
            from = to;
        }
    }
    return { byDay, segments, lanes: month ? 3 : Math.max(1, ...nextLane) };
}

/** Reserve the active bar's lane and push only overlapping neighbours down.
 * This is visual preview; neighbours retain their dates and canonical board order. */
export function layoutWeekPreview(items: CalendarItem[], days: string[], month: boolean, active?: { card: BoardCard; dates?: Dates } | null) {
    const layout = layoutWeek(items, days, month);
    if (!active?.dates) return layout;
    const key = cardKey(active.card);
    const original = layout.segments.find(segment => cardKey(segment.item.card) === key);
    const reserved = layoutWeek([{ card: active.card, ...active.dates }], days, false).segments
        .map(segment => ({ ...segment, lane: original?.lane ?? 0 }));
    const occupied: Segment[] = [...reserved];
    const remaining = layout.segments.filter(segment => cardKey(segment.item.card) !== key);
    for (const segment of remaining) {
        let lane = segment.lane;
        while (occupied.some(other => other.lane === lane && other.from <= segment.to && other.to >= segment.from)) lane++;
        occupied.push({ ...segment, lane });
    }
    const projected = items.map(item => cardKey(item.card) === key ? { ...item, ...active.dates! } : item);
    if (!projected.some(item => cardKey(item.card) === key)) projected.push({ card: active.card, ...active.dates });
    return { byDay: layoutWeek(projected, days, month).byDay,
        segments: occupied, lanes: Math.max(month ? 3 : 1, ...occupied.map(segment => segment.lane + 1)) };
}

export type DragAction = 'move' | 'start' | 'end' | 'schedule';
export function dragDates(card: BoardCard, action: DragAction, origin: string, target: string): Dates {
    const { start, end } = datesOf(card);
    if (action === 'schedule') return { start: deadlineOnly(card) ? '' : target, end: target };
    if (action === 'start') return { start: end && target > end ? end : target, end };
    if (action === 'end') return { start, end: start && target < start ? start : target };
    const delta = dayjs(target).diff(dayjs(origin), 'day');
    return { start: start && shiftDay(start, delta), end: end && shiftDay(end, delta) };
}
export type SaveSchedule = (card: BoardCard, start?: string, end?: string) => Promise<{ updatedAt?: string }>;
export function saveDates(save: SaveSchedule, card: BoardCard, dates: Dates) {
    return save(card, deadlineOnly(card) ? card.scheduleStart : serializeWorkItemScheduleDate(dates.start, 'start') ?? undefined,
        serializeWorkItemScheduleDate(dates.end, 'end') ?? undefined);
}
