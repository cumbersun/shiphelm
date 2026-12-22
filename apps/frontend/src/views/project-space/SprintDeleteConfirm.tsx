import { Button } from '@gate/gate-ui';
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';

const PANEL_WIDTH = 260;
const PANEL_GAP = 8;
const PANEL_MARGIN = 8;
const PANEL_Z_INDEX = 1000;

export function SprintDeleteConfirm({
    title,
    description,
    confirmText = '删除',
    cancelText = '取消',
    onConfirm,
    children,
}: {
    title: string;
    description: string;
    confirmText?: string;
    cancelText?: string;
    onConfirm: () => void;
    children: ReactNode;
}) {
    const anchorRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [position, setPosition] = useState({ top: 0, left: 0 });

    useLayoutEffect(() => {
        if (!open) return;
        const place = () => {
            const anchor = anchorRef.current?.getBoundingClientRect();
            const panel = panelRef.current;
            if (!anchor || !panel) return;
            const height = panel.offsetHeight;
            const width = panel.offsetWidth;
            let top = anchor.top - height - PANEL_GAP;
            if (top < PANEL_MARGIN) top = Math.min(anchor.bottom + PANEL_GAP, window.innerHeight - height - PANEL_MARGIN);
            let left = anchor.right - width;
            left = Math.min(Math.max(left, PANEL_MARGIN), window.innerWidth - width - PANEL_MARGIN);
            setPosition((current) => (current.top === top && current.left === left ? current : { top, left }));
        };
        place();
        window.addEventListener('resize', place);
        window.addEventListener('scroll', place, true);
        return () => {
            window.removeEventListener('resize', place);
            window.removeEventListener('scroll', place, true);
        };
    }, [open]);

    useEffect(() => {
        if (!open) return;
        const onPointerDown = (event: PointerEvent) => {
            const target = event.target as Node | null;
            if (!target) return;
            if (anchorRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            setOpen(false);
        };
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') setOpen(false);
        };
        document.addEventListener('pointerdown', onPointerDown);
        document.addEventListener('keydown', onKeyDown);
        return () => {
            document.removeEventListener('pointerdown', onPointerDown);
            document.removeEventListener('keydown', onKeyDown);
        };
    }, [open]);

    return (
        <>
            <span
                ref={anchorRef}
                className="inline-flex"
                onClick={(event) => {
                    event.stopPropagation();
                    setOpen((value) => !value);
                }}
            >
                {children}
            </span>
            {open ? createPortal(
                <div
                    ref={panelRef}
                    role="dialog"
                    aria-label={title}
                    className="rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-3 shadow-[0_8px_24px_var(--app-shadow-pop)]"
                    style={{ position: 'fixed', top: position.top, left: position.left, width: PANEL_WIDTH, zIndex: PANEL_Z_INDEX }}
                >
                    <p className="m-0 text-[14px] font-medium leading-5 text-[var(--app-text)]">{title}</p>
                    <p className="m-0 mt-1 text-[12px] leading-5 text-[var(--app-text-muted)]">{description}</p>
                    <div className="mt-3 flex justify-end gap-2">
                        <Button type="secondary" size="xs" onClick={() => setOpen(false)}>{cancelText}</Button>
                        <Button
                            type="red"
                            size="xs"
                            onClick={() => {
                                setOpen(false);
                                onConfirm();
                            }}
                        >
                            {confirmText}
                        </Button>
                    </div>
                </div>,
                document.body,
            ) : null}
        </>
    );
}
