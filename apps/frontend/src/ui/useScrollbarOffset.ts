import { useLayoutEffect, useRef, useState, type CSSProperties } from 'react';

/**
 * 内容滚动区的滚动条挪到页面右侧留白里：测量滚动条实际占宽（悬浮滚动条为 0），
 * 用负右外边距抵消，使内容右端与标题行按钮右端对齐。返回 ref 与需要合并到滚动容器上的 style。
 */
export function useScrollbarOffset<T extends HTMLElement>() {
    const ref = useRef<T>(null);
    const [width, setWidth] = useState(0);
    useLayoutEffect(() => {
        const element = ref.current;
        if (!element) return undefined;
        const measure = () => setWidth(Math.max(0, element.offsetWidth - element.clientWidth));
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        if (element.firstElementChild) observer.observe(element.firstElementChild);
        return () => observer.disconnect();
    }, []);
    const style: CSSProperties = width > 0 ? { marginInlineEnd: -width } : {};
    return { ref, style };
}
