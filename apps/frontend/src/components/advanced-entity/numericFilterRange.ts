import type { EntityFieldDef, FilterGroup } from './advancedEntityTypes';

export function getNumericFilterValueError(value: unknown): string | undefined {
    if (typeof value === 'number' && Number.isFinite(value)) return undefined;
    if (typeof value === 'string' && /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:e[+-]?\d+)?$/i.test(value.trim()) && Number.isFinite(Number(value))) return undefined;
    return '请输入有效数字';
}

export function getNumericFilterRangeError(value: unknown): string | undefined {
    if (!Array.isArray(value) || value.length !== 2 || value.some((item) => item === undefined || item === null || (typeof item === 'string' && item.trim() === ''))) {
        return '请填写最小值和最大值';
    }
    if (value.some((item) => getNumericFilterValueError(item))) return '请输入有效数字';
    if (Number(value[0]) > Number(value[1])) return '最小值不能大于最大值';
    return undefined;
}

export function hasInvalidNumericFilter(filter: FilterGroup | undefined, fields: EntityFieldDef[]): boolean {
    return filter?.children.some((node) => node.type === 'group'
        ? hasInvalidNumericFilter(node, fields)
        : node.op !== 'empty' && node.op !== 'notEmpty' && fields.some((field) => field.key === node.field && field.type === 'number')
            && Boolean(node.op === 'between' ? getNumericFilterRangeError(node.value) : getNumericFilterValueError(node.value))) ?? false;
}
