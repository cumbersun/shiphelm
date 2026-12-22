import { useCallback, useRef, type MouseEvent as ReactMouseEvent } from 'react';

/**
 * 页面里「点击空白关闭详情」的统一判据。
 *
 * 详情抽屉自身是 `closeOnClickOutside={false}` + 无遮罩（要让用户边看抽屉边操作背景），
 * 所以关闭动作由页面容器的 onClick 承担，判据两层：Portal 归属 + 交互元素白名单。
 * 需求管理、BUG 管理和资源日历看板共用这一份——清单每加一种控件都要同步，多份必然漂移。
 */
const INTERACTIVE_SELECTOR = [
    '.ant-table-row',
    '.ant-table-thead',
    'button',
    'a',
    'input',
    'textarea',
    'select',
    'label',
    '[contenteditable="true"]',
    '[role="button"]',
    '[role="link"]',
    '[role="checkbox"]',
    '[role="radio"]',
    '[role="switch"]',
    '[role="combobox"]',
    '[role="option"]',
    '[role="menuitem"]',
    '[role="tab"]',
    // 资源日历排期条的 hover 浮层：fixed 定位但挂在页面容器内，不排掉会被当成空白
    '.resource-calendar-demand-hover-floating',
    // BUG 列表数据行：点行继续切换详情，不算「点空白」
    '.bug-list-data-row',
].join(',');

export function isBlankAreaClick(event: ReactMouseEvent<HTMLElement>): boolean {
    const target = event.target;
    if (!(target instanceof Element)) return false;

    // 抽屉及其下拉框、弹窗通过 Portal 渲染。React 合成事件仍会冒泡到页面容器，
    // 但真实 DOM 不在容器内；先按归属排掉，否则点详情里的任何控件都会误关。
    if (!event.currentTarget.contains(target)) return false;

    // 行和交互控件继续执行原操作，只有非交互空白区域用于关闭详情。
    if (target.closest(INTERACTIVE_SELECTOR)) return false;

    return true;
}

/** 超过这个位移就当拖拽，不当点击 */
const BLANK_CLICK_DRAG_TOLERANCE = 4;

/**
 * 防误关守卫。看板到处是可拖动的空白（横向拖看板、拖动选中文字），
 * 这些操作最终都会派发一个 click，直接按 click 关抽屉会大量误触。
 *
 * 用法：把 onMouseDown 挂到同一个容器上，在 onClick 里先问 shouldClose。
 */
export function useBlankAreaClickGuard() {
    const originRef = useRef<{ x: number; y: number } | null>(null);

    const onMouseDown = useCallback((event: ReactMouseEvent<HTMLElement>) => {
        originRef.current = { x: event.clientX, y: event.clientY };
    }, []);

    const shouldClose = useCallback((event: ReactMouseEvent<HTMLElement>) => {
        const origin = originRef.current;
        originRef.current = null;
        // 鼠标按下后移动过：拖看板、拖滚动条、拖选文字，都不是「点空白」
        if (origin
            && (Math.abs(event.clientX - origin.x) > BLANK_CLICK_DRAG_TOLERANCE
                || Math.abs(event.clientY - origin.y) > BLANK_CLICK_DRAG_TOLERANCE)) {
            return false;
        }
        // 刚选中了文字，说明用户在读内容而不是想关掉详情
        if (typeof window !== 'undefined' && window.getSelection()?.toString().trim()) return false;
        return isBlankAreaClick(event);
    }, []);

    return { onMouseDown, shouldClose };
}
