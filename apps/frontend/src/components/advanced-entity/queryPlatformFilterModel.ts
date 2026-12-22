import type { QueryPlatformFilterNode } from '@/api/queryPlatformApi';
import { getNumericFilterRangeError, getNumericFilterValueError } from './numericFilterRange';
import { getFilterDraftError, isRelatedFilterGroup } from './filterDraftValidation';
import { getTemporalFilterError } from './temporalFilterValue';
import { getSelectionFilterError, isSelectionField, normalizeSelectionFilterValue } from './selectionFilterValue';
import type {
    EntityFieldDef,
    FilterCondition,
    FilterGroup,
    FilterOperator,
} from './advancedEntityTypes';

export const BACKEND_TO_FRONTEND_FILTER_OPERATOR: Record<string, FilterOperator> = {
    any: 'any', none: 'none', all: 'all',
    equals: 'eq',
    not_equals: 'neq',
    in: 'in',
    all_not_in: 'notIn',
    contains_all: 'containsAll',
    not_contains_all: 'notContainsAll',
    set_equals: 'setEquals',
    contains: 'contains',
    not_contains: 'notContains',
    is_empty: 'empty',
    is_not_empty: 'notEmpty',
    gt: 'gt',
    gte: 'gte',
    lt: 'lt',
    lte: 'lte',
    between: 'between',
};

const FRONTEND_TO_BACKEND_FILTER_OPERATOR: Record<FilterOperator, string> = {
    any: 'any', none: 'none', all: 'all',
    eq: 'equals',
    neq: 'not_equals',
    in: 'in',
    notIn: 'all_not_in',
    containsAll: 'contains_all',
    notContainsAll: 'not_contains_all',
    setEquals: 'set_equals',
    contains: 'contains',
    notContains: 'not_contains',
    empty: 'is_empty',
    notEmpty: 'is_not_empty',
    gt: 'gt',
    gte: 'gte',
    lt: 'lt',
    lte: 'lte',
    between: 'between',
};

export function serializeQueryPlatformFilter(
    filter: FilterGroup | undefined,
    fields: EntityFieldDef[],
): { filter?: QueryPlatformFilterNode; warnings: string[] } {
    const warnings = new Set<string>();
    const fieldByKey = new Map(fields.map((field) => [field.key, field]));
    return {
        filter: serializeQueryPlatformFilterNode(filter, fieldByKey, warnings),
        warnings: [...warnings],
    };
}

export function serializeQueryPlatformFilterNode(
    filter: FilterGroup | undefined,
    fieldByKey: ReadonlyMap<string, EntityFieldDef>,
    warnings: Set<string>,
): QueryPlatformFilterNode | undefined {
    if (!filter) return undefined;
    const children = filter.children.flatMap((child) => {
        if (child.type === 'group') {
            const group = serializeQueryPlatformFilterNode(child, fieldByKey, warnings);
            return group ? [group] : [];
        }
        const condition = serializeQueryPlatformCondition(child, fieldByKey, warnings);
        return condition ? [condition] : [];
    });
    if (children.length === 0) return undefined;
    if (children.length === 1) return children[0];
    return { logic: filter.logic, children };
}

