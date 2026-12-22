/**
 * @file src/components/advanced-entity/advancedEntityModel.ts
 * @module advanced-entity
 * @description 查询条件及共享视图配置规范化。
 * @owner Steve-Tools-FE
 */
import type {
    EntityColumnDef,
    EntityColumnConfig,
    EntityFieldDef,
    EntityKind,
    EntityView,
    EntityViewConfig,
    FilterCondition,
    FilterGroup,
    SelectOption,
} from './advancedEntityTypes';

import { MAX_ENTITY_GROUP_LEVELS } from './entityGroupModel';

const STORAGE_PREFIX = 'aicp.advanced-entity.views.v1';
const DEFAULT_PAGE_SIZE = 20;
const MAX_PAGE_SIZE = 100;
const DEFAULT_COLUMN_WIDTH = 160;
const DEFAULT_MIN_COLUMN_WIDTH = 120;
const DEFAULT_MAX_COLUMN_WIDTH = 480;

export function buildEntityViewStorageKey(entity: EntityKind, spaceId?: string | null) {
    const normalizedSpaceId = String(spaceId ?? '').trim() || 'global';
    return `${STORAGE_PREFIX}.${entity}.${normalizedSpaceId}`;
}

export function createDefaultEntityViewConfig<Row>(columns: EntityColumnDef<Row>[]): EntityViewConfig {
    const order = columns.map((column) => column.key);
    const visible = columns
        .filter((column) => column.defaultVisible !== false)
        .map((column) => column.key);
    const widths = Object.fromEntries(
        columns.map((column) => [column.key, normalizeWidth(column, column.width ?? DEFAULT_COLUMN_WIDTH)]),
    );
    const fixedLeft = columns
        .filter((column) => column.fixed === 'left')
        .map((column) => column.key);

    return {
        columns: {
            visible,
            order,
            widths,
            fixedLeft: fixedLeft.length > 0 ? fixedLeft : undefined,
        },
        pageSize: DEFAULT_PAGE_SIZE,
        density: 'compact',
        schemaVersion: 1,
    };
}

export function normalizeEntityViewConfig<Row>(
    input: EntityViewConfig | undefined | null,
    columns: EntityColumnDef<Row>[],
): EntityViewConfig {
    const defaults = createDefaultEntityViewConfig(columns);
    const columnKeys = columns.map((column) => column.key);
    const columnByKey = new Map(columns.map((column) => [column.key, column]));
    const requestedColumns = input?.columns;
    const normalizedColumns: EntityColumnConfig = {
        visible: normalizeStringList(requestedColumns?.visible, columnKeys, defaults.columns?.visible ?? []),
        order: normalizeColumnOrder(requestedColumns?.order, columnKeys),
        widths: normalizeColumnWidths(requestedColumns?.widths, columnByKey),
        fixedLeft: Array.isArray(requestedColumns?.fixedLeft) ? (normalizeOptionalStringList(requestedColumns.fixedLeft, columnKeys) ?? []) : undefined,
    };

    if (!Array.isArray(requestedColumns?.fixedLeft)) {
        delete normalizedColumns.fixedLeft;
    }

    return {
        ...input,
        groupBy: normalizeEntityGroupBy((input as { groupBy?: unknown } | undefined)?.groupBy),
        columns: normalizedColumns,
        pageSize: clampPageSize(input?.pageSize),
        density: input?.density ?? defaults.density,
        schemaVersion: input?.schemaVersion ?? defaults.schemaVersion,
    };
}

export function normalizeEntityGroupBy(
    value: unknown,
    fields?: EntityFieldDef[],
): string[] | undefined {
    const candidates = typeof value === 'string'
        ? [value]
        : Array.isArray(value)
            ? value.flatMap((item) => {
                if (typeof item === 'string') return [item];
                if (item && typeof item === 'object' && typeof (item as { key?: unknown }).key === 'string') {
                    return [(item as { key: string }).key];
                }
                return [];
            })
            : [];
    const groupableKeys = fields?.length
        ? new Set(fields.filter((field) => field.groupable).map((field) => field.key))
        : undefined;
    const normalized = [...new Set(candidates
        .map((key) => key.trim())
        .filter((key) => key && (!groupableKeys || groupableKeys.has(key))))]
        .slice(0, MAX_ENTITY_GROUP_LEVELS);
    return normalized.length > 0 ? normalized : undefined;
}

