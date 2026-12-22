import { getTemporalPresetLabel } from '@/components/advanced-entity/temporalFilterValue';
/**
 * @file src/views/project-space/queryViewManagementModel.ts
 * @module query-views
 * @description 固定范围查询、列配置与行颜色规则，供视图详情使用。
 * @owner hankin
 */
import type { QueryPlatformFilterNode } from '@/api/queryPlatformApi';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
import type { EntityColumnConfig, FilterGroup, FilterCondition } from '@/components/advanced-entity/advancedEntityTypes';
import { resolveViewRowColor } from './queryViewRowColors';

/** Accept the saved description and revision without discarding local appearance edits. */
export function applySavedViewDescription(current: QueryViewSettings, saved: QueryViewSettings): QueryViewSettings {
    return { ...current, description: saved.description, revision: saved.revision };
}

export function applyFixedViewScope(filter: QueryPlatformFilterNode, settings?: QueryViewSettings): QueryPlatformFilterNode {
    if (settings?.viewType !== 'fixed') return filter;
    return { logic: 'AND', children: [filter, { field: 'id', operator: 'in', value: settings.itemIds.length ? settings.itemIds : ['00000000-0000-0000-0000-000000000000'] }] };
}
export function moveViewColumn(config: EntityColumnConfig, source: string, target: string): EntityColumnConfig {
    if (source === target || !config.order.includes(source) || !config.order.includes(target)) return config;
    const order = config.order.filter((key) => key !== source);
    order.splice(order.indexOf(target), 0, source);
    return { ...config, order, fixedLeft: order.filter((key) => config.fixedLeft?.includes(key)) };
}
export function getViewRowColor(row: Record<string, unknown>, color: QueryViewSettings['color'], entity?: string) {
    return resolveViewRowColor(row, color, entity);
}

/** Incomplete draft rows stay editable but never change query results or saved configuration. */
export function completeViewFilter(filter: FilterGroup | undefined): FilterGroup | undefined {
    if (!filter) return undefined;
    const children = filter.children.flatMap<FilterGroup | FilterCondition>((node) => {
        if (node.type === 'group') { const group = completeViewFilter(node); return group ? [group] : []; }
        if (!node.field || !node.op || node.renderError) return [];
        if (node.op === 'empty' || node.op === 'notEmpty') return [node];
        const values = Array.isArray(node.value) ? node.value : [node.value];
        const valid = values.length > 0 && values.every((v) => v !== undefined && v !== null && (typeof v !== 'string' || v.trim() !== '') && (typeof v !== 'number' || Number.isFinite(v)));
        return valid && (node.op !== 'between' || values.length === 2) ? [node] : [];
    });
    return children.length ? { ...filter, children } : undefined;
}

export function ensureViewNameColumn(config: EntityColumnConfig, key?: string): EntityColumnConfig {
    if (!key) return config;
    return { ...config, visible: [key, ...config.visible.filter((v) => v !== key)], order: [key, ...config.order.filter((v) => v !== key)] };
}

/** Explicit sources take precedence; legacy views retain their saved source range. */
export function getViewSourceSpaces(settings: QueryViewSettings | undefined, legacy: string[] = []): string[] {
    return settings?.sourceSpaceIds ?? (settings?.sourceSpaceId ? [settings.sourceSpaceId] : legacy);
}

/** Candidates share the same searchable source fields as the detail list. */
export function buildFixedViewCandidateFilter(entity: string, keyword: string): QueryPlatformFilterNode {
    const value = keyword.trim();
    if (!value) return { logic: 'AND', children: [] };
    const fields = entity === 'project' ? ['name'] : entity === 'bug' ? ['title', 'bug_no'] : entity === 'feedback' ? ['title', 'feedback_no'] : ['title'];
    return { logic: 'OR', children: fields.map((field) => ({ field, operator: 'contains', value })) };
}

/** Prototype quick-filter names default to readable selected values, limited to 16 chars. */
export function getQuickFilterDefaultName(filter: FilterGroup | undefined, fields: Array<{ key: string; label: string; options?: Array<{ value: string; label: string }> }>): string {
    if (!filter) return '';
    const labels = filter.children.flatMap((node): string[] => {
        if (node.type === 'group') return [getQuickFilterDefaultName(node, fields)];
        const field = fields.find((item) => item.key === node.field);
        if (node.op === 'empty' || node.op === 'notEmpty') return [`${field?.label ?? node.field}${node.op === 'empty' ? '为空' : '不为空'}`];
        const temporalLabel = getTemporalPresetLabel(node.value);
        if (temporalLabel) return [temporalLabel];
        return (Array.isArray(node.value) ? node.value : [node.value]).map((value) => field?.options?.find((option) => option.value === String(value))?.label ?? String(value ?? ''));
    });
    return labels.filter(Boolean).join('、').slice(0, 16) || '快捷筛选';
}

/** Appearance is shared configuration too; width/freeze-only edits must be saveable. */
export function getViewColumnAppearance(columns: EntityColumnConfig | undefined) {
    return { columnWidths: columns?.widths ?? {}, fixedLeft: columns?.fixedLeft ?? [] };
}
