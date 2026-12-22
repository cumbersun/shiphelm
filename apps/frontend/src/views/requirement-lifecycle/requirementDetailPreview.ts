export const REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH = 960;
export const REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH = 'max(960px, min(max(960px, 65vw), calc(100vw - 48px)))';
export const REQUIREMENT_DETAIL_PREVIEW_NAVIGATION_RIGHT = 'calc(max(960px, min(max(960px, 65vw), calc(100vw - 48px))) + 16px)';
export const REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT = 1160;

/** 标准 query：当前打开的需求，见 QUERY-PARAM-STANDARD.md */
export const REQUIREMENT_ID_QUERY_PARAM = 'requirementId';
/** 标准 query：当前打开的 BUG */
export const BUG_ID_QUERY_PARAM = 'bugId';
/** 标准 query：当前打开的项目 */
export const PROJECT_ID_QUERY_PARAM = 'projectId';
/** 旧名，仅读链接兼容 */
export const REQUIREMENT_PREVIEW_ID_PARAM = 'previewRequirementId';
/** 列表页抽屉深链：在已打开的需求抽屉内进入任务执行视图（非独立路由） */
export const REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM = 'workItemId';
/** 从需求文档区打开合并验收报告时的展示模式 */
export const ACCEPTANCE_DOCUMENT_VIEW_PARAM = 'acceptanceDocument';
/**
 * 需求抽屉全屏态。带 requirement 前缀是因为需求抽屉与 BUG 抽屉会出现在同一 URL 上
 * （BUG 详情内可开需求预览），共用无前缀的 fullscreen 会互相误判。
 */
export const REQUIREMENT_FULLSCREEN_PARAM = 'requirementFullscreen';

export function readOpenedRequirementId(searchParams: URLSearchParams): string | null {
    return searchParams.get(REQUIREMENT_ID_QUERY_PARAM)?.trim()
        || searchParams.get(REQUIREMENT_PREVIEW_ID_PARAM)?.trim()
        || searchParams.get('previewId')?.trim()
        || null;
}

export function readRequirementExecutionWorkItemId(searchParams: URLSearchParams, requirementId: string | undefined): string {
    return requirementId && readOpenedRequirementId(searchParams) === requirementId
        ? searchParams.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM)?.trim() || ''
        : '';
}

export function readOpenedBugId(searchParams: URLSearchParams): string | null {
    return searchParams.get(BUG_ID_QUERY_PARAM)?.trim()
        || searchParams.get('previewBugId')?.trim()
        || null;
}

export function readRequirementFullscreen(searchParams: URLSearchParams): boolean {
    return searchParams.get(REQUIREMENT_FULLSCREEN_PARAM) === '1';
}

export function mergeRequirementFullscreenParams(
    searchParams: URLSearchParams,
    fullscreen: boolean,
): URLSearchParams {
    const next = new URLSearchParams(searchParams);
    if (fullscreen) {
        next.set(REQUIREMENT_FULLSCREEN_PARAM, '1');
    } else {
        next.delete(REQUIREMENT_FULLSCREEN_PARAM);
    }
    return next;
}

export function readOpenedProjectId(searchParams: URLSearchParams): string | null {
    return searchParams.get(PROJECT_ID_QUERY_PARAM)?.trim()
        || searchParams.get('previewProjectId')?.trim()
        || null;
}

export function shouldOpenRequirementDetailDrawer(viewportWidth?: number): boolean {
    const width = viewportWidth ?? (typeof window !== 'undefined' ? window.innerWidth : REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT);
    return width >= REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT;
}

export type BuildRequirementDetailFullPagePathOptions = {
    searchParams?: URLSearchParams | Record<string, string | null | undefined>;
    preserveCurrentSearch?: boolean;
};

/** 站内相对路径安全校验；非法路径返回空串（与各详情页 safeInternalReturnPath 保持一致） */
export function safeRequirementReturnPath(value: string | null | undefined): string {
    const path = value?.trim() ?? '';
    if (!path || !path.startsWith('/') || path.startsWith('//')) return '';
    return path;
}