export function countFilterConditions(filter: FilterGroup | undefined): number {
    if (!filter) return 0;
    let total = 0;
    for (const child of filter.children) {
        if (child.type === 'condition') {
            total += 1;
        } else {
            total += countFilterConditions(child);
        }
    }
    return total;
}

export function normalizeEntityFilter(filter: FilterGroup | undefined): FilterGroup | undefined {
    return countFilterConditions(filter) > 0 ? filter : undefined;
}

export function clearEntityViewFilters(config: EntityViewConfig): EntityViewConfig {
    const nextConfig = { ...config };
    delete nextConfig.filter;
    delete nextConfig.includeClosed;
    return nextConfig;
}

export function applyEntityViewConfigPatch(
    config: EntityViewConfig,
    patch: Partial<EntityViewConfig> | undefined,
): EntityViewConfig {
    if (!patch) return config;
    return {
        ...config,
        ...patch,
    };
}

export function omitEntityViewKeyword(config: EntityViewConfig): EntityViewConfig {
    const { keyword: _keyword, ...persistentConfig } = config;
    return persistentConfig;
}

export function getFilterConditionRenderIssue(
    condition: FilterCondition,
    fields: EntityFieldDef[],
): string | undefined {
    if (condition.renderError) return condition.renderError;
    if (!condition.field) return '后端筛选条件缺少字段标识';
    const field = fields.find((item) => item.key === condition.field);
    if (!field) return `当前 Schema 中不存在字段“${condition.field}”`;
    if (!field.operators.includes(condition.op)) {
        return `字段“${field.label}”不支持操作符“${condition.backendOperator ?? condition.op}”`;
    }
    return undefined;
}

export function normalizeSelectOptions(options: SelectOption[] | undefined): SelectOption[] {
    return (options ?? []).flatMap((option) => {
        if (!option || typeof option.value !== 'string') return [];
        const value = option.value.trim();
        if (!value) return [];
        const label = typeof option.label === 'string' && option.label.trim()
            ? option.label.trim()
            : value;
        const normalizedChildren = option.children ? normalizeSelectOptions(option.children) : undefined;
        return [{
            ...(option.avatarUrl ? { avatarUrl: option.avatarUrl } : {}),
            value,
            label,
            ...(option.inactive ? { inactive: true } : {}),
            ...(option.nonSelectable ? { nonSelectable: true } : {}),
            ...(normalizedChildren && normalizedChildren.length > 0 ? { children: normalizedChildren } : {}),
        }];
    });
}

export function ensureSelectOptionsForValues(
    options: SelectOption[] | undefined,
    values: string[],
): SelectOption[] {
    return mergeFilterConditionOptions(options, { value: values });
}

/**
 * Keeps selected values readable while remote searches replace the current
 * option page. Live options win, then the saved label snapshot, and only then
 * the raw value is used as a last-resort compatibility fallback.
 */
export function mergeFilterConditionOptions(
    options: SelectOption[] | undefined,
    condition: Pick<FilterCondition, 'value' | 'dicts'>,
): SelectOption[] {
    const normalized = normalizeSelectOptions(options);
    const selectedValues = normalizeFilterSelectedValues(condition.value);
    if (selectedValues.length === 0) return normalized;

    const knownValues = new Set<string>();
    collectSelectOptionValues(normalized, knownValues);
    const fallbackOptions = selectedValues.flatMap((value) => {
        if (knownValues.has(value)) return [];
        knownValues.add(value);
        const savedLabel = condition.dicts?.[value];
        const label = typeof savedLabel === 'string' && savedLabel.trim()
            ? savedLabel.trim()
            : value;
        return [{ value, label }];
    });
    return fallbackOptions.length > 0 ? [...normalized, ...fallbackOptions] : normalized;
}

/**
 * Captures labels at selection time so a following remote search can replace
 * the option list without replacing the visible label with its resource ID.
 */
export function updateFilterConditionValue(
    condition: FilterCondition,
    value: unknown,
    options: SelectOption[] | undefined,
): FilterCondition {
    const selectedValues = normalizeFilterSelectedValues(value);
    const labelByValue = new Map<string, string>();
    collectSelectOptionLabels(normalizeSelectOptions(options), labelByValue);
    const nextDicts = Object.fromEntries(selectedValues.flatMap((selectedValue) => {
        const label = labelByValue.get(selectedValue) ?? condition.dicts?.[selectedValue];
        return typeof label === 'string' && label.trim()
            ? [[selectedValue, label.trim()]]
            : [];
    }));
    const { dicts: _previousDicts, ...conditionWithoutDicts } = condition;
    const shouldUseIn = selectedValues.length > 1 && condition.op === 'eq';
    return {
        ...conditionWithoutDicts,
        ...(shouldUseIn ? { op: 'in' as const } : {}),
        value: Array.isArray(value) ? selectedValues : typeof value === 'string' ? value.trim() : value,
        ...(Object.keys(nextDicts).length > 0 ? { dicts: nextDicts } : {}),
    };
}

