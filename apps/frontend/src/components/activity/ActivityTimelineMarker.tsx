import { Link2, RotateCcw } from 'lucide-react';
import type { ActivityTimelineItem } from '@/api/activityApi';
import { ActivityTimelineIcon, type ActivityTimelineIconName } from './activityTimelineIcons';

/** Rail icons describe event categories only; display values and status colors still come from the API. */
export function ActivityTimelineMarker({ item }: { item: Pick<ActivityTimelineItem, 'itemType' | 'eventType' | 'detail'> }) {
    const event = item.eventType ?? '';
    const field = item.detail?.changes?.[0]?.field ?? '';
    let icon: ActivityTimelineIconName = 'edit';
    let ExtraIcon: typeof Link2 | undefined;
    let tone = 'neutral';
    if (item.itemType !== 'system_event') {
        icon = 'comment';
        tone = 'comment';
    } else if (/reopened|rollback/.test(event)) {
        ExtraIcon = RotateCcw;
    } else if (/completed|resolved/.test(event)) {
        icon = 'check';
        tone = 'success';
    } else if (/priority|severity/.test(`${event} ${field}`)) {
        icon = 'priority';
        tone = 'attention';
    } else if (/schedule|date|deadline|planned|iteration/.test(`${event} ${field}`)) {
        icon = 'calendar';
    } else if (/member|assignee|owner|watcher|role|participant/.test(`${event} ${field}`)) {
        icon = 'user';
    } else if (/artifact|attachment|document/.test(event)) {
        icon = 'file';
    } else if (/relation|linked|associated/.test(event)) {
        ExtraIcon = Link2;
    } else if (/status|node/.test(`${event} ${field}`)) {
        icon = 'flow';
    } else if (/_created$/.test(event)) {
        icon = 'plus';
    }
    return <span aria-hidden="true" className={`activity-timeline__marker activity-timeline__marker--${tone}`}>{ExtraIcon ? <ExtraIcon size={12} strokeWidth={1.5} /> : <ActivityTimelineIcon name={icon} />}</span>;
}
