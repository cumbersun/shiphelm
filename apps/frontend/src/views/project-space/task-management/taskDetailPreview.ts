export const TASK_ID_PARAM = 'independentTask';
export const TASK_FULLSCREEN_PARAM = 'taskFullscreen';

export function readTaskFullscreen(searchParams: URLSearchParams) {
    return searchParams.get(TASK_FULLSCREEN_PARAM) === '1';
}

export function mergeTaskFullscreenParams(searchParams: URLSearchParams, fullscreen: boolean) {
    const next = new URLSearchParams(searchParams);
    if (fullscreen) next.set(TASK_FULLSCREEN_PARAM, '1');
    else next.delete(TASK_FULLSCREEN_PARAM);
    return next;
}

/** 打开或切换任务详情；传空值时连同全屏标记一次清掉，避免旧快照把任务 id 写回去。 */
export function mergeTaskDrawerParams(searchParams: URLSearchParams, taskId?: string | null) {
    const next = new URLSearchParams(searchParams);
    if (taskId) {
        next.set(TASK_ID_PARAM, taskId);
    } else {
        next.delete(TASK_ID_PARAM);
        next.delete(TASK_FULLSCREEN_PARAM);
    }
    next.delete('comment');
    return next;
}
