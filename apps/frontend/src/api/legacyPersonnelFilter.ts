/** Compatibility for filters saved while the dynamic personnel option existed. */
const personnelKeys = new Set(['actual_proposer', 'assignee_user', 'bug_assignee_user', 'bug_created_by', 'created_by', 'dev', 'pd', 'pdo', 'pmo', 'qc', 'qco', 'requirement_creator', 'schedule_users', 'to', 'ui', 'user', 'watcher', 'current_assignees']);
const legacyToken = '$current_user';

export function fixLegacyPersonnelFilter<T>(payload: T, userId?: string, userName?: string): T {
    function visit(value: unknown): unknown {
        if (Array.isArray(value)) {
            const items = value.map(visit);
            return items.every((item, index) => item === value[index]) ? value : items;
        }
        if (!value || typeof value !== 'object') return value;
        const node = value as Record<string, unknown>;
        const result = Object.fromEntries(Object.entries(node).map(([key, item]) => [key, visit(item)]));
        if (typeof node.field === 'string' && personnelKeys.has(node.field) && 'value' in node) {
            const replace = (item: unknown) => {
                if (item !== legacyToken) return item;
                if (!userId?.trim()) throw new Error('请登录后重新选择筛选人员');
                return userId;
            };
            result.value = Array.isArray(node.value)
                ? (node.value.includes(legacyToken) ? [...new Set(node.value.map(replace))] : result.value)
                : replace(node.value);
            if (node.dicts && typeof node.dicts === 'object' && legacyToken in node.dicts) {
                const dicts = { ...node.dicts } as Record<string, unknown>;
                delete dicts[legacyToken];
                if (userId) dicts[userId] = userName || userId;
                result.dicts = dicts;
            }
        }
        return Object.keys(result).every((key) => result[key] === node[key]) ? node : result;
    }
    return visit(payload) as T;
}
