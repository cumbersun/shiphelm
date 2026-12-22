export const ACTIVITY_ITEM_ID_QUERY_PARAM = 'activityItemId';
export const ACTIVITY_ITEM_TYPE_QUERY_PARAM = 'activityItemType';
export const ACTIVITY_PARENT_ITEM_ID_QUERY_PARAM = 'activityParentItemId';
export const ACTIVITY_PARENT_ITEM_TYPE_QUERY_PARAM = 'activityParentItemType';

export type ActivityDeepLinkItemType = 'comment' | 'topic' | 'reply';

export type ActivityDeepLinkTarget = {
    itemId: string;
    itemType: ActivityDeepLinkItemType;
    parentItemId?: string;
    parentItemType?: string;
};

export const ACTIVITY_ITEM_DOM_ID_PREFIX = 'activity-item-';
export const ACTIVITY_ITEM_FOCUS_CLASS = 'activity-timeline__item--focused';

export function activityItemDomId(itemId: string): string {
    return `${ACTIVITY_ITEM_DOM_ID_PREFIX}${itemId}`;
}

export function readActivityDeepLinkTarget(searchParams: URLSearchParams): ActivityDeepLinkTarget | null {
    const itemId = searchParams.get(ACTIVITY_ITEM_ID_QUERY_PARAM)?.trim() ?? '';
    const itemType = searchParams.get(ACTIVITY_ITEM_TYPE_QUERY_PARAM)?.trim() ?? '';
    if (!itemId || !isActivityDeepLinkItemType(itemType)) {
        return null;
    }
    const parentItemId = searchParams.get(ACTIVITY_PARENT_ITEM_ID_QUERY_PARAM)?.trim() ?? '';
    const parentItemType = searchParams.get(ACTIVITY_PARENT_ITEM_TYPE_QUERY_PARAM)?.trim() ?? '';
    return {
        itemId,
        itemType,
        parentItemId: parentItemId || undefined,
        parentItemType: parentItemType || undefined,
    };
}

export function clearActivityDeepLinkSearchParams(searchParams: URLSearchParams): URLSearchParams {
    const next = new URLSearchParams(searchParams);
    next.delete(ACTIVITY_ITEM_ID_QUERY_PARAM);
    next.delete(ACTIVITY_ITEM_TYPE_QUERY_PARAM);
    next.delete(ACTIVITY_PARENT_ITEM_ID_QUERY_PARAM);
    next.delete(ACTIVITY_PARENT_ITEM_TYPE_QUERY_PARAM);
    return next;
}

export type ScrollToActivityItemOptions = {
    block?: ScrollLogicalPosition;
    behavior?: ScrollBehavior;
    /** 默认 true；定位到新发布内容时可设为 false 避免高亮闪烁。 */
    highlight?: boolean;
};

export function scrollToActivityItem(itemId: string, options: ScrollToActivityItemOptions = {}): boolean {
    const element = document.getElementById(activityItemDomId(itemId));
    if (!element) {
        return false;
    }
    element.scrollIntoView({
        block: options.block ?? 'center',
        behavior: options.behavior ?? 'smooth',
        inline: 'nearest',
    });
    if (options.highlight !== false) {
        element.classList.add(ACTIVITY_ITEM_FOCUS_CLASS);
        window.setTimeout(() => element.classList.remove(ACTIVITY_ITEM_FOCUS_CLASS), 2500);
    }
    return true;
}

/** 布局/refetch 后重试定位到指定动态条目（深链与发布后定位共用）。 */
export function scheduleScrollToActivityItem(
    itemId: string,
    options: ScrollToActivityItemOptions = {},
): () => void {
    const scroll = () => scrollToActivityItem(itemId, options);
    scroll();
    const frameId = window.requestAnimationFrame(scroll);
    const timeoutIds = [120, 360, 480, 800].map((delayMs) => window.setTimeout(scroll, delayMs));
    return () => {
        window.cancelAnimationFrame(frameId);
        timeoutIds.forEach((timeoutId) => window.clearTimeout(timeoutId));
    };
}

function isActivityDeepLinkItemType(value: string): value is ActivityDeepLinkItemType {
    return value === 'comment' || value === 'topic' || value === 'reply';
}
