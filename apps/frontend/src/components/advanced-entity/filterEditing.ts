import type { EntityFieldDef, FilterCondition, FilterGroup } from './advancedEntityTypes';
import { getTemporalFilterError } from './temporalFilterValue';
import { getNumericFilterValueError, getNumericFilterRangeError } from './numericFilterRange';
import { getSelectionFilterError } from './selectionFilterValue';
import { getFilterDraftError, isRelatedFilterGroup } from './filterDraftValidation';
import { getFilterConditionRenderIssue } from './advancedEntityModel';

export function getFilterValueError(condition: FilterCondition, fields: EntityFieldDef[]): string | undefined {
    if (!condition.field) return '请选择筛选项';
    // Preserve unsupported server conditions losslessly; the builder already explains them.
    if (getFilterConditionRenderIssue(condition, fields)) return undefined;
    const field = fields.find((item) => item.key === condition.field);
    if (!field || field.type === 'mine' || condition.op === 'empty' || condition.op === 'notEmpty') return undefined;
    if (field.related) return !isRelatedFilterGroup(condition.value) || !condition.value.children.length ? '请填写子条件' : getFilterDraftError(condition.value, field.related.fields, [], { preserveBackendConditions: true });
    if (field.type === 'date') return getTemporalFilterError(field, condition);
    if (field.type === 'number') return condition.op === 'between' ? getNumericFilterRangeError(condition.value) : getNumericFilterValueError(condition.value);
    const present = (value: unknown) => value !== undefined && value !== null
        && (typeof value !== 'string' || value.trim().length > 0)
        && (typeof value !== 'number' || Number.isFinite(value));
    const value = condition.value;
    if (condition.op === 'between') {
        if (!Array.isArray(value) || value.length !== 2 || !value.every(present)) return '请填写完整范围';
        return undefined;
    }
    if (!present(value) || (Array.isArray(value) && (!value.length || !value.every(present)))) return '请填写或选择目标值';
    return getSelectionFilterError(field, condition);
}

export function hasInvalidFilterValues(group: FilterGroup | undefined, fields: EntityFieldDef[], nested = false): boolean {
    if (nested && !group?.children.length) return true;
    return group?.children.some((child) => child.type === 'group'
        ? hasInvalidFilterValues(child, fields, true) : Boolean(getFilterValueError(child, fields))) ?? false;
}