function serializeQueryPlatformCondition(
    condition: FilterCondition,
    fieldByKey: ReadonlyMap<string, EntityFieldDef>,
    warnings: Set<string>,
): QueryPlatformFilterNode | undefined {
    const field = fieldByKey.get(condition.field);
    if (condition.renderError || !field || !field.operators.includes(condition.op)) {
        if (condition.field && condition.backendOperator) {
            warnings.add(`筛选条件“${field?.label ?? condition.field}”无法按当前 Schema 编辑，已按后端原始条件查询`);
            const rawNode: QueryPlatformFilterNode = {
                field: condition.field,
                operator: condition.backendOperator,
            };
            if (condition.backendValue !== undefined) rawNode.value = condition.backendValue;
            else if (condition.value !== undefined) rawNode.value = condition.value;
            return rawNode;
        }
        warnings.add(`筛选字段“${field?.label || condition.field || '未提供'}”或操作符暂不受当前 Schema 支持`);
        return undefined;
    }
    if (field.related) {
        const node: QueryPlatformFilterNode = { field: condition.field, operator: FRONTEND_TO_BACKEND_FILTER_OPERATOR[condition.op] };
        if (condition.op === 'empty' || condition.op === 'notEmpty') return node;
        if (!['any', 'none', 'all'].includes(condition.op) || !isRelatedFilterGroup(condition.value) || condition.value.children.length === 0 || getFilterDraftError(condition.value, field.related.fields, [], { preserveBackendConditions: true })) {
            warnings.add(`关联条件“${field.label}”未填写完整`);
            return undefined;
        }
        node.value = serializeQueryPlatformFilterNode(condition.value, new Map(field.related.fields.map((child) => [child.key, child])), warnings);
        return node.value ? node : undefined;
    }
    let conditionValue = field.type === 'mine' ? true : condition.value;
    if (isSelectionField(field) && ['eq', 'neq', 'in', 'notIn', 'containsAll', 'notContainsAll', 'setEquals'].includes(condition.op)) {
        const error = getSelectionFilterError(field, condition);
        if (error) {
            warnings.add(`筛选字段“${field.label}”：${error}`);
            return undefined;
        }
        conditionValue = normalizeSelectionFilterValue(field, condition.value);
    }
    if (field.type === 'date') {
        const error = getTemporalFilterError(field, condition);
        if (error) {
            warnings.add(`筛选字段“${field.label}”：${error}`);
            return undefined;
        }
    }
    if (field.type === 'number' && condition.op !== 'empty' && condition.op !== 'notEmpty') {
        const error = condition.op === 'between' ? getNumericFilterRangeError(conditionValue) : getNumericFilterValueError(conditionValue);
        if (error) {
            warnings.add(`筛选字段“${field.label}”：${error}`);
            return undefined;
        }
        conditionValue = condition.op === 'between' ? (conditionValue as Array<number | string>).map(Number) : Number(conditionValue);
    }
    if (!hasConditionValue({ ...condition, value: conditionValue })) return undefined;

    const node: QueryPlatformFilterNode = {
        field: condition.field,
        operator: FRONTEND_TO_BACKEND_FILTER_OPERATOR[condition.op],
    };
    if (condition.op !== 'empty' && condition.op !== 'notEmpty') node.value = conditionValue;
    return node;
}

function hasConditionValue(condition: FilterCondition) {
    if (condition.op === 'empty' || condition.op === 'notEmpty') return true;
    if (condition.value === undefined || condition.value === null || condition.value === '') return false;
    if (Array.isArray(condition.value)) return condition.value.length > 0;
    return true;
}

export function parseQueryPlatformFilter(
    node: QueryPlatformFilterNode | undefined,
): FilterGroup | undefined {
    if (!node || (!isQueryPlatformConditionNode(node) && (!node.children || node.children.length === 0))) {
        return undefined;
    }
    if (isQueryPlatformConditionNode(node)) {
        return { type: 'group', logic: 'and', children: [parseQueryPlatformCondition(node)] };
    }
    const children: Array<FilterGroup | FilterCondition> = [];
    for (const child of node.children ?? []) {
        if (isQueryPlatformConditionNode(child)) {
            children.push(parseQueryPlatformCondition(child));
            continue;
        }
        const group = parseQueryPlatformFilter(child);
        if (group) children.push(group);
    }
    if (children.length === 0) return undefined;
    return {
        type: 'group',
        logic: String(node.logic).toLowerCase() === 'or' ? 'or' : 'and',
        children,
    };
}

function isQueryPlatformConditionNode(node: QueryPlatformFilterNode): boolean {
    return node.field !== undefined
        || node.operator !== undefined
        || Object.prototype.hasOwnProperty.call(node, 'value');
}

function parseQueryPlatformCondition(node: QueryPlatformFilterNode): FilterCondition {
    const field = typeof node.field === 'string' ? node.field : '';
    const backendOperator = typeof node.operator === 'string' ? node.operator : undefined;
    const op = backendOperator ? BACKEND_TO_FRONTEND_FILTER_OPERATOR[backendOperator] : undefined;
    let renderError: string | undefined;
    if (!field) {
        renderError = '后端筛选条件缺少字段标识';
    } else if (!backendOperator) {
        renderError = `后端字段“${field}”缺少操作符`;
    } else if (!op) {
        renderError = `后端操作符“${backendOperator}”暂不受前端支持`;
    }
    const related = backendOperator === 'any' || backendOperator === 'none' || backendOperator === 'all';
    const condition: FilterCondition = {
        type: 'condition',
        field,
        op: op ?? 'eq',
        value: related ? parseQueryPlatformFilter(node.value as QueryPlatformFilterNode) : node.value,
        ...(related ? { backendValue: node.value } : {}),
        backendOperator,
        renderError,
    };
    if (node.dicts && typeof node.dicts === 'object') {
        condition.dicts = Object.fromEntries(Object.entries(node.dicts).filter(
            ([key, label]) => key.trim() && typeof label === 'string' && label.trim(),
        ));
    }
    return condition;
}
