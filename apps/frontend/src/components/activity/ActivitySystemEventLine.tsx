import type { ActivityTimelineItem } from '@/api/activityApi';
import { ActivityBugSystemEventLine } from './ActivityBugSystemEventLine';
import { ActivityRequirementSystemEventLine } from './ActivityRequirementSystemEventLine';
import { ActivityTaskSystemEventLine } from './ActivityTaskSystemEventLine';

export type ActivitySystemEventLineProps = {
    item: ActivityTimelineItem;
    onPreviewArtifact?: (item: ActivityTimelineItem) => void;
};

/** Dispatches a system-event line to the object-specific system log component. */
export function ActivitySystemEventLine({ item, onPreviewArtifact }: ActivitySystemEventLineProps) {
    if (item.objectType === 'bug') {
        return <ActivityBugSystemEventLine item={item} />;
    }
    if (item.objectType === 'task' || item.objectType === 'mission') {
        return <ActivityTaskSystemEventLine item={item} />;
    }
    return <ActivityRequirementSystemEventLine item={item} onPreviewArtifact={onPreviewArtifact} />;
}
