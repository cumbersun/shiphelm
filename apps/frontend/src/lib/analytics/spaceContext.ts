import { useSyncExternalStore } from 'react';

// 由实际导航布局提供已校验的选中空间，避免只读 URL 丢失工作台上下文。
let selectedSpaceId: string | null = null;
const listeners = new Set<() => void>();
export function setAnalyticsSpaceId(spaceId: string | null): void {
    if (selectedSpaceId === spaceId) return;
    selectedSpaceId = spaceId;
    for (const listener of listeners) listener();
}
const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
};
export function useAnalyticsSpaceId(): string | null {
    return useSyncExternalStore(subscribe, () => selectedSpaceId, () => null);
}
