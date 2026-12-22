import dayjs from 'dayjs';
import { BoardTrackBackdrop } from '../resource-calendar/SchedulePersonRow';
import { getClippedScheduleSpan } from '../resource-calendar/utils';
import type { IndependentTask } from './taskManagementModel';
import { independentScheduleRows } from './taskProjections';
interface Props {
    tasks: IndependentTask[]; start: string; end: string; datesCount: number; width: number;
    userIds: string[]; restrictUsers?: boolean; keyword: string; includeCompleted: boolean;
    names: Record<string, string>; onOpen: (id: string) => void;
}
export function IndependentScheduleRows({ tasks, start, end, datesCount, width, userIds, restrictUsers, keyword, includeCompleted, names, onOpen }: Props) {
    const rows = independentScheduleRows(tasks, { start, end, userIds, restrictUsers, keyword, includeCompleted });
    const users = [...new Set(rows.map(row => row.task.assigneeId))];
    const dates = Array.from({ length: datesCount }, (_, index) => dayjs(start).add(index, 'day'));
    return <>{users.map(userId => {
        const items = rows.filter(row => row.task.assigneeId === userId);
        return <div className="contents" key={userId}>
            <div className="resource-calendar-board-person-cell" style={{ padding: 12 }}><strong>{names[userId] ?? userId}</strong><div className="text-xs">独立任务 · {items.length} 项</div></div>
            <div className="resource-calendar-board-track" style={{ gridColumn: `2 / span ${datesCount}`, width: datesCount * width, minHeight: items.length * 36 + 24, position: 'relative' }}>
                <BoardTrackBackdrop dates={dates} dateColumnWidth={width} todayIndex={dates.findIndex(date => date.isSame(dayjs(), 'day'))} />
                {items.map((row, index) => {
                    const span = getClippedScheduleSpan(row.task.startDate ?? undefined, row.task.endDate ?? undefined, dayjs(start), dayjs(end));
                    return <button key={row.task.id} type="button" title={`${row.task.title} · ${row.task.estimate == null ? '未预估工时' : `${row.task.estimate} 人天`}`} onClick={() => onOpen(row.task.id)} className="truncate rounded px-2 text-left text-xs" style={{ position: 'absolute', top: 12 + index * 36, height: 28, left: span ? span.startIndex * width : 8, width: span ? span.spanDays * width - 4 : Math.min(260, datesCount * width - 16), background: 'var(--app-accent-soft)', color: 'var(--app-text)' }}>{row.scheduled ? row.task.title : `未排期 · ${row.task.title}`} · {row.task.estimate == null ? '未预估工时' : `${row.task.estimate} 人天`}</button>;
                })}
            </div>
        </div>;
    })}</>;
}
