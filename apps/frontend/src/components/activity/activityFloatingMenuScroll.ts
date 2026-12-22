const WHEEL_LINE_HEIGHT = 16;
const DOM_DELTA_LINE = 1;
const DOM_DELTA_PAGE = 2;

function normalizeWheelDelta(delta: number, deltaMode: number, clientHeight: number) {
    if (deltaMode === DOM_DELTA_LINE) return delta * WHEEL_LINE_HEIGHT;
    if (deltaMode === DOM_DELTA_PAGE) return delta * clientHeight;
    return delta;
}

/**
 * Keep wheel scrolling inside body-portalled Domternal menus. In detail panes,
 * the page-level scroll container otherwise consumes the wheel gesture first.
 */
export function bindActivityFloatingMenuScroll(container: HTMLElement) {
    const onWheel = (event: WheelEvent) => {
        if (event.defaultPrevented || Math.abs(event.deltaX) > Math.abs(event.deltaY)) return;

        const delta = normalizeWheelDelta(event.deltaY, event.deltaMode, container.clientHeight);
        const maxScrollTop = container.scrollHeight - container.clientHeight;
        if (delta === 0 || maxScrollTop <= 0) return;

        const nextScrollTop = Math.min(maxScrollTop, Math.max(0, container.scrollTop + delta));
        if (nextScrollTop === container.scrollTop) return;

        container.scrollTop = nextScrollTop;
        event.preventDefault();
        event.stopPropagation();
    };

    container.addEventListener('wheel', onWheel, { passive: false });
    return () => container.removeEventListener('wheel', onWheel);
}
