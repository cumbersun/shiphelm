import type { ActivityDisplaySnapshot, ActivityTimelineItem } from '@/api/activityApi';
import { resolveBugStatusLabel } from '@/types/bug';
import { ActivitySystemEventRow, SystemEventValueChip } from './activitySystemEventShared';

function resolveBugChipDisplay(value: ActivityDisplaySnapshot) {
    if (value.type !== 'status') return value.display;
    return resolveBugStatusLabel(value.display) || resolveBugStatusLabel(value.raw == null ? '' : String(value.raw)) || value.display;
}

function BugSystemEventChip({ value }: { value?: ActivityDisplaySnapshot | null }) {
    return <SystemEventValueChip resolveDisplay={resolveBugChipDisplay} value={value} />;
}

/** BUG 详情动态区系统日志行。Figma 1132:94221 / 2577:282064 */
export function ActivityBugSystemEventLine({ item }: { item: ActivityTimelineItem }) {
    return (
        <ActivitySystemEventRow
            dataNodeId="1132:94221"
            item={item}
            renderChip={(value) => <BugSystemEventChip value={value} />}
        />
    );
}
