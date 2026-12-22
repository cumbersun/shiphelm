export const QUICK_FILTER_STRIP_CLASS_NAME =
    'flex min-h-8 min-w-0 flex-1 flex-nowrap items-center gap-2 overflow-x-auto overflow-y-hidden overscroll-x-contain [scrollbar-width:none] [-ms-overflow-style:none] [&::-webkit-scrollbar]:hidden';

export const QUICK_FILTER_ACCENT_COLOR = '#0C6AFF';

const WHEEL_LINE_SIZE_PX = 16;
const DOM_DELTA_LINE = 1;
const DOM_DELTA_PAGE = 2;

export type QuickFilterStripWheelEvent = {
    currentTarget: HTMLDivElement;
    deltaX: number;
    deltaY: number;
    deltaMode: number;
    preventDefault: () => void;
};

export function normalizeQuickFilterStripWheelDelta(
    delta: number,
    deltaMode: number,
    clientSize: number,
) {
    if (deltaMode === DOM_DELTA_LINE) return delta * WHEEL_LINE_SIZE_PX;
    if (deltaMode === DOM_DELTA_PAGE) return delta * clientSize;
    return delta;
}

export function handleQuickFilterStripWheel(event: QuickFilterStripWheelEvent) {
    const strip = event.currentTarget;
    const { deltaX, deltaY } = event;

    if (Math.abs(deltaX) > Math.abs(deltaY)) return;

    const scrollDelta = normalizeQuickFilterStripWheelDelta(
        deltaY,
        event.deltaMode,
        strip.clientHeight,
    );
    const maxScrollLeft = strip.scrollWidth - strip.clientWidth;
    if (maxScrollLeft <= 0 || scrollDelta === 0) return;

    const nextScrollLeft = Math.min(maxScrollLeft, Math.max(0, strip.scrollLeft + scrollDelta));
    if (nextScrollLeft === strip.scrollLeft) return;

    strip.scrollLeft = nextScrollLeft;
    event.preventDefault();
}

export function bindQuickFilterStripWheel(strip: HTMLDivElement) {
    const onWheel = (event: WheelEvent) => {
        if (event.currentTarget !== strip) return;
        handleQuickFilterStripWheel({
            currentTarget: strip,
            deltaX: event.deltaX,
            deltaY: event.deltaY,
            deltaMode: event.deltaMode,
            preventDefault: () => event.preventDefault(),
        });
    };
    strip.addEventListener('wheel', onWheel, { passive: false });
    return () => strip.removeEventListener('wheel', onWheel);
}
