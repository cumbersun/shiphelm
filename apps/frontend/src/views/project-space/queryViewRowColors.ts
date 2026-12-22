/** Shared swatches keep the appearance legend and row indicators consistent. */
import { BUG_STATUS_LABEL } from '@/types/bug';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';

const red = 'var(--color-function-error, var(--tag-priority-p0-fg))';
const orange = 'var(--color-function-warning, var(--tag-status-warning-fg))';
const blue = 'var(--color-promotion-blue, var(--tag-priority-p2-fg))';
const green = 'var(--color-function-success)';
const gray = 'var(--color-text-text-tertiary)';
const purple = 'var(--query-view-row-planning)';
const teal = 'var(--query-view-row-testing)';

export const viewRowColorLegends = {
    none: [],
    priority: [
        { label: 'P0', color: red, values: ['p0', 'urgent', 'critical', '紧急', '最高'] },
        { label: 'P1', color: orange, values: ['p1', 'high', '高'] },
        { label: 'P2', color: blue, values: ['p2', 'medium', '中'] },
        { label: 'P3', color: gray, values: ['p3', 'low', '低'] },
    ],
    status: [
        { label: '待评审', color: red, values: ['pending_review', 'review'] },
        { label: '设计中', color: orange, values: ['designing', 'design'] },
        { label: '排期中', color: purple, values: ['scheduling', 'planning'] },
        { label: '开发中', color: blue, values: ['developing', 'development', 'in_progress', '进行中'] },
        { label: '测试中', color: teal, values: ['testing', '预发测试中'] },
        { label: '发布中', color: blue, values: ['releasing', 'release'] },
        { label: '已完成', color: green, values: ['done', 'completed', 'closed', '已关闭'] },
        { label: '已终止', color: gray, values: ['terminated', 'cancelled', 'canceled'] },
    ],
    type: [
        { label: '需求', color: blue, values: ['requirement', 'requirements'] },
        { label: '任务', color: purple, values: ['task', 'tasks', 'mission', 'missions'] },
        { label: 'BUG', color: red, values: ['bug', 'bugs'] },
        { label: '反馈', color: teal, values: ['feedback'] },
        { label: '项目', color: green, values: ['project', 'projects'] },
    ],
};

type RowColorLegend = { label: string; color: string; values: string[] };

/** Entity aliases are accepted from both the frontend and query API. */
export function getViewRowColorLegends(entity?: string) {
    const type = viewRowColorLegends.type.find(entry => entry.values.includes(entity?.toLowerCase() ?? '') || (entity === 'feedbacks' && entry.label === '反馈'));
    let status: RowColorLegend[] = [];
    if (!entity || type?.label === '需求') status = viewRowColorLegends.status;
    else if (type?.label === 'BUG') {
        const colors: Record<string, string> = { new: orange, handling: green, resolved: red, verifying: green, closed: gray, reopened: orange, rejected: gray, suspended: orange };
        status = Object.entries(BUG_STATUS_LABEL).map(([value, label]) => ({ label, color: colors[value], values: [value] }));
    } else if (type?.label === '任务') status = [
        { label: '待处理', color: orange, values: ['pending'] },
        { label: '处理中', color: green, values: ['in_progress'] },
        { label: '已完成', color: gray, values: ['completed'] },
    ];
    else if (type?.label === '项目') status = [
        { label: '待立项', color: orange, values: ['pending_approval'] },
        { label: '已立项', color: orange, values: ['approved'] },
        { label: '执行中', color: green, values: ['executing'] },
        { label: '验证中', color: teal, values: ['verifying'] },
        { label: '待结项', color: orange, values: ['pending_closure'] },
        { label: '已结项', color: gray, values: ['closed'] },
        { label: '已取消', color: gray, values: ['cancelled'] },
        { label: '已终止', color: gray, values: ['terminated'] },
    ];
    return { ...viewRowColorLegends, status, type: type ? [type] : viewRowColorLegends.type };
}

export function resolveViewRowColor(row: Record<string, unknown>, rule: QueryViewSettings['color'], entity?: string) {
    if (rule === 'none') return undefined;
    const legends = getViewRowColorLegends(entity);
    const lifecycle = String(row.status ?? '').toLowerCase();
    const terminal = legends.status.find((entry) => ['已完成', '已终止'].includes(entry.label)
        && (entry.label === lifecycle || entry.values.includes(lifecycle)));
    if (rule === 'status' && terminal) return terminal.color;
    // Non-requirement entities use their own status code, even if a stale display label remains.
    if (rule === 'status' && entity && !['requirement', 'requirements'].includes(entity.toLowerCase())) {
        const status = legends.status.find(entry => entry.label === lifecycle || entry.values.includes(lifecycle));
        if (status) return status.color;
    }
    const value = String(rule === 'status'
        ? row.statusText || row.status_text || row.current_visible_node || row.status || ''
        : rule === 'type' ? row.entity_type || row.entityType || row.type || entity || '' : row.priority ?? '').trim().toLowerCase();
    return legends[rule].find((entry) => entry.label.toLowerCase() === value || entry.values.includes(value))?.color ?? gray;
}
