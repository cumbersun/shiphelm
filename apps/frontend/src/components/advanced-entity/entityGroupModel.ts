/**
 * @file src/components/advanced-entity/entityGroupModel.ts
 * @module query-views
 * @description 三级分组规范化、组合值展示与展开路径。
 * @owner hankin
 */
import type {
    EntityFieldDef,
    EntityGroupPathSegment,
    EntityQueryGroup,
    SelectOption,
} from './advancedEntityTypes';

export const MAX_ENTITY_GROUP_LEVELS = 3;
export const DEFAULT_EXPANDED_ENTITY_GROUP_COUNT = 5;
export const ENTITY_GROUP_LEAF_PAGE_SIZE = 50;

export type EntityGroupCategory =
    | 'recommended'
    | 'text'
    | 'select'
    | 'people'
    | 'time'
    | 'relation'
    | 'other';

export const ENTITY_GROUP_CATEGORIES: Array<{ value: EntityGroupCategory; label: string }> = [
    { value: 'recommended', label: '推荐' },
    { value: 'text', label: '文本' },
    { value: 'select', label: '选择' },
    { value: 'people', label: '人员' },
    { value: 'time', label: '时间' },
    { value: 'relation', label: '关系' },
    { value: 'other', label: '其他' },
];

export type ResolvedEntityGroupNode = Omit<EntityQueryGroup, 'children'> & {
    id: string;
    label: string;
    valueLabels?: string[];
    depth: number;
    path: EntityGroupPathSegment[];
    children?: ResolvedEntityGroupNode[];
};

export function normalizeGroupFields(value: unknown, fields: EntityFieldDef[]): string[] {
    const candidates = typeof value === 'string'
        ? [value]
        : Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
    const supported = new Set(fields.filter((field) => field.groupable).map((field) => field.key));
    return [...new Set(candidates.map((item) => item.trim()).filter((item) => supported.has(item)))]
        .slice(0, MAX_ENTITY_GROUP_LEVELS);
}

export function updateEntityGroupField(
    value: string[],
    index: number,
    fieldKey: string,
): string[] {
    const next = [...value];
    next[index] = fieldKey;
    return [...new Set(next.filter(Boolean))].slice(0, MAX_ENTITY_GROUP_LEVELS);
}

export function removeEntityGroupField(value: string[], index: number): string[] {
    return value.filter((_field, fieldIndex) => fieldIndex !== index);
}

export function moveEntityGroupField(value: string[], fromIndex: number, toIndex: number): string[] {
    if (fromIndex === toIndex || !value[fromIndex] || !value[toIndex]) return value;
    const next = [...value];
    const [moved] = next.splice(fromIndex, 1);
    next.splice(toIndex, 0, moved);
    return next;
}

export function getEntityGroupFieldsByCategory(
    fields: EntityFieldDef[],
    category: EntityGroupCategory,
    selectedFields: string[],
    currentIndex: number,
): EntityFieldDef[] {
    const selectedElsewhere = new Set(selectedFields.filter((_key, index) => index !== currentIndex));
    return fields.filter((field) => field.groupable
        && !selectedElsewhere.has(field.key)
        && (category === 'recommended' || getEntityGroupCategory(field) === category));
}

export function getEntityGroupCategory(field: EntityFieldDef): Exclude<EntityGroupCategory, 'recommended'> {
    if (field.type === 'text') return 'text';
    if (field.type === 'enum' || field.type === 'boolean') return 'select';
    if (field.type === 'user') return 'people';
    if (field.type === 'date') return 'time';
    if (field.type === 'relation') return 'relation';
    return 'other';
}

export function resolveEntityGroupTree(
    groups: EntityQueryGroup[],
    dicts: Record<string, Record<string, string>> | undefined,
    fields: EntityFieldDef[],
): ResolvedEntityGroupNode[] {
    return resolveLevel(groups, [], dicts, fields);
}

export function getDefaultExpandedEntityGroupIds(
    nodes: ResolvedEntityGroupNode[],
    limit = DEFAULT_EXPANDED_ENTITY_GROUP_COUNT,
): Set<string> {
    const expandedIds = new Set<string>();
    // 全树共用末级分组预算，避免多级分组按每层数量相乘触发首屏请求。
    let remaining = Math.max(0, limit);
    const visit = (siblings: ResolvedEntityGroupNode[]): boolean => {
        let expanded = false;
        for (const node of siblings) {
            if (remaining === 0) break;
            if (node.children?.length) {
                if (!visit(node.children)) continue;
            } else {
                remaining -= 1;
            }
            expandedIds.add(node.id);
            expanded = true;
        }
        return expanded;
    };
    visit(nodes);
    return expandedIds;
}

export function getVisibleExpandedEntityLeafGroups(
    nodes: ResolvedEntityGroupNode[],
    expandedIds: Set<string>,
): ResolvedEntityGroupNode[] {
    const leaves: ResolvedEntityGroupNode[] = [];
    const visit = (siblings: ResolvedEntityGroupNode[]) => {
        siblings.forEach((node) => {
            if (!expandedIds.has(node.id)) return;
            if (node.children?.length) {
                visit(node.children);
                return;
            }
            leaves.push(node);
        });
    };
    visit(nodes);
    return leaves;
}

function resolveLevel(
    groups: EntityQueryGroup[],
    parentPath: EntityGroupPathSegment[],
    dicts: Record<string, Record<string, string>> | undefined,
    fields: EntityFieldDef[],
): ResolvedEntityGroupNode[] {
    return groups.map((group) => {
        const path = [...parentPath, { key: group.key, value: group.value }];
        const node: ResolvedEntityGroupNode = {
            key: group.key,
            value: group.value,
            count: group.count,
            id: createEntityGroupPathId(path),
            label: resolveEntityGroupLabel(group.key, group.value, dicts, fields),
            ...(Array.isArray(group.value) && group.value.length ? { valueLabels: group.value.map((value) => resolveEntityGroupLabel(group.key, value, dicts, fields)) } : {}),
            depth: parentPath.length,
            path,
        };
        if (group.children?.length) {
            node.children = resolveLevel(group.children, path, dicts, fields);
        }
        return node;
    });
}

export function createEntityGroupPathId(path: EntityGroupPathSegment[]): string {
    return path.map((segment) => `${segment.key}:${stableGroupValue(segment.value)}`).join('|');
}

export function resolveEntityGroupLabel(
    key: string,
    value: unknown | null,
    dicts: Record<string, Record<string, string>> | undefined,
    fields: EntityFieldDef[],
): string {
    if (Array.isArray(value)) return value.length ? value.map((part) => resolveEntityGroupLabel(key, part, dicts, fields)).join('、') : '未设置';
    if (value === null || value === undefined || value === '') return '未分组';
    const raw = stableGroupValue(value);
    const dictLabel = dicts?.[key]?.[raw];
    if (dictLabel?.trim() && dictLabel.trim() !== raw) return dictLabel.trim();
    const field = fields.find((field) => field.key === key);
    if (field?.type === 'boolean' && (raw === 'true' || raw === 'false')) return raw === 'true' ? '是' : '否';
    const option = findOption(field?.options, raw);
    return option?.label?.trim() || raw;
}

function findOption(options: SelectOption[] | undefined, value: string): SelectOption | undefined {
    for (const option of options ?? []) {
        if (option.value === value) return option;
        const nested = findOption(option.children, value);
        if (nested) return nested;
    }
    return undefined;
}

function stableGroupValue(value: unknown): string {
    if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
        return String(value);
    }
    try {
        return JSON.stringify(value);
    } catch {
        return String(value);
    }
}
