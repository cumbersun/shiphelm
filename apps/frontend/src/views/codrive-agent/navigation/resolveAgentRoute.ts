/**
 * navigation_open → 站内路径（白名单）
 * 不支持的 route_key 返回 error，由调用方 toast / 忽略。
 */
import type { PendingNavigation } from '../sse/agentStreamReducer';

/** 一期白名单：至少需求详情；项目 / 工作台顺带支持 */
export const AGENT_ROUTE_WHITELIST = [
    'requirement_detail',
    'requirement_detail_tab',
    'requirement_node_tasks',
    'bug_detail',
    'project_detail',
    'workbench',
] as const;

export type AgentRouteKey = (typeof AGENT_ROUTE_WHITELIST)[number];

export type ResolveAgentRouteOk = {
    ok: true;
    path: string;
    routeKey: AgentRouteKey;
};

export type ResolveAgentRouteErr = {
    ok: false;
    reason: 'unsupported_route' | 'missing_id' | 'invalid';
    message: string;
    routeKey?: string;
};

export type ResolveAgentRouteResult = ResolveAgentRouteOk | ResolveAgentRouteErr;

export function isWhitelistedRouteKey(key: string): key is AgentRouteKey {
    return (AGENT_ROUTE_WHITELIST as readonly string[]).includes(key);
}

/**
 * 将 navigation_open 载荷解析为 React Router 路径。
 */
export function resolveAgentRoute(
    input: PendingNavigation | null | undefined,
): ResolveAgentRouteResult {
    if (!input?.routeKey?.trim()) {
        return {
            ok: false,
            reason: 'invalid',
            message: '缺少 route_key',
        };
    }

    const routeKey = input.routeKey.trim();
    if (!isWhitelistedRouteKey(routeKey)) {
        return {
            ok: false,
            reason: 'unsupported_route',
            message: `不支持的页面：${routeKey}`,
            routeKey,
        };
    }

    const params = input.params ?? {};
    const targetId = input.target?.id?.trim() || '';

    switch (routeKey) {
        case 'requirement_detail': {
            const id =
                firstNonEmpty(
                    params.requirement_id,
                    params.id,
                    targetId,
                ) ?? '';
            if (!id) {
                return {
                    ok: false,
                    reason: 'missing_id',
                    message: '需求详情缺少 id',
                    routeKey,
                };
            }
            // T111：走 requirements-v2 抽屉路由而非 /requirements/:id 整页路由（Board）。
            // 后者不带 spaceId 上下文，跨空间打开会被权限校验拦下；抽屉路由用 requirementId
            // 查询参数打开，缺失/不一致的 spaceId 由页面自身按需求所属空间自愈
            // （见 resolveCanonicalRequirementSpaceId），不强依赖这里传出 spaceId。
            const search = new URLSearchParams({ requirementId: id });
            const spaceId = firstNonEmpty(params.space_id);
            if (spaceId) search.set('spaceId', spaceId);
            return {
                ok: true,
                path: `/project-space/requirements-v2?${search.toString()}`,
                routeKey,
            };
        }
        case 'requirement_detail_tab': {
            const requirementId =
                firstNonEmpty(
                    params.requirement_id,
                    params.id,
                    targetId,
                ) ?? '';
            const tab = firstNonEmpty(params.tab) ?? '';
            if (!requirementId || !['bugs', 'activity'].includes(tab)) {
                return {
                    ok: false,
                    reason: requirementId ? 'invalid' : 'missing_id',
                    message: requirementId
                        ? '需求详情标签不受支持'
                        : '需求详情标签缺少需求 id',
                    routeKey,
                };
            }
            const search = new URLSearchParams({ requirementId, agentTab: tab });
            const spaceId = firstNonEmpty(params.space_id);
            if (spaceId) search.set('spaceId', spaceId);
            return {
                ok: true,
                path: `/project-space/requirements-v2?${search.toString()}`,
                routeKey,
            };
        }
        case 'requirement_node_tasks': {
            const requirementId =
                firstNonEmpty(
                    params.requirement_id,
                    params.id,
                    targetId,
                ) ?? '';
            const nodeCode = firstNonEmpty(params.node_code) ?? '';
            if (!requirementId || !nodeCode) {
                return {
                    ok: false,
                    reason: 'missing_id',
                    message: !requirementId
                        ? '需求节点任务缺少需求 id'
                        : '需求节点任务缺少 node_code',
                    routeKey,
                };
            }
            const search = new URLSearchParams({ requirementId, agentNodeCode: nodeCode });
            const spaceId = firstNonEmpty(params.space_id);
            if (spaceId) search.set('spaceId', spaceId);
            const fallbackNodeCode = firstNonEmpty(params.fallback_node_code);
            if (fallbackNodeCode) {
                search.set('agentFallbackNodeCode', fallbackNodeCode);
            }
            if (params.prompt_create_for_current_user === '1') {
                search.set('agentPromptCreate', '1');
            }
            if (params.show_all_tasks === '1') {
                search.set('agentShowAllTasks', '1');
            }
            return {
                ok: true,
                path: `/project-space/requirements-v2?${search.toString()}`,
                routeKey,
            };
        }
        case 'project_detail': {
            const id =
                firstNonEmpty(params.project_id, params.id, targetId) ?? '';
            if (!id) {
                return {
                    ok: false,
                    reason: 'missing_id',
                    message: '项目详情缺少 id',
                    routeKey,
                };
            }
            return {
                ok: true,
                path: `/project-space/projects/${encodeURIComponent(id)}`,
                routeKey,
            };
        }
        case 'bug_detail': {
            const id = firstNonEmpty(params.bug_id, params.id, targetId) ?? '';
            if (!id) {
                return {
                    ok: false,
                    reason: 'missing_id',
                    message: 'Bug 详情缺少 id',
                    routeKey,
                };
            }
            return {
                ok: true,
                path: `/project-space/bugs/${encodeURIComponent(id)}`,
                routeKey,
            };
        }
        case 'workbench':
            return { ok: true, path: '/', routeKey };
        default:
            return {
                ok: false,
                reason: 'unsupported_route',
                message: `不支持的页面：${routeKey}`,
                routeKey,
            };
    }
}

/**
 * 由 thread_bound 字段生成 Context Bar 文案
 */
export function formatBoundContextLabel(input: {
    pageType?: string | null;
    pageContextId?: string | null;
    entityTitle?: string | null;
    objectId?: string | null;
}): string | null {
    const pageType = input.pageType?.trim();
    const pageContextId = input.pageContextId?.trim();
    const title = input.entityTitle?.trim();

    if (pageType === 'requirement_detail' && pageContextId) {
        return title ? `需求 · ${title}` : '需求详情';
    }
    if (pageType === 'project_detail' && pageContextId) {
        return title ? `项目 · ${title}` : '项目详情';
    }
    if (pageType === 'workbench') {
        return '工作台';
    }
    if (pageType && pageContextId) {
        return title || '当前页面';
    }
    if (input.objectId) {
        return '当前页面';
    }
    return null;
}

function firstNonEmpty(
    ...vals: Array<string | undefined | null>
): string | undefined {
    for (const v of vals) {
        const t = v?.trim();
        if (t) return t;
    }
    return undefined;
}