function normalizeFilterSelectedValues(value: unknown): string[] {
    const values = Array.isArray(value)
        ? value.filter((item): item is string => typeof item === 'string')
        : typeof value === 'string' ? [value] : [];
    return [...new Set(values.map((item) => item.trim()).filter(Boolean))];
}

function collectSelectOptionValues(options: SelectOption[], values: Set<string>) {
    options.forEach((option) => {
        values.add(option.value);
        if (option.children) collectSelectOptionValues(option.children, values);
    });
}

function collectSelectOptionLabels(options: SelectOption[], labels: Map<string, string>) {
    options.forEach((option) => {
        labels.set(option.value, option.label);
        if (option.children) collectSelectOptionLabels(option.children, labels);
    });
}

export function isRequestedEntityViewPending(input: {
    showSavedViewsInList?: boolean;
    requestedViewId: string | null;
    systemViews: EntityView[];
    customViews: EntityView[];
    viewsLoaded: boolean;
    activeViewId: string;
    configViewId: string;
}): boolean {
    const {
        requestedViewId,
        systemViews,
        customViews,
        viewsLoaded,
        activeViewId,
        configViewId,
    } = input;
    // 当前页不展示自定义视图时，不等待无法选中的缓存视图。
    if (input.showSavedViewsInList === false) return false;
    if (!requestedViewId || systemViews.some((view) => view.id === requestedViewId)) return false;
    if (!viewsLoaded) return true;
    const requestedViewExists = customViews.some((view) => view.id === requestedViewId);
    return requestedViewExists
        && (activeViewId !== requestedViewId || configViewId !== requestedViewId);
}

export function isEntityListQueryReady(input: {
    activeViewId?: string;
    configViewId: string;
    requestedViewPending: boolean;
}): boolean {
    return Boolean(input.activeViewId)
        && input.configViewId === input.activeViewId
        && !input.requestedViewPending;
}

export function doesEntityViewConfigUseCurrentUser(
    config: EntityViewConfig,
    fields: EntityFieldDef[],
): boolean {
    if (config.baseView && config.baseView !== 'all') return true;
    const fieldByKey = new Map(fields.map((field) => [field.key, field]));
    const filterUsesCurrentUser = (filter: FilterGroup | undefined): boolean => (
        filter?.children.some((child) => (
            child.type === 'group'
                ? filterUsesCurrentUser(child)
                : fieldByKey.get(child.field)?.type === 'mine'
        )) ?? false
    );
    return filterUsesCurrentUser(config.filter);
}

export function buildEntityListQueryKey(input: {
    entity: EntityKind;
    viewId?: string;
    spaceId?: string | null;
    currentUserId?: string;
    config: EntityViewConfig;
    page: number;
    pageSize: number;
    refreshKey?: string | number;
    fields: EntityFieldDef[];
}): string {
    return stableStringify({
        entity: input.entity,
        viewId: input.viewId,
        spaceId: input.spaceId,
        currentUserId: input.currentUserId,
        config: input.config,
        page: input.page,
        pageSize: input.pageSize,
        refreshKey: input.refreshKey,
        fields: input.fields.map((field) => ({
            key: field.key,
            type: field.type,
            operators: field.operators,
            normalizationVersion: field.normalizationVersion,
        })),
    });
}

export function areEntityViewConfigsEqual(left: EntityViewConfig, right: EntityViewConfig) {
    return stableStringify(left) === stableStringify(right);
}

export function shouldShowEntityViewUnsavedTag(view: EntityView | undefined, isDirty: boolean) {
    return isDirty && view?.isSystem !== true;
}

export function hasHierarchicalSelectOptions(options: SelectOption[] | undefined): boolean {
    return options?.some((option) => Boolean(option.children?.length)) ?? false;
}

/**
 * Keeps labels returned with a saved filter available when the current
 * ValueProvider result cannot see the selected resource. Live options win so
 * renamed resources can still display their latest label.
 */
