import type { EntityFieldDef } from './advancedEntityTypes';

// 当前版本暂不开放关系字段入口；保留分类、条件编辑和协议能力，后续统一启用。
const RELATION_FIELDS_ENABLED = false;

export function isFieldVisibleInPicker(field: EntityFieldDef): boolean {
    return RELATION_FIELDS_ENABLED || (!field.related && field.type !== 'relation');
}

export const FIELD_TYPE_CATEGORIES = [
    { value: 'all', label: '全部' },
    { value: 'text', label: '文本' },
    { value: 'number', label: '数字' },
    { value: 'select', label: '选择' },
    { value: 'people', label: '人员' },
    { value: 'time', label: '时间' },
    { value: 'relation', label: '关系' },
    { value: 'other', label: '其他' },
] as const;
export type FieldTypeCategory = typeof FIELD_TYPE_CATEGORIES[number]['value'];

export function getFieldTypeCategory(field: EntityFieldDef): FieldTypeCategory {
    if (field.related || field.type === 'relation') return 'relation';
    if (field.type === 'enum' || field.type === 'boolean') return 'select';
    if (field.type === 'user' || field.type === 'mine') return 'people';
    if (field.type === 'date') return 'time';
    if (field.type === 'text' || field.type === 'number') return field.type;
    return 'other';
}

export function matchesFieldType(field: EntityFieldDef, category: FieldTypeCategory, keyword: string): boolean {
    const query = keyword.trim().toLocaleLowerCase();
    return (category === 'all' || getFieldTypeCategory(field) === category)
        && (!query || field.label.toLocaleLowerCase().includes(query)
            || Boolean(field.related?.fields.some(child => matchesFieldType(child, 'all', query))));
}

export function availableFieldTypeCategories(fields: EntityFieldDef[]) {
    const types = new Set(fields.map(getFieldTypeCategory));
    return FIELD_TYPE_CATEGORIES.filter(({ value }) => value === 'all' || types.has(value));
}

export function groupFieldsByType(fields: EntityFieldDef[]) {
    return FIELD_TYPE_CATEGORIES.filter(({ value }) => value !== 'all').map(({ value, label }) => ({
        value,
        label,
        fields: fields.filter((field) => getFieldTypeCategory(field) === value),
    })).filter((group) => group.fields.length > 0);
}
