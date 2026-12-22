import { BUG_ID_QUERY_PARAM } from '@/views/requirement-lifecycle/requirementDetailPreview';

/** 抽屉全屏态落在 URL 上，刷新或分享链接都能直接以全屏打开 */
export const BUG_DETAIL_FULLSCREEN_PARAM = 'bugFullscreen';
export const BUG_DETAIL_DRAWER_WIDTH = 'min(max(960px, 65vw), calc(100vw - 48px))';

function buildBugListReturnPath(searchParams: URLSearchParams) {
    const listParams = new URLSearchParams(searchParams);
    listParams.delete(BUG_DETAIL_FULLSCREEN_PARAM);
    listParams.delete('returnTo');
    const query = listParams.toString();
    return `/project-space/bugs${query ? `?${query}` : ''}`;
}

export function buildBugDetailFullPagePath(bugId: string, searchParams: URLSearchParams) {
    const params = new URLSearchParams(searchParams);
    params.delete(BUG_DETAIL_FULLSCREEN_PARAM);
    if (!params.get('returnTo')?.trim()) {
        params.set('returnTo', buildBugListReturnPath(params));
    }
    const query = params.toString();
    return `/project-space/bugs/${encodeURIComponent(bugId)}/detail${query ? `?${query}` : ''}`;
}


export function readBugDetailFullscreen(searchParams: URLSearchParams) {
    return searchParams.get(BUG_DETAIL_FULLSCREEN_PARAM) === '1';
}

export function mergeBugDetailFullscreenParams(searchParams: URLSearchParams, fullscreen: boolean) {
    const next = new URLSearchParams(searchParams);
    if (fullscreen) {
        next.set(BUG_DETAIL_FULLSCREEN_PARAM, '1');
    } else {
        next.delete(BUG_DETAIL_FULLSCREEN_PARAM);
    }
    return next;
}

/**
 * 关闭 BUG 抽屉时要清的全部参数。必须连同 bugId 一起清：这次写入发生在消费方清 bugId
 * 的下一批次，拿到的仍是含 bugId 的旧快照，只删 bugFullscreen 会把 bugId 写回去，
 * 表现为「全屏点 X 后抽屉退回半屏而不是关闭」。
 */
export function mergeBugDrawerCloseSearchParams(searchParams: URLSearchParams): URLSearchParams {
    const next = mergeBugDetailFullscreenParams(searchParams, false);
    next.delete(BUG_ID_QUERY_PARAM);
    next.delete('previewBugId');
    return next;
}
