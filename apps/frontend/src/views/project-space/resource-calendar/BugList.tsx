/**
 * @file src/views/project-space/resource-calendar/BugList.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 人员下拉面板中的未完成 BUG 列表，被 SchedulePersonRow.tsx 引用。
 * @owner totoro-wbe wick-fe
 */
import type { ScheduleBug } from '@/api/scheduleCalendarApi';
import { Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { getBugDrawerStatusLabel, getBugStatusTone } from './utils';

interface BugListProps {
    bugs: ScheduleBug[];
    /** 详情抽屉当前打开的 BUG，在列表中高亮 */
    activeBugId?: string | null;
    onOpenBug: (bug: ScheduleBug) => void;
}

/** 与未排期列表同一行结构：标题在左，状态在右 */
export function BugList({ bugs, activeBugId, onOpenBug }: BugListProps) {
    if (!bugs.length) return <EmptyState className="resource-calendar-person-panel-empty" label="暂无未完成 BUG 明细" />;
    return <>{bugs.map((bug) => (
        <button
            key={bug.bugId}
            type="button"
            className="resource-calendar-person-panel-item"
            aria-current={bug.bugId === activeBugId || undefined}
            title={bug.title}
            onClick={() => onOpenBug(bug)}
        >
            <span className="resource-calendar-person-panel-main">
                <span className="resource-calendar-person-panel-title">{bug.title}</span>
            </span>
            <Tag variant="status" tone={getBugStatusTone(bug.status)} className="resource-calendar-person-panel-tag !text-[12px]">
                {getBugDrawerStatusLabel(bug.status)}
            </Tag>
        </button>
    ))}</>;
}
