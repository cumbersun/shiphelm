import './SidebarGlide.css';
import { useCallback, useLayoutEffect, useRef, useState, type HTMLAttributes } from 'react';

type SidebarGlideProps = HTMLAttributes<HTMLDivElement> & {
    as?: 'div' | 'nav';
    disabled?: boolean;
};
type Highlight = { x: number; y: number; width: number; height: number; radius: string; color: string; visible: boolean; travel: boolean };

/** A decorative hover surface. Row geometry and navigation remain owned by the menu. */
export function SidebarGlide({ as: Tag = 'div', disabled = false, children, className = '', ...props }: SidebarGlideProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const activeRow = useRef<HTMLElement | null>(null);
    const [highlight, setHighlight] = useState<Highlight | null>(null);
    const clear = useCallback(() => {
        activeRow.current?.removeAttribute('data-glide-target');
        activeRow.current = null;
        setHighlight((previous) => previous?.visible ? { ...previous, visible: false } : previous);
    }, []);

    const moveTo = (target: EventTarget | null) => {
        const container = containerRef.current;
        if (disabled || !container || !(target instanceof Element)) return;
        // Expanded rows focus their outer control; their painted surface is its child.
        const row = target.closest<HTMLElement>('[data-sidebar-glide-row]')
            ?? (target.matches('[role="button"], button') ? target.querySelector<HTMLElement>('[data-sidebar-glide-row]') : null);
        if (!row || row.closest('[data-sidebar-glide]') !== container || row.closest('[inert]')) return;
        if (row === activeRow.current) return;
        const bounds = row.getBoundingClientRect();
        if (!bounds.width || !bounds.height) return;
        const origin = container.getBoundingClientRect();
        const style = getComputedStyle(row);
        const travel = activeRow.current !== null;
        activeRow.current?.removeAttribute('data-glide-target');
        activeRow.current = row;
        row.setAttribute('data-glide-target', '');
        setHighlight({
            x: bounds.left - origin.left + container.scrollLeft,
            y: bounds.top - origin.top + container.scrollTop,
            width: bounds.width,
            height: bounds.height,
            radius: style.borderRadius,
            color: style.getPropertyValue('--sidebar-glide-color'),
            visible: true,
            travel,
        });
    };

    useLayoutEffect(() => {
        clear();
        const container = containerRef.current;
        // Scrolling or resizing invalidates the hovered row. Re-entering starts in place.
        window.addEventListener('scroll', clear, true);
        window.addEventListener('resize', clear);
        let width = container?.clientWidth;
        let height = container?.clientHeight;
        const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(() => {
            if (container?.clientWidth === width && container?.clientHeight === height) return;
            width = container?.clientWidth;
            height = container?.clientHeight;
            clear();
        });
        if (container) observer?.observe(container);
        return () => {
            observer?.disconnect();
            window.removeEventListener('scroll', clear, true);
            window.removeEventListener('resize', clear);
            activeRow.current?.removeAttribute('data-glide-target');
            activeRow.current = null;
        };
    }, [disabled, clear]);

    return (
        <Tag {...props} ref={containerRef} data-sidebar-glide className={`sidebar-glide ${className}`}
            onPointerOver={(event) => { if (event.pointerType !== 'touch') moveTo(event.target); }}
            onPointerMove={(event) => { if (!activeRow.current && event.pointerType !== 'touch') moveTo(event.target); }}
            onPointerLeave={clear}
            onPointerCancel={clear}
            onFocusCapture={(event) => moveTo(event.target)}
            onBlurCapture={(event) => { if (!event.currentTarget.contains(event.relatedTarget)) clear(); }}
        >
            <span aria-hidden="true" data-sidebar-glide-layer data-travel={highlight?.travel ?? false}
                className="sidebar-glide-highlight"
                style={{
                    transform: `translate(${highlight?.x ?? 0}px, ${highlight?.y ?? 0}px)`,
                    width: highlight?.width ?? 0,
                    height: highlight?.height ?? 0,
                    borderRadius: highlight?.radius,
                    background: highlight?.color,
                    opacity: highlight?.visible ? 1 : 0,
                }}
            />
            {children}
        </Tag>
    );
}
