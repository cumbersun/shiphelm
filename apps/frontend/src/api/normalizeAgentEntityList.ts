import type { AgentEntityListItem } from './codriveAgentTypes';

function asRecord(value: unknown): Record<string, unknown> {
    return value && typeof value === 'object' && !Array.isArray(value)
        ? (value as Record<string, unknown>)
        : {};
}

/** 只接受后端声明的实体类型和路由，拒绝模型或历史数据中的任意链接。 */
export function normalizeAgentEntityList(value: unknown): AgentEntityListItem[] {
    if (!Array.isArray(value)) return [];
    return value
        .map((raw) => {
            const item = asRecord(raw);
            const type = item.type;
            const routeKey = item.route_key ?? item.routeKey;
            const id = typeof item.id === 'string' ? item.id.trim() : '';
            const title = typeof item.title === 'string' ? item.title.trim() : '';
            const subtitle =
                typeof item.subtitle === 'string' ? item.subtitle.trim() : '';
            const validRoute =
                (type === 'requirement' && routeKey === 'requirement_detail') ||
                (type === 'bug' && routeKey === 'bug_detail') ||
                (type === 'work_item' && routeKey === 'requirement_node_tasks');
            if (!validRoute || !id || !title) return null;
            // T101：work_item 必须同时带上 requirement_id + node_code 两个锚点才算合法，
            // 缺任何一个都拼不出正确的跳转路径——宁可整条卡片不渲染，也不给一个点了报错的链接。
            let params: AgentEntityListItem['params'];
            if (type === 'work_item') {
                const rawParams = asRecord(item.params);
                const requirementId =
                    typeof rawParams.requirement_id === 'string' ? rawParams.requirement_id.trim() : '';
                const nodeCode =
                    typeof rawParams.node_code === 'string' ? rawParams.node_code.trim() : '';
                if (!requirementId || !nodeCode) return null;
                params = { requirement_id: requirementId, node_code: nodeCode };
            }
            return {
                type,
                id,
                title,
                ...(subtitle ? { subtitle } : {}),
                routeKey,
                ...(params ? { params } : {}),
            } as AgentEntityListItem;
        })
        .filter((item): item is AgentEntityListItem => item !== null);
}
