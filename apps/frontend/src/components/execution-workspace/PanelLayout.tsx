import '@/ui/drawerResize.css';
import './panelLayout.css';
import { forwardRef, useLayoutEffect, useRef, useState, type HTMLAttributes, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { IconLayoutSidebarLeftCollapse, IconLayoutSidebarLeftExpand, IconLayoutSidebarRightCollapse, IconLayoutSidebarRightExpand } from '@/ui/icons';

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(value, max));
export interface PanelLayoutOptions {
    compactAt?: number;
    leftDefault?: number;
    leftMin?: number;
    rightMin?: number;
    rightRatio?: number;
}

/** Shared width budget: hidden panels never reserve space; preferences survive hiding. */
export function panelWidths(available: number, leftOpen: boolean, rightOpen: boolean, leftPreference?: number, rightPreference?: number, options: PanelLayoutOptions = {}) {
    const compact = available <= (options.compactAt ?? 700);
    const chatMin = Math.min(320, available * 0.45);
    const leftMin = Math.min(options.leftMin ?? 170, available - chatMin);
    const reserve = rightOpen && !compact ? Math.min(options.rightMin ?? 280, Math.max(0, available - chatMin - leftMin)) : 0;
    const left = clamp(leftPreference ?? options.leftDefault ?? (available <= 900 ? 170 : 205), leftMin, Math.max(leftMin, Math.min(360, available - chatMin - reserve)));
    const rightMax = Math.max(0, available - (leftOpen ? left : 0) - chatMin);
    const rightMin = Math.min(options.rightMin ?? 280, rightMax);
    const right = clamp(rightPreference ?? available * (options.rightRatio ?? 0.4), rightMin, rightMax);
    const leftMax = Math.max(leftMin, Math.min(360, available - chatMin - (rightOpen && !compact ? right : 0)));
    return { compact, left, leftMin, leftMax, right, rightMin, rightMax };
}

export function usePanelLayout(leftOpen: boolean, rightOpen: boolean, options?: PanelLayoutOptions) {
    const ref = useRef<HTMLElement>(null);
    const [available, setAvailable] = useState(window.innerWidth);
    const [leftPreference, setLeft] = useState<number>();
    const [rightPreference, setRight] = useState<number>();
    useLayoutEffect(() => {
        const node = ref.current;
        if (!node) return;
        const measure = () => { const width = node.getBoundingClientRect().width; if (width > 0) setAvailable(width); };
        measure();
        const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(measure);
        observer?.observe(node); window.addEventListener('resize', measure);
        return () => { observer?.disconnect(); window.removeEventListener('resize', measure); };
    }, []);
    return { ref, available, leftPreference, rightPreference, ...panelWidths(available, leftOpen, rightOpen, leftPreference, rightPreference, options), setLeft, setRight };
}

/** Conversation layouts reserve readable chat space before allocating sidebars. */
export function conversationPanelWidths(available: number, leftOpen: boolean, rightOpen: boolean, leftPreference?: number, rightPreference?: number, options: PanelLayoutOptions = {}) {
    const chatMin = Math.min(420, available);
    const leftMin = options.leftMin ?? 170;
    const rightMin = options.rightMin ?? 300;
    const compact = available < chatMin + rightMin;
    const leftVisible = leftOpen && available >= chatMin + leftMin + (rightOpen ? rightMin : 0);
    const leftMax = Math.max(leftMin, Math.min(360, available - chatMin - (rightOpen && !compact ? rightMin : 0)));
    const left = clamp(leftPreference ?? options.leftDefault ?? 205, leftMin, leftMax);
    const rightMax = Math.max(rightMin, available - chatMin - (leftVisible ? left : 0));
    const right = clamp(rightPreference ?? available * (options.rightRatio ?? 0.4), rightMin, rightMax);
    return { compact, leftVisible, left, leftMin, leftMax: Math.max(leftMin, Math.min(360, available - chatMin - (rightOpen && !compact ? right : 0))), right, rightMin, rightMax };
}

