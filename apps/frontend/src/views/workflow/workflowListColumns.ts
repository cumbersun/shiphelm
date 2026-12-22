import type { EntityColumnConfig } from '@/components/advanced-entity/advancedEntityTypes';

export const WORKFLOW_COLUMNS = [
    { key: 'name', label: '名称', width: 200, grow: 16 },
    { key: 'description', label: '描述', width: 220, grow: 18 },
    { key: 'scene', label: '使用场景', width: 90, grow: 7 },
    { key: 'scopeType', label: '级别', width: 80, grow: 6 },
    { key: 'binding', label: '使用位置', width: 160, grow: 16 },
    { key: 'nodeCount', label: '节点数', width: 64, grow: 6 },
    { key: 'owner', label: '所有者', width: 120, grow: 8 },
    { key: 'currentVersion', label: '版本', width: 84, grow: 7 },
    { key: 'callCount', label: '调用次数', width: 72, grow: 6 },
    { key: 'favoriteCount', label: '收藏人数', width: 80, grow: 7 },
    { key: 'updatedAt', label: '更新时间', width: 160, grow: 8 },
    { key: 'status', label: '状态', width: 72, grow: 7 },
    { key: 'actions', label: '操作', width: 64, grow: 5 },
] as const;

export type WorkflowColumnKey = typeof WORKFLOW_COLUMNS[number]['key'];
const keys = WORKFLOW_COLUMNS.map((column) => column.key);

export function normalizeWorkflowColumns(value?: Partial<EntityColumnConfig> | null): EntityColumnConfig {
    const validKeys = (items: unknown) => Array.isArray(items)
        ? [...new Set(items.filter((key): key is WorkflowColumnKey => keys.includes(key)))]
        : [];
    return {
        visible: Array.isArray(value?.visible) ? validKeys(value.visible) : [...keys],
        order: [...new Set([...validKeys(value?.order), ...keys])],
        widths: {},
    };
}

export function workflowColumnsStorageKey(userId: string) {
    return `aicp.workflow-list.columns.v1:${userId}`;
}

export function loadWorkflowColumns(userId: string): EntityColumnConfig {
    try {
        return normalizeWorkflowColumns(JSON.parse(localStorage.getItem(workflowColumnsStorageKey(userId)) || 'null'));
    } catch {
        return normalizeWorkflowColumns();
    }
}

export function saveWorkflowColumns(userId: string, value: EntityColumnConfig) {
    try {
        localStorage.setItem(workflowColumnsStorageKey(userId), JSON.stringify(value));
    } catch {
        // Storage can be unavailable; keep the current page configuration usable.
    }
}

// Match the requirement list's absolute timestamp and Shanghai timezone.
export function formatWorkflowUpdatedAt(value: string) {
    const normalized = value.replace(' ', 'T');
    const timestamp = Date.parse(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?$/.test(normalized) ? `${normalized}+08:00` : normalized);
    if (!Number.isFinite(timestamp)) return '—';
    return new Intl.DateTimeFormat('zh-CN', {
        timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
        hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
    }).format(timestamp).replace(/\//g, '-');
}
