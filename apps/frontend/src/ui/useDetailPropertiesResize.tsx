import { useRef } from 'react';
import { useDrawerResize } from './useDrawerResize';

/** Shared geometry only; each detail keeps its own content, panel state and preference. */
export function useDetailPropertiesResize(storageKey: string, open: boolean, narrow: boolean) {
    const bodyRef = useRef<HTMLDivElement>(null);
    const propertiesRef = useRef<HTMLElement>(null);
    const resize = useDrawerResize('284px', {
        storageKey, minWidth: 284, maxWidth: 480,
        containerRef: bodyRef, targetRef: propertiesRef, viewportInset: 400, rightInset: 0,
        label: '调整属性面板宽度', disabled: narrow,
    }, open);
    return {
        bodyRef, propertiesRef, width: resize.width,
        handle: resize.handle ? <div style={{ position: 'absolute', insetBlock: 0, right: resize.width, width: 0, zIndex: 4 }}>{resize.handle}</div> : null,
    };
}