/** Keep user width preferences separate from automatic responsive visibility. */
export function useConversationPanelLayout(initialLeft: boolean, initialRight: boolean, options: PanelLayoutOptions = {}) {
    const measured = usePanelLayout(false, false, options);
    const [leftRequested, setLeftRequested] = useState(initialLeft);
    const [rightRequested, setRightRequested] = useState(initialRight);
    const [bottomRequest, setBottomRequest] = useState<'left' | 'right' | null>(null);
    const widths = conversationPanelWidths(measured.available, leftRequested, rightRequested, measured.leftPreference, measured.rightPreference, options);
    const rightOpen = rightRequested && (!widths.compact || bottomRequest === 'right');
    const effective = conversationPanelWidths(measured.available, leftRequested, rightOpen, measured.leftPreference, measured.rightPreference, options);
    const leftBottom = leftRequested && bottomRequest === 'left' && measured.available < 420 + effective.leftMin;
    const leftOpen = effective.leftVisible || leftBottom;
    const bottom: 'left' | 'right' | undefined = leftBottom ? 'left' : rightOpen && widths.compact ? 'right' : undefined;
    // Shrinking never opens a bottom panel by itself; widening restores requested sidebars.
    useLayoutEffect(() => { setBottomRequest(null); }, [widths.compact]);
    const setRightOpen = (open: boolean) => {
        setRightRequested(open);
        setBottomRequest(open && widths.compact ? 'right' : null);
    };
    const setLeftOpen = (open: boolean) => {
        setLeftRequested(open);
        if (open && !effective.leftVisible) {
            setRightRequested(false);
            setBottomRequest('left');
        } else if (!open) setBottomRequest(null);
    };
    return { ...effective, ref: measured.ref, leftOpen, rightOpen, bottom, setLeftOpen, setRightOpen, setLeft: measured.setLeft, setRight: measured.setRight };
}

export const PanelFrame = forwardRef<HTMLElement, HTMLAttributes<HTMLElement> & { compact: boolean; bottom?: 'left' | 'right' }>(function PanelFrame({ compact, bottom, className = '', ...props }, ref) {
    return <section {...props} ref={ref} className={`workspace-panel-frame ${className}`} data-compact={compact || undefined} data-bottom={bottom} />;
});

export type PanelToggle = { label: string; open: boolean; onToggle: () => void; buttonRef?: RefObject<HTMLButtonElement> };
export function PanelToggleButton({ side, label, open, onToggle, buttonRef }: PanelToggle & { side: 'left' | 'right' }) {
    const Icon = side === 'left' ? (open ? IconLayoutSidebarLeftCollapse : IconLayoutSidebarLeftExpand) : (open ? IconLayoutSidebarRightCollapse : IconLayoutSidebarRightExpand);
    const caption = `${open ? '折叠' : '展开'}${label}`;
    return <button ref={buttonRef} type="button" className={`workspace-panel-toggle cli-${side}-toggle`} title={caption}
        aria-label={caption} aria-expanded={open} onClick={onToggle}><Icon size={14} stroke={2} aria-hidden /></button>;
}


/** One compact group, mounted in the owning drawer header. */
export function PanelLayoutControls({ left, right, target }: { left: PanelToggle; right?: PanelToggle; target?: HTMLElement | null }) {
    const controls = <div className="workspace-panel-controls" role="group" aria-label="面板布局" data-inline={!target || undefined}>
        <PanelToggleButton side="left" {...left} />
        {right && <PanelToggleButton side="right" {...right} />}
    </div>;
    return target ? createPortal(controls, target) : controls;
}

export function PanelResizeHandle({ label, width, min, max, edge, onChange }: { label: string; width: number; min: number; max: number; edge: 'start' | 'end'; onChange: (width: number | undefined) => void }) {
    const [resizing, setResizing] = useState(false);
    const drag = useRef<{ x: number; width: number; sign: number }>();
    const sign = (node: HTMLElement) => (edge === 'end' ? 1 : -1) * (getComputedStyle(node).direction === 'rtl' ? -1 : 1);
    return <div className={`drawer-resize-handle cli-panel-resize cli-panel-resize-${edge}`} data-resizing={resizing || undefined} role="separator" tabIndex={0} aria-label={label} aria-orientation="vertical" aria-valuemin={Math.round(min)} aria-valuemax={Math.round(max)} aria-valuenow={Math.round(width)}
        onPointerDown={(event) => { if (event.button !== 0) return; event.preventDefault(); event.currentTarget.focus(); setResizing(true); drag.current = { x: event.clientX, width, sign: sign(event.currentTarget) }; event.currentTarget.setPointerCapture(event.pointerId); }}
        onPointerMove={(event) => { if (drag.current) onChange(clamp(drag.current.width + (event.clientX - drag.current.x) * drag.current.sign, min, max)); }}
        onPointerUp={(event) => { drag.current = undefined; setResizing(false); if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId); }}
        onPointerCancel={() => { drag.current = undefined; setResizing(false); }} onLostPointerCapture={() => { drag.current = undefined; setResizing(false); }}
        onDoubleClick={() => onChange(undefined)} onKeyDown={(event) => {
            if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') { event.preventDefault(); event.stopPropagation(); onChange(clamp(width + (event.key === 'ArrowRight' ? 16 : -16) * sign(event.currentTarget), min, max)); }
            if (event.key === 'Home' || event.key === 'Enter') { event.preventDefault(); onChange(undefined); }
            if (event.key === 'End') { event.preventDefault(); onChange(max); }
        }} />;
}
