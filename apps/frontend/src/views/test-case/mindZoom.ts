/**
 * 脑图工具栏 / 键盘的单步缩放：放大乘 MIND_ZOOM_STEP，缩小除以它，一加一减严格回到原比例。
 * 此前缩小用的是 0.67 而不是 1.5 的倒数，放大再缩小会从 100% 漂到 101%，再来一轮 102%。
 */
export const MIND_ZOOM_STEP = 1.5;
/** 画布比例范围（与页面 mindZoomAt 的夹取一致） */
export const MIND_ZOOM_MIN = 0.1;
export const MIND_ZOOM_MAX = 5;

/** 按方向算下一档比例：+1 放大、-1 缩小，夹在 [MIND_ZOOM_MIN, MIND_ZOOM_MAX]。 */
export function mindZoomStepScale(scale: number, direction: 1 | -1): number {
    const next = direction > 0 ? scale * MIND_ZOOM_STEP : scale / MIND_ZOOM_STEP;
    return Math.max(MIND_ZOOM_MIN, Math.min(MIND_ZOOM_MAX, next));
}
