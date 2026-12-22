/**
 * @file src/views/project-space/project-manage/projectEnumModel.ts
 * @module project-space/project-manage
 * @description 项目枚举选项转换与 label 查找（真源 GET /api/enums?entityType=project）。
 * @owner miquel-fe
 */
import type { ProjectEnumItem, ProjectEnumsMap } from '@/api/projectEnumApi';

export type ProjectSelectOption = { value: string; label: string };

/** 契约 healthStatus item_key，与 GET /api/enums field_key=healthStatus 对齐。 */
export type ProjectHealthStatusIconVariant = 'normal' | 'at_risk' | 'off_track' | 'default';

const PROJECT_HEALTH_STATUS_ICON_KEYS = new Set<ProjectHealthStatusIconVariant>([
    'normal',
    'at_risk',
    'off_track',
]);

const PROJECT_HEALTH_STATUS_LEGACY_ICON_ALIASES: Record<string, ProjectHealthStatusIconVariant> = {
    healthy: 'normal',
    risk: 'at_risk',
    critical: 'off_track',
    offtrack: 'off_track',
};

/** 将 healthStatus 值解析为图标 variant；未知值返回 default。 */
export function resolveProjectHealthStatusIconVariant(key?: string | null): ProjectHealthStatusIconVariant {
    const normalized = normalizeProjectEnumKey(key).toLowerCase();
    if (!normalized) return 'default';
    if (PROJECT_HEALTH_STATUS_ICON_KEYS.has(normalized as ProjectHealthStatusIconVariant)) {
        return normalized as ProjectHealthStatusIconVariant;
    }
    return PROJECT_HEALTH_STATUS_LEGACY_ICON_ALIASES[normalized] ?? 'default';
}

export function toProjectEnumSelectOptions(items?: ProjectEnumItem[]): ProjectSelectOption[] {
    return (items ?? []).map((item) => ({
        value: item.key,
        label: item.cnValue || item.key,
    }));
}

/** 项目等级展示与选项：页面统一使用 item_key（S/A/B/C），不用 cnValue。 */
export function toProjectLevelSelectOptions(items?: ProjectEnumItem[]): ProjectSelectOption[] {
    return (items ?? []).map((item) => ({
        value: item.key,
        label: item.key,
    }));
}

export function displayProjectLevel(value?: string | null, fallback = '—'): string {
    const key = normalizeProjectEnumKey(value);
    return key || fallback;
}

// REQ-2595-project-refactor.sql 的 inactive 历史枚举：只兜底展示，不转换保存值或选项。
const LEGACY_PROJECT_TYPE_LABELS: Record<string, string> = {
    BUSINESS: '业务立项项目',
    TECH: '技术立项项目',
    ITERATION: '常规迭代需求',
};

export function displayProjectType(value?: string | null, items?: ProjectEnumItem[]): string {
    const key = value?.trim() ?? '';
    return lookupProjectEnumLabel(items, key, LEGACY_PROJECT_TYPE_LABELS[key] ?? (key || '—'));
}

export function buildProjectEnumLabelMap(items?: ProjectEnumItem[]): Record<string, string> {
    const map: Record<string, string> = {};
    for (const item of items ?? []) {
        if (item.key) map[item.key] = item.cnValue || item.key;
    }
    return map;
}

export function lookupProjectEnumLabel(
    items: ProjectEnumItem[] | undefined,
    key?: string | null,
    fallback?: string,
): string {
    const normalizedKey = normalizeProjectEnumKey(key);
    if (!normalizedKey) return fallback ?? '';
    const hit = items?.find((item) => item.key === normalizedKey || item.key === key?.trim());
    return hit?.cnValue || fallback || normalizedKey;
}

export function lookupProjectEnumLabelFromMap(
    map: ProjectEnumsMap | undefined,
    fieldKey: keyof ProjectEnumsMap,
    value?: string | null,
    fallback?: string,
): string {
    return lookupProjectEnumLabel(map?.[fieldKey], value, fallback);
}

/** 统一 status item_key 别名（契约 pending_closure；兼容历史 pending_close）。 */
export function normalizeProjectEnumKey(key?: string | null): string {
    const value = String(key ?? '').trim();
    if (!value) return '';
    if (value === 'pending_close') return 'pending_closure';
    return value;
}

export function normalizeProjectEditStatus(status?: string) {
    const value = normalizeProjectEnumKey(status).toLowerCase();
    if (value === 'todo' || value === 'planning' || value === 'design' || value === 'pending') return 'pending_approval';
    if (value === 'doing' || value === 'in_progress' || value === 'implementation') return 'executing';
    if (value === 'done' || value === 'completed') return 'closed';
    return normalizeProjectEnumKey(status) || status;
}

const LEGACY_BENEFIT_VALUE_MAP: Record<string, string> = {
    已达成: 'meet_expectation',
    部分达成: 'below_expectation',
    未达成: 'far_below_expectation',
};

export function resolveProjectBenefitValue(
    raw: string | null | undefined,
    options: ProjectSelectOption[],
): string | null {
    if (!raw?.trim()) return null;
    const trimmed = raw.trim();
    const byValue = options.find((option) => option.value === trimmed);
    if (byValue) return byValue.value;
    const byLabel = options.find((option) => option.label === trimmed);
    if (byLabel) return byLabel.value;
    return LEGACY_BENEFIT_VALUE_MAP[trimmed] ?? null;
}

export function projectBenefitLabel(
    value: string | null | undefined,
    options: ProjectSelectOption[],
    fallback = '请选择',
) {
    if (!value) return fallback;
    return options.find((option) => option.value === value)?.label ?? fallback;
}
