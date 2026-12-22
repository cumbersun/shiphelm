import { useEffect } from 'react';

const overlayScrollbarSize = 6;

function isOverScrollbar(el: HTMLElement, x: number, y: number) {
    const { clientWidth, clientHeight, clientLeft, clientTop } = el;
    const overflowsX = el.scrollWidth > clientWidth;
    const overflowsY = el.scrollHeight > clientHeight;
    if (!overflowsX && !overflowsY) return false;

    const style = getComputedStyle(el);
    if (style.scrollbarWidth === 'none') return false;

    const isViewport = el === document.scrollingElement;
    const showsScrollbar = (overflow: string, overflowing: boolean) => (
        overflow === 'scroll' || (overflowing && (overflow === 'auto' || (isViewport && overflow === 'visible')))
    );
    const vertical = showsScrollbar(style.overflowY, overflowsY);
    const horizontal = showsScrollbar(style.overflowX, overflowsX);
    if (!vertical && !horizontal) return false;

    const bounds = el.getBoundingClientRect();
    const width = isViewport ? window.innerWidth : el.offsetWidth;
    const height = isViewport ? window.innerHeight : el.offsetHeight;
    const localX = isViewport ? x : (x - bounds.left) * width / bounds.width;
    const localY = isViewport ? y : (y - bounds.top) * height / bounds.height;
    const left = parseFloat(style.borderLeftWidth);
    const right = width - parseFloat(style.borderRightWidth);
    const bottom = height - parseFloat(style.borderBottomWidth);
    const clientRight = clientLeft + clientWidth;
    const clientBottom = clientTop + clientHeight;
    const verticalEdge = style.direction === 'rtl'
        ? localX >= left && localX < (clientLeft > left ? clientLeft : left + overlayScrollbarSize)
        : localX < right && localX >= (clientRight < right ? clientRight : right - overlayScrollbarSize);
    const horizontalEdge = localY < bottom && localY >= (clientBottom < bottom ? clientBottom : bottom - overlayScrollbarSize);

    return (vertical && verticalEdge && localY >= clientTop && localY < clientBottom)
        || (horizontal && horizontalEdge && localX >= clientLeft && localX < clientRight);
}

/**
 * 给滚动中的容器加上 `.is-scrolling`，停止滚动 800ms 后移除。
 * 鼠标停在滚动条占用的边缘时单独显示。挂载一次即可（在 App 根部）。
 */
export function ScrollbarManager() {
    useEffect(() => {
        const timers = new WeakMap<Element, ReturnType<typeof setTimeout>>();
        let hovered: HTMLElement | null = null;

        const setHovered = (next: HTMLElement | null) => {
            if (hovered === next) return;
            hovered?.classList.remove('is-scrollbar-hovered');
            hovered = next;
            hovered?.classList.add('is-scrollbar-hovered');
        };

        const onPointerMove = (event: PointerEvent) => {
            if (event.pointerType !== 'mouse') return;
            let el = event.target instanceof Element ? event.target : null;
            while (el) {
                if (el instanceof HTMLElement && isOverScrollbar(el, event.clientX, event.clientY)) {
                    setHovered(el);
                    return;
                }
                el = el.parentElement;
            }
            setHovered(null);
        };

        const clearHovered = () => setHovered(null);
        const onPointerOut = (event: PointerEvent) => {
            if (event.pointerType === 'mouse' && event.relatedTarget === null) clearHovered();
        };

        const onScroll = (e: Event) => {
            const t = e.target;
            if (t === document || t === document.documentElement) return;
            if (!(t instanceof Element)) return;
            const el = t;

            el.classList.add('is-scrolling');

            const prev = timers.get(el);
            if (prev) clearTimeout(prev);

            timers.set(
                el,
                setTimeout(() => {
                    el.classList.remove('is-scrolling');
                }, 800),
            );
        };

        // 捕获阶段监听，才能拿到内部任意滚动容器的 scroll 事件
        window.addEventListener('scroll', onScroll, { capture: true, passive: true });
        window.addEventListener('pointermove', onPointerMove, { capture: true, passive: true });
        window.addEventListener('pointerout', onPointerOut, { capture: true, passive: true });
        window.addEventListener('blur', clearHovered);
        return () => {
            window.removeEventListener('scroll', onScroll, { capture: true });
            window.removeEventListener('pointermove', onPointerMove, { capture: true });
            window.removeEventListener('pointerout', onPointerOut, { capture: true });
            window.removeEventListener('blur', clearHovered);
            clearHovered();
        };
    }, []);

    return null;
}
