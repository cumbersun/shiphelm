const AGENT_INTERNAL_PATH_PATTERNS = [
    /^\/$/,
    /^\/skills\/?$/,
    /^\/project-space\/requirements(?:\/[^/?#]+)?\/?$/,
    // T111：抽屉路由（requirementId 走 query，而非 path 段），resolveAgentRoute.ts 生成的
    // requirement_detail / requirement_detail_tab / requirement_node_tasks 链接都落在这里。
    /^\/project-space\/requirements-v2\/?$/,
    /^\/project-space\/projects\/[^/?#]+\/?$/,
    /^\/project-space\/bugs\/[^/?#]+\/?$/,
] as const;

const AGENT_LINK_BASE_ORIGIN = 'https://codrive.local';

/**
 * 仅允许 Agent 导航白名单对应的站内路径。
 * 返回规范化后的 React Router 地址；外链和未授权站内路径均返回 null。
 */
export function resolveAgentMarkdownInternalHref(
    href: string | undefined,
): string | null {
    const candidate = href?.trim();
    if (
        !candidate ||
        !candidate.startsWith('/') ||
        candidate.startsWith('//') ||
        candidate.includes('\\')
    ) {
        return null;
    }

    try {
        const url = new URL(candidate, AGENT_LINK_BASE_ORIGIN);
        if (
            url.origin !== AGENT_LINK_BASE_ORIGIN ||
            !AGENT_INTERNAL_PATH_PATTERNS.some((pattern) =>
                pattern.test(url.pathname),
            )
        ) {
            return null;
        }
        // T119：旧式需求详情路径（/project-space/requirements/:id，模型手写或旧消息回显）
        // 统一改写为 requirements-v2 抽屉路由——旧全屏路由在 v2 空间已打不开
        //（2026-08-27 实测"需求不存在或已被删除"），与 resolveAgentRoute 的 T111 口径对齐。
        const legacyRequirement = /^\/project-space\/requirements\/([^/?#]+)\/?$/.exec(url.pathname);
        if (legacyRequirement) {
            const search = new URLSearchParams(url.search);
            search.set('requirementId', decodeSafe(legacyRequirement[1]));
            return `/project-space/requirements-v2?${search.toString()}${url.hash}`;
        }
        return `${url.pathname}${url.search}${url.hash}`;
    } catch {
        return null;
    }
}

function decodeSafe(value: string): string {
    try {
        return decodeURIComponent(value);
    } catch {
        return value;
    }
}

export function isAgentMarkdownExternalHref(
    href: string | undefined,
): boolean {
    const candidate = href?.trim();
    if (!candidate) return false;

    try {
        const protocol = new URL(candidate).protocol;
        return ['http:', 'https:', 'mailto:', 'tel:'].includes(protocol);
    } catch {
        return false;
    }
}
