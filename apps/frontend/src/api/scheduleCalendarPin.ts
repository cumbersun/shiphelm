import type { ScheduleView } from './scheduleCalendarApi';

type ScheduleViewPinDependencies = {
    pin: (viewId: string) => Promise<void>;
    unpin: (viewId: string) => Promise<void>;
};

function toPinnedTimestamp(value: string | number | undefined) {
    if (typeof value === 'number') return value;
    if (!value) return Number.NEGATIVE_INFINITY;
    const timestamp = Date.parse(value);
    return Number.isNaN(timestamp) ? Number.NEGATIVE_INFINITY : timestamp;
}

export function sortScheduleViewsWithPinnedFirst(
    views: ScheduleView[],
    pinnedViews: ScheduleView[],
): ScheduleView[] {
    const pinnedById = new Map(pinnedViews.map((view) => [view.id, view]));
    const originalOrder = new Map(views.map((view, index) => [view.id, index]));

    return views
        .map((view) => {
            const pinnedView = pinnedById.get(view.id);
            return pinnedView
                ? { ...view, isPinned: true, pinnedAt: pinnedView.pinnedAt }
                : { ...view, isPinned: false, pinnedAt: undefined };
        })
        .sort((left, right) => {
            if (left.isPinned !== right.isPinned) return left.isPinned ? -1 : 1;
            if (left.isPinned && right.isPinned) {
                const pinnedAtDifference = toPinnedTimestamp(right.pinnedAt) - toPinnedTimestamp(left.pinnedAt);
                if (pinnedAtDifference !== 0) return pinnedAtDifference;
            }
            return (originalOrder.get(left.id) ?? 0) - (originalOrder.get(right.id) ?? 0);
        });
}

export async function setScheduleViewPin(
    viewId: string,
    pinned: boolean,
    dependencies?: ScheduleViewPinDependencies,
): Promise<void> {
    const resolvedDependencies = dependencies ?? {
        pin: async (id: string) => (await import('./queryPlatformApi')).pinQueryView(id),
        unpin: async (id: string) => (await import('./queryPlatformApi')).unpinQueryView(id),
    };
    if (pinned) {
        await resolvedDependencies.pin(viewId);
        return;
    }
    await resolvedDependencies.unpin(viewId);
}