export function toCascaderValue(
    options: SelectOption[],
    value: unknown,
    multiple: boolean,
): string[] | string[][] | undefined {
    const values = Array.isArray(value)
        ? value.filter((item): item is string => typeof item === 'string')
        : typeof value === 'string' ? [value] : [];
    const paths = multiple
        ? uniqueValuePaths(values.flatMap((item) => toMultipleCascaderPaths(options, item)))
        : values.map((item) => findSelectOptionPath(options, item) ?? [item]);
    return multiple ? paths : paths[0];
}

function toMultipleCascaderPaths(options: SelectOption[], value: string): string[][] {
    const path = findSelectOptionPath(options, value) ?? [value];
    const option = findSelectOptionByPath(options, path);
    const children = option?.children ?? [];
    if (children.length === 0) return [path];

    return uniqueValuePaths(collectLeafOptionPaths(children, path));
}
export function fromCascaderValue(value: unknown, multiple: boolean, options?: SelectOption[]): string | string[] | undefined {
    if (!Array.isArray(value) || value.length === 0) return multiple ? [] : undefined;
    if (multiple) {
        const selectedValues = value.flatMap((path) => {
            if (!Array.isArray(path) || path.length === 0) return [];
            const selected = path[path.length - 1];
            if (typeof selected !== 'string' && typeof selected !== 'number') return [];
            const selectedValue = String(selected);
            const selectedPath = options ? findSelectOptionPath(options, selectedValue) : undefined;
            const selectedOption = selectedPath
                ? findSelectOptionByPath(options ?? [], selectedPath)
                : undefined;
            return selectedOption?.nonSelectable ? [] : [selectedValue];
        });
        return options ? expandCascaderSelectedValues(selectedValues, options) : uniqueStrings(selectedValues);
    }
    const selected = value[value.length - 1];
    if (typeof selected !== 'string' && typeof selected !== 'number') return undefined;
    const selectedValue = String(selected);
    const selectedPath = options ? findSelectOptionPath(options, selectedValue) : undefined;
    const selectedOption = selectedPath
        ? findSelectOptionByPath(options ?? [], selectedPath)
        : undefined;
    return selectedOption?.nonSelectable ? undefined : selectedValue;
}

function expandCascaderSelectedValues(values: string[], options: SelectOption[]): string[] {
    const selected = new Set(values);
    const ordered = uniqueStrings(values);

    const addValue = (value: string) => {
        if (selected.has(value)) return;
        selected.add(value);
        ordered.push(value);
    };

    const addDescendants = (option: SelectOption) => {
        (option.children ?? []).forEach((child) => {
            if (!child.nonSelectable) addValue(child.value);
            addDescendants(child);
        });
    };

    const isFullySelected = (option: SelectOption): boolean => {
        if (selected.has(option.value)) return true;
        const children = option.children ?? [];
        return children.length > 0 && children.every(isFullySelected);
    };

    const visit = (items: SelectOption[]) => {
        items.forEach((option) => {
            const children = option.children ?? [];
            if (children.length > 0 && isFullySelected(option)) {
                if (!option.nonSelectable) addValue(option.value);
                addDescendants(option);
            }
            visit(children);
        });
    };

    visit(options);
    return ordered;
}

function findSelectOptionPath(options: SelectOption[], target: string): string[] | undefined {
    for (const option of options) {
        if (option.value === target) return [option.value];
        const childPath = findSelectOptionPath(option.children ?? [], target);
        if (childPath) return [option.value, ...childPath];
    }
    return undefined;
}

function findSelectOptionByPath(options: SelectOption[], path: string[]): SelectOption | undefined {
    let levelOptions = options;
    let matched: SelectOption | undefined;
    for (const value of path) {
        matched = levelOptions.find((option) => option.value === value);
        if (!matched) return undefined;
        levelOptions = matched.children ?? [];
    }
    return matched;
}

function collectLeafOptionPaths(options: SelectOption[], parentPath: string[]): string[][] {
    return options.flatMap((option) => {
        const path = [...parentPath, option.value];
        const children = option.children ?? [];
        return children.length > 0 ? collectLeafOptionPaths(children, path) : [path];
    });
}

function uniqueValuePaths(paths: string[][]): string[][] {
    const seen = new Set<string>();
    return paths.filter((path) => {
        const key = path.join('\u001f');
        if (seen.has(key)) return false;
        seen.add(key);
        return true;
    });
}

function uniqueStrings(values: string[]): string[] {
    return [...new Set(values.map((value) => value.trim()).filter(Boolean))];
}