/**
 * 在需求全屏路径上附加来源页面作为 returnTo，供全屏关闭时回到原入口。
 * 来源路径整体作为单个查询参数值，避免原始查询串截断；全屏详情页自身不作为返回来源。
 */
export function attachRequirementReturnTo(fullPath: string, sourcePath: string): string {
    const [basePath, query = ''] = fullPath.split('?');
    const params = new URLSearchParams(query);
    const returnTo = safeRequirementReturnPath(sourcePath);
    const isRequirementDetailRoute = /^\/project-space\/requirements\/[^/?#]+/.test(sourcePath) || sourcePath.startsWith('/board/');
    if (returnTo && !isRequirementDetailRoute) params.set('returnTo', returnTo);
    const suffix = params.toString() ? `?${params.toString()}` : '';
    return `${basePath}${suffix}`;
}

function applySearchParams(
    params: URLSearchParams,
    searchParams?: URLSearchParams | Record<string, string | null | undefined>,
) {
    if (!searchParams) return;
    if (searchParams instanceof URLSearchParams) {
        searchParams.forEach((value, key) => {
            params.set(key, value);
        });
        return;
    }
    for (const [key, value] of Object.entries(searchParams)) {
        if (value != null && value !== '') {
            params.set(key, value);
        }
    }
}

export function buildRequirementDetailFullPagePath(
    requirementId: string,
    options: BuildRequirementDetailFullPagePathOptions = {},
): string {
    const params = new URLSearchParams();

    if (options.preserveCurrentSearch && typeof window !== 'undefined') {
        new URLSearchParams(window.location.search).forEach((value, key) => {
            params.set(key, value);
        });
    }

    applySearchParams(params, options.searchParams);
    // 整页路由本身就是全屏，不需要带抽屉全屏标记
    params.delete(REQUIREMENT_FULLSCREEN_PARAM);

    const suffix = params.toString() ? `?${params.toString()}` : '';
    return `/project-space/requirements/${encodeURIComponent(requirementId)}${suffix}`;
}

export type BuildRequirementWorkItemExecutionPathOptions = {
    searchParams?: URLSearchParams | Record<string, string | null | undefined>;
    preserveCurrentSearch?: boolean;
    /** 默认走项目空间需求路由；兼容旧 /board/:id */
    routeBase?: 'project-space' | 'board';
};

/** 全屏模式：任务执行独立路由 */
export function buildRequirementWorkItemExecutionPath(
    requirementId: string,
    workItemId: string,
    options: BuildRequirementWorkItemExecutionPathOptions = {},
): string {
    const params = new URLSearchParams();

    if (options.preserveCurrentSearch && typeof window !== 'undefined') {
        new URLSearchParams(window.location.search).forEach((value, key) => {
            // 全屏执行页不需要抽屉深链参数
            if (
                key === REQUIREMENT_ID_QUERY_PARAM
                || key === REQUIREMENT_PREVIEW_ID_PARAM
                || key === REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM
                || key === BUG_ID_QUERY_PARAM
                || key === REQUIREMENT_FULLSCREEN_PARAM
            ) {
                return;
            }
            params.set(key, value);
        });
    }

    applySearchParams(params, options.searchParams);
    params.delete(REQUIREMENT_ID_QUERY_PARAM);
    params.delete(REQUIREMENT_PREVIEW_ID_PARAM);
    params.delete(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM);
    params.delete(BUG_ID_QUERY_PARAM);
    params.delete(REQUIREMENT_FULLSCREEN_PARAM);

    const suffix = params.toString() ? `?${params.toString()}` : '';
    const encodedRequirementId = encodeURIComponent(requirementId);
    const encodedWorkItemId = encodeURIComponent(workItemId);
    if (options.routeBase === 'board') {
        return `/board/${encodedRequirementId}/work-items/${encodedWorkItemId}${suffix}`;
    }
    return `/project-space/requirements/${encodedRequirementId}/work-items/${encodedWorkItemId}${suffix}`;
}

export type RequirementDrawerShareParams = {
    previewRequirementId?: string | null;
    workItemId?: string | null;
};

/** 在现有列表 URL 上合并/清理抽屉深链参数（不改 pathname） */
export function mergeRequirementDrawerShareSearchParams(
    current: URLSearchParams,
    next: RequirementDrawerShareParams,
): URLSearchParams {
    const params = new URLSearchParams(current);
    const requirementId = next.previewRequirementId?.trim() || '';
    const previousRequirementId = readOpenedRequirementId(params);
    const workItemId = next.workItemId?.trim() || '';
    const previousWorkItemId = params.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM)?.trim() || '';
    // A selected conversation belongs to one task; never carry it into another.
    if (previousRequirementId !== requirementId || previousWorkItemId !== workItemId) {
        params.delete('execution_conversation');
    }

    params.delete(REQUIREMENT_PREVIEW_ID_PARAM);
    params.delete('previewId');
    if (requirementId) {
        params.set(REQUIREMENT_ID_QUERY_PARAM, requirementId);
    } else {
        params.delete(REQUIREMENT_ID_QUERY_PARAM);
    }

    if (!requirementId || previousRequirementId !== requirementId) {
        params.delete(BUG_ID_QUERY_PARAM);
        params.delete('previewBugId');
    }

    if (!requirementId) {
        params.delete(REQUIREMENT_FULLSCREEN_PARAM);
        params.delete('cardId');
    }

    if (requirementId && workItemId) {
        params.set(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM, workItemId);
    } else {
        params.delete(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM);
    }

    return params;
}

