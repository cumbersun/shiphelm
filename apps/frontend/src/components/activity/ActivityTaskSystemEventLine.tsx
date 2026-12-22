import type { ActivityDisplaySnapshot, ActivityTimelineItem } from '@/api/activityApi';
import { ActivitySystemEventRow, SystemEventValueChip } from './activitySystemEventShared';
import { ActivityAcceptanceEventAction, isProductAcceptanceEvent } from './ActivityAcceptanceEventAction';

const TASK_STATUS_LABEL: Record<string, string> = {
    pending: '待开始',
    created: '待开始',
    opened: '待开始',
    todo: '待开始',
    in_progress: '进行中',
    running: '进行中',
    doing: '进行中',
    active: '进行中',
    completed: '已完成',
    done: '已完成',
};

const MISSION_STATUS_LABEL: Record<string, string> = {
    pending: '待启动', in_progress: '处理中', completed: '已完成', canceled: '已取消',
};

function resolveTaskChipDisplay(value: ActivityDisplaySnapshot, mission = false) {
    if (value.type !== 'status') return value.display;
    const mapped = (mission ? MISSION_STATUS_LABEL : TASK_STATUS_LABEL)[String(value.raw ?? value.display).trim().toLowerCase()];
    return mapped || value.display;
}

function TaskSystemEventChip({ value, mission }: { value?: ActivityDisplaySnapshot | null; mission: boolean }) {
    return <SystemEventValueChip resolveDisplay={snapshot => resolveTaskChipDisplay(snapshot, mission)} value={value} />;
}

/** 任务详情动态区系统日志行。Figma 2577:282062 */
export function ActivityTaskSystemEventLine({ item }: { item: ActivityTimelineItem }) {
    return (
        <ActivitySystemEventRow
            dataNodeId="2577:282062"
            item={item}
            renderAction={isProductAcceptanceEvent(item) ? verb => <ActivityAcceptanceEventAction item={item} verb={verb} showTaskReference={false} /> : undefined}
            renderChip={(value) => <TaskSystemEventChip value={value} mission={item.objectType === 'mission'} />}
        />
    );
}