export function canEditEntityView(view: EntityView | undefined): boolean {
    if (!view) return false;
    if (view.enableWrite !== undefined) return view.enableWrite;
    if (view.permissions?.canEdit !== undefined) return view.permissions.canEdit;
    if (view.editable !== undefined) return view.editable;
    return !view.isSystem;
}

export function canDeleteEntityView(view: EntityView | undefined): boolean {
    if (!view) return false;
    if (view.enableWrite !== undefined) return view.enableWrite;
    if (view.permissions?.canDelete !== undefined) return view.permissions.canDelete;
    if (view.deletable !== undefined) return view.deletable;
    return !view.isSystem;
}

export function canShowEntityViewSaveAction(view: EntityView | undefined): boolean {
    if (!view) return false;
    if (view.isSystem) return view.config.baseView === 'all';
    return canEditEntityView(view);
}

export function isReadOnlySharedEntityView(
    view: EntityView | undefined,
    currentUserId?: string,
): boolean {
    if (!view || view.isSystem || canEditEntityView(view)) return false;
    if (view.ownerUserId && currentUserId) return view.ownerUserId !== currentUserId;
    return view.visibility !== 'private';
}

export function resolveEntityListViews(
    systemViews: EntityView[],
    savedViews: EntityView[],
    options: {
        showSavedViewsInList?: boolean;
        savedViewsReplaceSystemViews?: boolean;
        savedViewsLoaded?: boolean;
    } = {},
) {
    if (options.showSavedViewsInList === false) return systemViews;
    if (!options.savedViewsReplaceSystemViews) return [...systemViews, ...savedViews];
    if (options.savedViewsLoaded === false) return [];
    return savedViews.length > 0 ? savedViews : systemViews;
}

export function getEntityRowKey<Row>(rowKey: keyof Row | ((row: Row) => string), row: Row) {
    if (typeof rowKey === 'function') return rowKey(row);
    return String(row[rowKey] ?? '');
}

function normalizeColumnOrder(value: unknown, allowed: string[]) {
    const requested = normalizeOptionalStringList(value, allowed) ?? [];
    const requestedSet = new Set(requested);
    return [
        ...requested,
        ...allowed.filter((key) => !requestedSet.has(key)),
    ];
}

function normalizeStringList(value: unknown, allowed: string[], fallback: string[]) {
    const normalized = normalizeOptionalStringList(value, allowed);
    return normalized && normalized.length > 0 ? normalized : [...fallback];
}

function normalizeOptionalStringList(value: unknown, allowed: string[]) {
    if (!Array.isArray(value)) return undefined;
    const allowedSet = new Set(allowed);
    const seen = new Set<string>();
    const result: string[] = [];
    for (const item of value) {
        if (typeof item !== 'string' || !allowedSet.has(item) || seen.has(item)) continue;
        seen.add(item);
        result.push(item);
    }
    return result;
}

function normalizeColumnWidths<Row>(
    value: unknown,
    columnByKey: Map<string, EntityColumnDef<Row>>,
) {
    const source = isRecord(value) ? value : {};
    const widths: Record<string, number> = {};
    for (const [key, column] of columnByKey) {
        const width = source[key];
        widths[key] = normalizeWidth(column, typeof width === 'number' ? width : column.width ?? DEFAULT_COLUMN_WIDTH);
    }
    return widths;
}

function normalizeWidth<Row>(column: EntityColumnDef<Row>, width: number) {
    if (!Number.isFinite(width)) return column.width ?? DEFAULT_COLUMN_WIDTH;
    const min = column.minWidth ?? DEFAULT_MIN_COLUMN_WIDTH;
    const max = column.maxWidth ?? DEFAULT_MAX_COLUMN_WIDTH;
    return Math.min(max, Math.max(min, Math.round(width)));
}

function clampPageSize(value: unknown) {
    if (typeof value !== 'number' || !Number.isFinite(value)) return DEFAULT_PAGE_SIZE;
    return Math.min(MAX_PAGE_SIZE, Math.max(1, Math.round(value)));
}

function stableStringify(value: unknown): string {
    return JSON.stringify(sortValue(value));
}

function sortValue(value: unknown): unknown {
    if (Array.isArray(value)) return value.map(sortValue);
    if (!isRecord(value)) return value;
    return Object.fromEntries(
        Object.keys(value)
            .sort()
            .map((key) => [key, sortValue(value[key])]),
    );
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}
