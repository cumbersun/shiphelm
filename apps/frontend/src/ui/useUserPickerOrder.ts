import { useCallback, useMemo, useRef, useSyncExternalStore } from 'react';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import {
    orderUserPickerOptions,
    readRecentUserPicks,
    saveRecentUserPicks,
    subscribeRecentUserPicks,
    type UserPickerOrderOption,
} from './userPickerOrder';

/**
 * 选人下拉的统一排序入口：
 * - `orderOptions` 过滤接口巡检账号，并按「已选 → 最近选过 → 其余」排列；
 * - `rememberPicks` 在用户新选中人员时调用，写入「最近选过」。
 */
export function useUserPickerOrder() {
    const userId = useCurrentUserStore((state) => state.user?.userId);
    const snapshotRef = useRef<{ key: string; value: UserPickerOrderOption[] }>({ key: '', value: [] });
    const getSnapshot = useCallback(() => {
        const value = readRecentUserPicks(userId);
        const key = `${userId ?? ''}|${JSON.stringify(value)}`;
        if (snapshotRef.current.key !== key) snapshotRef.current = { key, value };
        return snapshotRef.current.value;
    }, [userId]);
    const recentOptions = useSyncExternalStore(subscribeRecentUserPicks, getSnapshot, getSnapshot);

    const orderOptions = useCallback(
        <T extends UserPickerOrderOption>(
            options: readonly T[],
            {
                selectedIds,
                searching,
                fromRecent,
            }: {
                selectedIds?: readonly string[];
                searching?: boolean;
                fromRecent?: (item: UserPickerOrderOption) => T;
            } = {},
        ) => orderUserPickerOptions({ options, selectedIds, recentOptions, searching, fromRecent }),
        [recentOptions],
    );

    const rememberPicks = useCallback(
        (ids: readonly string[], lookup: readonly UserPickerOrderOption[]) => {
            const byValue = new Map(lookup.map((option) => [option.value, option]));
            const picks = ids
                .map((id) => byValue.get(id))
                .filter((option): option is UserPickerOrderOption => Boolean(option && option.label && option.label !== option.value))
                .map(({ value, label, avatarUrl }) => ({ value, label, avatarUrl: avatarUrl || undefined }));
            saveRecentUserPicks(userId, picks);
        },
        [userId],
    );

    return useMemo(() => ({ recentOptions, orderOptions, rememberPicks }), [orderOptions, recentOptions, rememberPicks]);
}

/** 多选变化时取出新增的 id，用于记录最近选过 */
export function pickAddedUserIds(previous: readonly string[], next: readonly string[]) {
    const before = new Set(previous);
    return next.filter((id) => !before.has(id));
}
