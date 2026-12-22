/**
 * @file src/components/advanced-entity/entitySortModel.ts
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner hankin
 */
import type { EntityFieldDef, EntitySortRule } from './advancedEntityTypes';

export function addEntitySortRule(
    rules: EntitySortRule[],
    fields: EntityFieldDef[],
): EntitySortRule[] {
    const selected = new Set(rules.map((rule) => rule.field));
    const field = fields.find((item) => item.sortable && !selected.has(item.key));
    return field ? [...rules, { field: field.key, order: 'asc' }] : rules;
}

export function updateEntitySortRule(
    rules: EntitySortRule[],
    index: number,
    patch: Partial<EntitySortRule>,
): EntitySortRule[] {
    if (!rules[index]) return rules;
    return rules.map((rule, ruleIndex) => ruleIndex === index ? { ...rule, ...patch } : rule);
}

export function removeEntitySortRule(rules: EntitySortRule[], index: number): EntitySortRule[] {
    if (!rules[index]) return rules;
    return rules.filter((_rule, ruleIndex) => ruleIndex !== index);
}

export function moveEntitySortRule(
    rules: EntitySortRule[],
    fromIndex: number,
    toIndex: number,
): EntitySortRule[] {
    if (fromIndex === toIndex || !rules[fromIndex] || !rules[toIndex]) return rules;
    const next = [...rules];
    const [moved] = next.splice(fromIndex, 1);
    next.splice(toIndex, 0, moved);
    return next;
}

export function getEntitySortFieldOptions(
    fields: EntityFieldDef[],
    rules: EntitySortRule[],
    currentIndex: number,
) {
    const selected = new Set(rules
        .filter((_rule, index) => index !== currentIndex)
        .map((rule) => rule.field));
    return fields
        .filter((field) => field.sortable && !selected.has(field.key))
        .map((field) => ({ value: field.key, label: field.label }));
}

export function getSortDirectionLabels(): [string, string] {
    return ['升序', '降序'];
}
