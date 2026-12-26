export interface SelectOptionItem {
    value: string;
    label?: string;
    disabled?: boolean;
}

export interface SelectOptionGroup {
    group: string;
    items: Array<string | SelectOptionItem>;
}

export type SelectDataItem = string | SelectOptionItem | SelectOptionGroup;
export type SelectData = ReadonlyArray<SelectDataItem>;

export interface NormalizedSelectOption extends SelectOptionItem {
    value: string;
    label: string;
    disabled?: boolean;
    group?: string;
}

export interface NormalizedSelectGroup {
    group?: string;
    items: NormalizedSelectOption[];
}

export function isSelectOptionGroup(item: SelectDataItem): item is SelectOptionGroup {
    return typeof item === 'object' && item !== null && 'group' in item && Array.isArray((item as SelectOptionGroup).items);
}

export function normalizeOptionItem(item: string | SelectOptionItem, group?: string): NormalizedSelectOption {
    if (typeof item === 'string') {
        return { value: item, label: item, group };
    }
    return {
        ...item,
        value: item.value,
        label: item.label ?? item.value,
        group,
    };
}

/**
 * Normalizes mixed string / object / grouped select data into a flat, deduplicated list
 * while preserving group metadata on each option.
 */
export function normalizeSelectData(data: SelectData | undefined): NormalizedSelectOption[] {
    if (!data || data.length === 0) return [];
    const seen = new Set<string>();
    const out: NormalizedSelectOption[] = [];

    for (const entry of data) {
        if (isSelectOptionGroup(entry)) {
            for (const sub of entry.items) {
                const normalized = normalizeOptionItem(sub, entry.group);
                if (!seen.has(normalized.value)) {
                    seen.add(normalized.value);
                    out.push(normalized);
                }
            }
        } else {
            const normalized = normalizeOptionItem(entry);
            if (!seen.has(normalized.value)) {
                seen.add(normalized.value);
                out.push(normalized);
            }
        }
    }
    return out;
}

/**
 * Groups normalized options in appearance order while preserving ungrouped items.
 */
export function groupNormalizedOptions(options: ReadonlyArray<NormalizedSelectOption>): NormalizedSelectGroup[] {
    const groups: NormalizedSelectGroup[] = [];
    const groupMap = new Map<string, NormalizedSelectGroup>();

    for (const opt of options) {
        if (opt.group !== undefined) {
            let bucket = groupMap.get(opt.group);
            if (!bucket) {
                bucket = { group: opt.group, items: [] };
                groupMap.set(opt.group, bucket);
                groups.push(bucket);
            }
            bucket.items.push(opt);
        } else {
            const last = groups[groups.length - 1];
            if (last && last.group === undefined) {
                last.items.push(opt);
            } else {
                groups.push({ items: [opt] });
            }
        }
    }
    return groups;
}

export type SelectFilterFn =
    | ((search: string, option: NormalizedSelectOption) => boolean)
    | ((input: {
          options: NormalizedSelectOption[];
          search: string;
      }) => NormalizedSelectOption[]);

/**
 * Filters normalized options by search query (case-insensitive substring match on label or value).
 */
export function filterSelectOptions(
    options: ReadonlyArray<NormalizedSelectOption>,
    search: string,
    customFilter?: SelectFilterFn,
): NormalizedSelectOption[] {
    if (customFilter) {
        if (customFilter.length >= 2) {
            const itemFilter = customFilter as (
                search: string,
                option: NormalizedSelectOption,
            ) => boolean;
            return options.filter((opt) => Boolean(itemFilter(search, opt)));
        }
        const batchFilter = customFilter as (input: {
            options: NormalizedSelectOption[];
            search: string;
        }) => NormalizedSelectOption[];
        return batchFilter({ options: [...options], search });
    }
    const query = search.trim().toLowerCase();
    if (!query) return [...options];
    return options.filter(
        (opt) =>
            opt.label.toLowerCase().includes(query) ||
            opt.value.toLowerCase().includes(query),
    );
}

/**
 * Deduplicates and normalizes multi-select string arrays.
 */
export function normalizeMultiSelectValue(value: ReadonlyArray<string> | null | undefined): string[] {
    if (!value || value.length === 0) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const item of value) {
        if (typeof item !== 'string' || item === '') continue;
        if (!seen.has(item)) {
            seen.add(item);
            out.push(item);
        }
    }
    return out;
}

/**
 * Toggles a value inside a multi-select value array, enforcing optional `maxValues`.
 */
export function toggleMultiSelectValue(
    current: ReadonlyArray<string>,
    target: string,
    maxValues?: number,
): string[] {
    const normalized = normalizeMultiSelectValue(current);
    if (normalized.includes(target)) {
        return normalized.filter((item) => item !== target);
    }
    if (maxValues !== undefined && maxValues >= 0 && normalized.length >= maxValues) {
        return normalized;
    }
    return [...normalized, target];
}

/**
 * Merges newly fetched options with existing options (or `initFetchData`), preserving
 * selected labels without duplicating values.
 */
export function mergeSelectOptions(
    base: ReadonlyArray<NormalizedSelectOption>,
    incoming: ReadonlyArray<NormalizedSelectOption>,
): NormalizedSelectOption[] {
    const byValue = new Map<string, NormalizedSelectOption>();
    for (const item of base) {
        byValue.set(item.value, item);
    }
    for (const item of incoming) {
        byValue.set(item.value, item);
    }
    return Array.from(byValue.values());
}

/**
 * Moves keyboard highlight index to the next or previous enabled option, wrapping around.
 */
export function findNextEnabledOptionIndex(
    options: ReadonlyArray<NormalizedSelectOption>,
    currentIndex: number,
    direction: 1 | -1,
    isOptionDisabled?: (option: NormalizedSelectOption) => boolean,
): number {
    const len = options.length;
    if (len === 0) return -1;
    for (let step = 1; step <= len; step += 1) {
        const idx = (currentIndex + direction * step + len) % len;
        const candidate = options[idx];
        const disabled = Boolean(candidate.disabled || isOptionDisabled?.(candidate));
        if (!disabled) return idx;
    }
    return -1;
}

export interface AsyncSearchRequestToken {
    readonly id: number;
    readonly signal: AbortSignal;
    isCurrent(): boolean;
}

export interface AsyncSearchController {
    begin(): AsyncSearchRequestToken;
    cancel(): void;
    currentId(): number;
}

/**
 * Race-safe request coordinator for `AsyncSearchSelect` / `AsyncSearchMultiSelect`.
 * Aborts any in-flight request when a newer search starts or on cancel, and lets callers
 * drop stale out-of-order responses via `token.isCurrent()`.
 */
export function createAsyncSearchController(): AsyncSearchController {
    let seq = 0;
    let activeAbort: AbortController | null = null;

    const cancel = () => {
        seq += 1;
        if (activeAbort) {
            activeAbort.abort();
            activeAbort = null;
        }
    };

    const begin = (): AsyncSearchRequestToken => {
        if (activeAbort) {
            activeAbort.abort();
        }
        seq += 1;
        const id = seq;
        const controller = new AbortController();
        activeAbort = controller;

        return {
            id,
            signal: controller.signal,
            isCurrent: () => id === seq && !controller.signal.aborted,
        };
    };

    return {
        begin,
        cancel,
        currentId: () => seq,
    };
}
