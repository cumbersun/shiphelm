import { fixLegacyPersonnelFilter } from '@/api/legacyPersonnelFilter';
import type { EntityFieldDef, FilterCondition, FilterGroup, FilterOperator } from './advancedEntityTypes';

export function presentCreatorFilter(filter: FilterGroup, fields: EntityFieldDef[], user?: { userId: string; username: string } | null): FilterGroup {
    const creator = fields.find((field) => field.type === 'user' && ['requirement_creator', 'created_by'].includes(field.key));
    const participant = fields.find((field) => field.key === 'user' && field.type === 'user');
    const watcher = fields.find((field) => field.key === 'watcher' && field.type === 'user');
    const personnel = (key: string): FilterCondition => ({ type: 'condition', field: key, op: 'eq', value: user?.userId, dicts: user ? { [user.userId]: user.username } : undefined });
    const children = filter.children.map((node) => {
        if (node.type === 'group') return presentCreatorFilter(node, fields, user);
        const field = fields.find((item) => item.key === node.field);
        if (field?.related && node.value && typeof node.value === 'object' && 'children' in node.value) {
            const value = presentCreatorFilter(node.value as FilterGroup, field.related.fields, user);
            return value === node.value ? node : { ...node, value };
        }
        if (node.field === 'mine_watching' && watcher) return personnel(watcher.key);
        // Legacy requirement participation also includes the creator. Keep that union.
        if (node.field === 'mine_participated' && participant && creator) return { type: 'group' as const, logic: 'or' as const, children: [personnel(participant.key), personnel(creator.key)] };
        if (node.field === 'mine_created' && creator) return { type: 'condition' as const, field: creator.key, op: 'eq' as const, value: user?.userId, dicts: user ? { [user.userId]: user.username } : undefined };
        if (!user?.userId && field?.type === 'user' && (node.value === '$current_user' || (Array.isArray(node.value) && node.value.includes('$current_user')))) {
            return { ...node, value: undefined, dicts: undefined };
        }
        return node;
    });
    const result = children.every((node, index) => node === filter.children[index]) ? filter : { ...filter, children };
    return user?.userId ? fixLegacyPersonnelFilter(result, user.userId, user.username) : result;
}

export function isSelectionField(field: EntityFieldDef): boolean {
    return field.type === 'enum' || field.type === 'user' || field.type === 'relation';
}

export function isSelectionListOperator(op: FilterOperator): boolean {
    return ['in', 'notIn', 'containsAll', 'notContainsAll', 'setEquals'].includes(op);
}

function token(field: EntityFieldDef, value: unknown): string | undefined {
    if (typeof value === 'string') return value.trim() || undefined;
    if (field.type === 'enum' && (typeof value === 'boolean' || (typeof value === 'number' && Number.isFinite(value)))) return String(value);
    return undefined;
}

export function normalizeSelectionFilterValue(field: EntityFieldDef, value: unknown): unknown {
    return Array.isArray(value) ? [...new Set(value.map((item) => token(field, item)).filter((item): item is string => Boolean(item)))] : token(field, value);
}

export function getSelectionFilterError(field: EntityFieldDef, condition: FilterCondition): string | undefined {
    if (!isSelectionField(field) || condition.op === 'empty' || condition.op === 'notEmpty') return undefined;
    if (isSelectionListOperator(condition.op) || (condition.backendOperator && Array.isArray(condition.value))) {
        return Array.isArray(condition.value) && condition.value.length > 0 && condition.value.every((item) => token(field, item) !== undefined) ? undefined : '请选择有效选项';
    }
    if (condition.op === 'eq' || condition.op === 'neq') return token(field, condition.value) !== undefined ? undefined : '请选择有效选项';
    return undefined; // Legacy handler-name contains filters keep their original semantics.
}

export function hasInvalidSelectionFilter(filter: FilterGroup | undefined, fields: EntityFieldDef[]): boolean {
    return filter?.children.some((node) => {
        if (node.type === 'group') return hasInvalidSelectionFilter(node, fields);
        const field = fields.find((item) => item.key === node.field);
        return field ? Boolean(getSelectionFilterError(field, node)) : false;
    }) ?? false;
}

/** Hide only shortcuts with an equivalent editable personnel representation. */
export function isReplacedPersonnelShortcut(key: string, fields: EntityFieldDef[]): boolean {
    if (key === 'mine_watching') return fields.some((field) => field.key === 'watcher' && field.type === 'user');
    return key === 'mine_participated'
        && fields.some((field) => field.key === 'user' && field.type === 'user')
        && fields.some((field) => ['requirement_creator', 'created_by'].includes(field.key) && field.type === 'user');
}

/** Present supported personnel operators in the same order and wording as Meegle. */
export function getPersonnelFilterOperatorOptions(field: EntityFieldDef, current?: FilterOperator) {
    if (field.type !== 'user') return undefined;
    const order: Array<{ value: FilterOperator; label: string }> = [
        { value: 'in', label: '存在选项属于' },
        { value: 'notIn', label: '全部选项均不属于' },
        { value: 'containsAll', label: '包含' },
        { value: 'notContainsAll', label: '不包含' },
        // Keep a saved exact-set condition intact without offering a ninth operation.
        { value: current === 'setEquals' ? 'setEquals' : 'eq', label: '等于' },
        { value: 'neq', label: '不等于' },
        { value: 'empty', label: '为空' },
        { value: 'notEmpty', label: '不为空' },
    ];
    return order.filter(({ value }) => field.operators.includes(value));
}
