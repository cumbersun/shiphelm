/**
 * 人员选择器的统一排序 / 过滤规则（所有选人下拉共用）：
 * 1. 屏蔽「接口巡检」类账号（已选中的仍保留，避免回显成 ID）；
 * 2. 无搜索词时按「已选 → 最近选过 → 其余」排列；有搜索词时只在结果内把已选提前。
 *
 * 「最近选过」存在 localStorage，按当前登录用户隔离，最多保留 RECENT_USER_PICKS_LIMIT 个。
 */

export interface UserPickerOrderOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

export const INSPECTION_USER_KEYWORD = '接口巡检';
export const RECENT_USER_PICKS_LIMIT = 8;
const RECENT_USER_PICKS_STORAGE_PREFIX = 'codrive:user-picker:recent:';

export function isInspectionUserLabel(label: unknown): boolean {
    return typeof label === 'string' && label.includes(INSPECTION_USER_KEYWORD);
}

export function orderUserPickerOptions<T extends UserPickerOrderOption>({
    options,
    selectedIds = [],
    recentOptions = [],
    searching = false,
    fromRecent,
}: {
    options: readonly T[];
    selectedIds?: readonly string[];
    recentOptions?: readonly UserPickerOrderOption[];
    searching?: boolean;
    /** 调用方的 option 有额外字段（如 username）时，用它把本地记录转成同样的结构 */
    fromRecent?: (item: UserPickerOrderOption) => T;
}): T[] {
    const selectedSet = new Set(selectedIds);
    const byValue = new Map<string, T>();
    options.forEach((option) => {
        if (!option?.value || byValue.has(option.value)) return;
        if (isInspectionUserLabel(option.label) && !selectedSet.has(option.value)) return;
        byValue.set(option.value, option);
    });

    const selected = selectedIds
        .map((id) => byValue.get(id))
        .filter((option): option is T => Boolean(option));
    const placed = new Set(selected.map((option) => option.value));

    if (searching) {
        return [...selected, ...[...byValue.values()].filter((option) => !placed.has(option.value))];
    }

    const recent: T[] = [];
    recentOptions.forEach((item) => {
        if (!item?.value || placed.has(item.value) || isInspectionUserLabel(item.label)) return;
        // 最近选过的人可能不在当前这一页，用本地记录补一条
        recent.push(byValue.get(item.value) ?? (fromRecent ? fromRecent(item) : ({ ...item } as T)));
        placed.add(item.value);
    });

    return [
        ...selected,
        ...recent,
        ...[...byValue.values()].filter((option) => !placed.has(option.value)),
    ];
}

function storageKey(userId: string) {
    return `${RECENT_USER_PICKS_STORAGE_PREFIX}${userId}`;
}

export function readRecentUserPicks(userId: string | undefined | null): UserPickerOrderOption[] {
    if (!userId || typeof window === 'undefined') return [];
    try {
        const raw = window.localStorage.getItem(storageKey(userId));
        const parsed: unknown = raw ? JSON.parse(raw) : [];
        if (!Array.isArray(parsed)) return [];
        return parsed
            .filter((item): item is UserPickerOrderOption => (
                Boolean(item) && typeof item.value === 'string' && item.value.length > 0 && typeof item.label === 'string'
            ))
            .map(({ value, label, avatarUrl }) => ({ value, label, ...(avatarUrl ? { avatarUrl } : {}) }))
            .slice(0, RECENT_USER_PICKS_LIMIT);
    } catch {
        return [];
    }
}

/** 把本次选中的人放到最近列表最前面，返回新列表 */
export function mergeRecentUserPicks(
    current: readonly UserPickerOrderOption[],
    picks: readonly UserPickerOrderOption[],
): UserPickerOrderOption[] {
    const fresh = picks.filter((item) => item?.value && !isInspectionUserLabel(item.label));
    const freshIds = new Set(fresh.map((item) => item.value));
    return [
        ...[...fresh].reverse().filter((item, index, list) => list.findIndex((other) => other.value === item.value) === index),
        ...current.filter((item) => !freshIds.has(item.value)),
    ].slice(0, RECENT_USER_PICKS_LIMIT);
}

const listeners = new Set<() => void>();

export function subscribeRecentUserPicks(listener: () => void) {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
}

export function saveRecentUserPicks(userId: string | undefined | null, picks: readonly UserPickerOrderOption[]) {
    if (!userId || picks.length === 0 || typeof window === 'undefined') return;
    const next = mergeRecentUserPicks(readRecentUserPicks(userId), picks);
    try {
        window.localStorage.setItem(storageKey(userId), JSON.stringify(next));
    } catch {
        // localStorage 不可用时只是没有推荐，不影响选人
    }
    listeners.forEach((listener) => listener());
}