export function readRequirementDrawerShareParams(searchParams: URLSearchParams): {
    previewRequirementId: string | null;
    workItemId: string | null;
} {
    const previewRequirementId = readOpenedRequirementId(searchParams);
    const workItemId = previewRequirementId
        ? (searchParams.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM)?.trim() || null)
        : null;
    return { previewRequirementId, workItemId };
}

export type ResolveRequirementDetailPreviewActionOptions = {
    requirementId: string;
    navigate: (path: string) => void;
    openDrawer: () => void;
    buildFullPagePath?: (requirementId: string) => string;
    viewportWidth?: number;
};

export function resolveRequirementDetailPreviewAction({
    requirementId,
    navigate,
    openDrawer,
    buildFullPagePath,
    viewportWidth,
}: ResolveRequirementDetailPreviewActionOptions): 'drawer' | 'navigate' {
    if (shouldOpenRequirementDetailDrawer(viewportWidth)) {
        openDrawer();
        return 'drawer';
    }

    const fullPath = buildFullPagePath
        ? buildFullPagePath(requirementId)
        : buildRequirementDetailFullPagePath(requirementId, { preserveCurrentSearch: true });

    const sourcePath = typeof window !== 'undefined'
        ? `${window.location.pathname}${window.location.search}`
        : '';
    navigate(attachRequirementReturnTo(fullPath, sourcePath));
    return 'navigate';
}

/**
 * T40 深链兜底：URL 上的 spaceId 缺失或与需求所属空间不一致时，解析应自愈成的空间。
 * 返回 null 表示不需要改写 URL；冲突时仅当需求所属空间在用户可见空间列表内才纠正，
 * 避免与 ProjectSpaceLayout 的 spaceId 同步逻辑来回改写。
 */
export function resolveCanonicalRequirementSpaceId(
    requirementSpaceId: string | null | undefined,
    urlSpaceId: string | null | undefined,
    allowedSpaceIds: ReadonlySet<string>,
): string | null {
    const requirementSpace = (requirementSpaceId ?? '').trim();
    if (!requirementSpace) return null;
    const current = (urlSpaceId ?? '').trim();
    if (current === requirementSpace) return null;
    if (!current) return requirementSpace;
    return allowedSpaceIds.has(requirementSpace) ? requirementSpace : null;
}
