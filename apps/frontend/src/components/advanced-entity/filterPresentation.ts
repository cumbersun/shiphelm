import { getBusinessFilterPresentation, sortBusinessFilterOptions } from './businessFilterPresentation';
import type { EntityFieldDef, FilterCondition, FilterGroup, FilterOperator, SelectOption } from './advancedEntityTypes';
import dayjs from 'dayjs';
import { getTemporalPresetLabel } from './temporalFilterValue';
import { isRelatedFilterGroup } from './filterDraftValidation';

export const OPERATOR_LABELS: Record<FilterOperator, string> = {
    any: '存在一项满足', none: '不存在满足项', all: '每一项均满足',
    containsAll: '包含全部', notContainsAll: '不包含全部', setEquals: '集合相等',
    eq: '等于',
    neq: '不等于',
    in: '属于',
    notIn: '不属于',
    contains: '包含',
    notContains: '不包含',
    empty: '为空',
    notEmpty: '不为空',
    gt: '大于',
    gte: '大于等于',
    lt: '小于',
    lte: '小于等于',
    between: '介于',
};

export function getFilterConditionPresentation(node: FilterCondition, fields: EntityFieldDef[]) {
    const field = fields.find((item) => item.key === node.field);
    const options = new Map<string, SelectOption>();
    const visit = (items: SelectOption[]) => items.forEach((item) => {
        options.set(item.value, item);
        if (item.children) visit(item.children);
    });
    visit(field?.options ?? []);
    const noValue = field?.type === 'mine' || node.op === 'empty' || node.op === 'notEmpty';
    const values = noValue ? [] : (Array.isArray(node.value) ? node.value : [node.value]).map((value) => {
        const key = String(value);
        const option = options.get(key);
        const date = field?.type === 'date' && value != null && value !== '' ? dayjs(value as string) : undefined;
        const label = getTemporalPresetLabel(value) ?? (field?.related && isRelatedFilterGroup(value) ? describeFilter(value, field.related.fields) : undefined) ?? (date?.isValid() ? date.format('YYYY/MM/DD') : value == null ? '未填写'
            : option?.label ?? node.dicts?.[key] ?? (typeof value === 'object' ? JSON.stringify(value) : key));
        return { ...option, value: key, label };
    });
    return {
        field,
        label: field?.label ?? node.field,
        operator: field?.type === 'mine' ? '' : node.renderError ? (node.backendOperator ?? node.op)
            : field?.operatorLabels?.[node.op] ?? OPERATOR_LABELS[node.op] ?? node.backendOperator ?? node.op,
        values: sortBusinessFilterOptions(values, field),
    };
}

export function describeFilter(node: FilterGroup | FilterCondition, fields: EntityFieldDef[]): string {
    if (node.type === 'group') {
        const children = node.children.map((child) => describeFilter(child, fields)).filter(Boolean);
        if (!children.length) return '';
        const text = children.join(node.logic === 'or' ? ' 或 ' : ' 且 ');
        return children.length > 1 ? `（${text}）` : text;
    }
    const { field, label, operator, values } = getFilterConditionPresentation(node, fields);
    return `${label}${operator}${values.length ? `：${values.map((item) => getBusinessFilterPresentation(item, field).label).join(node.op === 'between' ? ' 至 ' : '、')}` : ''}`;
}
