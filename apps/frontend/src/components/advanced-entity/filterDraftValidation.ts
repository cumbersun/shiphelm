import type { EntityFieldDef, FilterGroup } from './advancedEntityTypes';
import { getFilterConditionRenderIssue } from './advancedEntityModel';
import { getNumericFilterRangeError, getNumericFilterValueError } from './numericFilterRange';
import { getTemporalFilterError } from './temporalFilterValue';
import { getSelectionFilterError } from './selectionFilterValue';

/** An explicitly empty root clears filters; a partial branch must not be applied. */
export function getFilterDraftError(filter: FilterGroup | undefined, fields: EntityFieldDef[], path: number[] = [], options: { preserveBackendConditions?: boolean } = {}): string | undefined {
    if (!filter) return undefined;
    if (filter.logic !== 'and' && filter.logic !== 'or') return '请选择有效的条件组逻辑';
    if (path.length > 0 && filter.children.length === 0) return `条件组 ${path.join('.')} 为空`;
    for (const [index, child] of filter.children.entries()) {
        const nextPath = [...path, index + 1];
        if (child.type === 'group') {
            const issue = getFilterDraftError(child, fields, nextPath, options);
            if (issue) return issue;
            continue;
        }
        if (!child.field) return `条件 ${nextPath.join('.')} 请选择筛选项`;
        const renderIssue = getFilterConditionRenderIssue(child, fields);
        if (renderIssue) {
            if (options.preserveBackendConditions && child.field && child.backendOperator) continue;
            return renderIssue;
        }
        const field = fields.find((item) => item.key === child.field)!;
        if (child.op === 'empty' || child.op === 'notEmpty' || field.type === 'mine') continue;
        const prefix = `条件 ${nextPath.join('.')}（${field.label}）`;
        if (field.related) {
            if (!['any', 'none', 'all'].includes(child.op) || !isRelatedFilterGroup(child.value) || child.value.children.length === 0) return `${prefix}未填写子条件`;
            const issue = getFilterDraftError(child.value, field.related.fields, [], options);
            if (issue) return `${prefix}：${issue}`;
            continue;
        }
        const values = Array.isArray(child.value) ? child.value : [child.value];
        if (values.length === 0 || values.some((value) => value === undefined || value === null || (typeof value === 'string' && value.trim() === '') || (typeof value === 'number' && !Number.isFinite(value)))) return `${prefix}未填写完整`;
        const issue = field.type === 'number'
            ? (child.op === 'between' ? getNumericFilterRangeError(child.value) : getNumericFilterValueError(child.value))
            : field.type === 'date' ? getTemporalFilterError(field, child) : getSelectionFilterError(field, child);
        if (issue) return `${prefix}：${issue}`;
    }
    return undefined;
}

export function hasNestedFilterGroup(filter: FilterGroup | undefined): boolean {
    return filter?.children.some((child) => child.type === 'group' || (child.type === 'condition' && ['any', 'none', 'all'].includes(child.op))) ?? false;
}

export function isRelatedFilterGroup(value: unknown): value is FilterGroup {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
    const group = value as Partial<FilterGroup>;
    return group.type === 'group' && (group.logic === 'and' || group.logic === 'or') && Array.isArray(group.children);
}
