import type { EntityFieldDef, SelectOption } from './advancedEntityTypes';

const BUSINESS_FILTER_KEYS = new Set([
    'lead_business', 'lead_business_id', 'leadBusiness', 'business', 'business_id', 'businessLineId',
    'primary_business', 'primary_business_id', 'initiator_business', 'initiating_business',
    'collaborator_business', 'collaboration_business', 'collaboration_business_ids', 'business_ids',
]);
const RESOURCE_ID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** Display only: never feed this label back into options, conditions or saved dictionaries. */
export function getBusinessFilterPresentation(option: SelectOption, field?: Pick<EntityFieldDef, 'key'>) {
    const unavailable = Boolean(field && BUSINESS_FILTER_KEYS.has(field.key)
        && RESOURCE_ID.test(option.value) && (!option.label.trim() || option.label.trim() === option.value));
    return {
        label: unavailable ? `名称不可用 · ${option.value.slice(0, 8)}` : option.label,
        unavailable,
        tooltip: unavailable ? `暂时无法获取业务线名称，仍按原筛选条件查询。\n${option.value}` : undefined,
    };
}

/** Stable presentation ordering; the stored selection and query order stay untouched. */
export function sortBusinessFilterOptions<T extends SelectOption>(options: T[], field?: Pick<EntityFieldDef, 'key'>): T[] {
    return [...options].sort((a, b) => Number(getBusinessFilterPresentation(a, field).unavailable)
        - Number(getBusinessFilterPresentation(b, field).unavailable));
}

export function sortBusinessFilterIds(values: string[], options: SelectOption[], field: EntityFieldDef): string[] {
    const byId = new Map<string, SelectOption>();
    const visit = (items: SelectOption[]) => items.forEach(item => {
        byId.set(item.value, item);
        if (item.children) visit(item.children);
    });
    visit(options);
    return sortBusinessFilterOptions(values.map(value => byId.get(value) ?? { value, label: value }), field).map(item => item.value);
}
