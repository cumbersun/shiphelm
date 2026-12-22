import { useCallback, useId, useLayoutEffect, useRef, useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { IconLayoutSidebarRight } from './icons';

/** Wide panels and narrow overlays remember their visibility independently. */
export function useDetailPropertiesPanel() {
    const id = useId();
    const surface = useRef<HTMLDivElement>(null);
    const trigger = useRef<HTMLButtonElement>(null);
    const [narrow, setNarrow] = useState(true);
    const [wideOpen, setWideOpen] = useState(true);
    const [overlayOpen, setOverlayOpen] = useState(false);
    const open = narrow ? overlayOpen : wideOpen;
    useLayoutEffect(() => {
        const element = surface.current;
        if (!element) return;
        const measure = () => {
            const width = element.getBoundingClientRect().width;
            if (width > 0) setNarrow(width <= 760);
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        return () => observer.disconnect();
    }, []);
    useLayoutEffect(() => {
        if (!open && document.getElementById(id)?.contains(document.activeElement)) trigger.current?.focus({ preventScroll: true });
    }, [id, open]);
    const toggle = useCallback(() => {
        if (narrow) setOverlayOpen(value => !value);
        else setWideOpen(value => !value);
    }, [narrow]);
    const reveal = useCallback(() => {
        if (narrow) setOverlayOpen(true);
        else setWideOpen(true);
    }, [narrow]);
    const close = useCallback(() => {
        if (narrow) setOverlayOpen(false);
        else setWideOpen(false);
        trigger.current?.focus({ preventScroll: true });
    }, [narrow]);
    return { id, surface, trigger, open, narrow, toggle, reveal, close };
}

export function DetailPropertiesToggle({ panel, className = '' }: {
    panel: Pick<ReturnType<typeof useDetailPropertiesPanel>, 'id' | 'open' | 'trigger' | 'toggle'>;
    className?: string;
}) {
    const label = panel.open ? '隐藏属性' : '显示属性';
    return <Tooltip label={label} position="bottom">
        <button ref={panel.trigger} type="button" className={`detail-header-actions-button detail-header-actions-close ${className}`}
            aria-label={label} aria-controls={panel.id} aria-expanded={panel.open} onClick={panel.toggle}>
            <IconLayoutSidebarRight size={14} stroke={2} aria-hidden />
        </button>
    </Tooltip>;
}
