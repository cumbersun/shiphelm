export function isElementInViewport(element: Element | null) {
    if (!element || typeof element.getBoundingClientRect !== 'function') return false;
    const rect = element.getBoundingClientRect();
    if (rect.width <= 0 && rect.height <= 0) return false;

    const viewportHeight = window.innerHeight || document.documentElement.clientHeight;
    const viewportWidth = window.innerWidth || document.documentElement.clientWidth;
    return rect.bottom > 0 && rect.right > 0 && rect.top < viewportHeight && rect.left < viewportWidth;
}

function isVerticalScrollContainer(element: HTMLElement) {
    const { overflowY } = window.getComputedStyle(element);
    return overflowY === 'auto' || overflowY === 'scroll' || overflowY === 'overlay';
}

/** 向上收集全部可纵向滚动的祖先（由内到外）。 */
export function findScrollableAncestors(element: Element | null): HTMLElement[] {
    const ancestors: HTMLElement[] = [];
    let current = element?.parentElement ?? null;
    while (current) {
        if (isVerticalScrollContainer(current)) {
            ancestors.push(current);
        }
        current = current.parentElement;
    }
    return ancestors;
}

export function scrollElementIntoContainer(
    element: Element | null,
    options: { block?: 'start' | 'center' | 'end'; behavior?: ScrollBehavior; inset?: number } = {},
): boolean {
    if (!element || typeof element.getBoundingClientRect !== 'function') return false;

    const block = options.block ?? 'end';
    const behavior = options.behavior ?? 'auto';
    const inset = options.inset ?? 16;

    if (typeof element.scrollIntoView === 'function') {
        element.scrollIntoView({ block, behavior, inline: 'nearest' });
    }

    for (const container of findScrollableAncestors(element)) {
        const elementRect = element.getBoundingClientRect();
        const containerRect = container.getBoundingClientRect();
        let delta = 0;

        if (block === 'end') {
            if (elementRect.bottom > containerRect.bottom - inset) {
                delta = elementRect.bottom - containerRect.bottom + inset;
            }
        } else if (block === 'center') {
            delta = elementRect.top - containerRect.top - (containerRect.height - elementRect.height) / 2;
        } else if (elementRect.top < containerRect.top + inset) {
            delta = elementRect.top - containerRect.top - inset;
        }

        if (delta === 0) continue;

        const maxScroll = Math.max(container.scrollHeight - container.clientHeight, 0);
        const nextScrollTop = Math.max(0, Math.min(container.scrollTop + delta, maxScroll));
        if (behavior === 'smooth') {
            container.scrollTo({ top: nextScrollTop, behavior: 'smooth' });
        } else {
            container.scrollTop = nextScrollTop;
        }
    }

    return true;
}
