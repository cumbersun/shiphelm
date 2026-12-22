import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';
import type { BoardCard } from '@/api/workbenchApi';
import { canSchedule, dragDates, shiftDay, type Dates, type DragAction } from './workbenchViewModel';

function hitDay(x: number, y: number) {
    const row = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-wbv-week]');
    return row ? dayAt(row, x) : '';
}

function dayAt(row: HTMLElement, x: number) {
    const rect = row.getBoundingClientRect();
    const column = Math.max(0, Math.min(6, Math.floor((x - rect.left) / (rect.width / 7))));
    const day = shiftDay(row.dataset.wbvWeek!, column);
    return row.dataset.rangeStart && day < row.dataset.rangeStart || row.dataset.rangeEnd && day > row.dataset.rangeEnd ? '' : day;
}

interface Gesture {
    pointer: number; card: BoardCard; action: DragAction; origin: string;
    x: number; y: number; active: boolean;
}
export interface DragPreview { action: DragAction; edgeInset: number; card: BoardCard; x: number; y: number; day: string; dates?: Dates }

export function useWorkbenchCalendarDrag({ busy, onTray, onSave }: {
    busy: boolean; onTray: (open: boolean) => void; onSave: (card: BoardCard, dates: Dates) => void;
}) {
    const [preview, setPreview] = useState<DragPreview | null>(null);
    const gesture = useRef<Gesture | null>(null);
    const skipClickUntil = useRef(0);
    const callbacks = useRef({ onTray, onSave, busy });
    callbacks.current = { onTray, onSave, busy };

    useEffect(() => {
        function cancel() {
            if (gesture.current?.active) {
                skipClickUntil.current = performance.now() + 300;
                if (gesture.current.action === 'schedule') callbacks.current.onTray(true);
            }
            gesture.current = null;
            setPreview(null);
        }
        function move(event: PointerEvent) {
            const g = gesture.current;
            if (!g || event.pointerId !== g.pointer) return;
            if (!g.active) {
                if (Math.hypot(event.clientX - g.x, event.clientY - g.y) < 6) return;
                g.active = true;
                if (g.action === 'schedule') callbacks.current.onTray(false);
            }
            event.preventDefault();
            const row = document.elementFromPoint(event.clientX, event.clientY)?.closest<HTMLElement>('[data-wbv-week]');
            const day = row ? dayAt(row, event.clientX) : '';
            const rect = row?.getBoundingClientRect();
            const cellWidth = (rect?.width ?? 0) / 7;
            const withinCell = rect ? (event.clientX - rect.left) % cellWidth : 0;
            const dates = day ? dragDates(g.card, g.action, g.origin, day) : undefined;
            const minimumWidth = dates && dates.start === dates.end ? 48 : 0;
            const edgeInset = Math.max(0, Math.min(cellWidth - minimumWidth, g.action === 'start' ? withinCell : cellWidth - withinCell));
            setPreview({ action: g.action, edgeInset, card: g.card, x: event.clientX, y: event.clientY, day,
                dates });
        }
        function end(event: PointerEvent) {
            const g = gesture.current;
            if (!g || event.pointerId !== g.pointer) return;
            const day = g.active && hitDay(event.clientX, event.clientY);
            if (!day || callbacks.current.busy) { cancel(); return; }
            gesture.current = null;
            skipClickUntil.current = performance.now() + 300;
            setPreview(null);
            callbacks.current.onSave(g.card, dragDates(g.card, g.action, g.origin, day));
        }
        function key(event: KeyboardEvent) { if (event.key === 'Escape' && gesture.current) cancel(); }
        window.addEventListener('pointermove', move, { passive: false });
        window.addEventListener('pointerup', end);
        window.addEventListener('pointercancel', cancel);
        window.addEventListener('blur', cancel);
        window.addEventListener('keydown', key);
        return () => {
            window.removeEventListener('pointermove', move);
            window.removeEventListener('pointerup', end);
            window.removeEventListener('pointercancel', cancel);
            window.removeEventListener('blur', cancel);
            window.removeEventListener('keydown', key);
        };
    }, []);
    const begin = useCallback((event: ReactPointerEvent, card: BoardCard, action: DragAction) => {
        if (callbacks.current.busy || !canSchedule(card) || event.button !== 0 || !event.isPrimary) return;
        const row = event.currentTarget.closest<HTMLElement>('[data-wbv-week]');
        gesture.current = { pointer: event.pointerId, card, action, x: event.clientX, y: event.clientY,
            origin: row ? dayAt(row, event.clientX) : '', active: false };
    }, []);
    return { preview, begin, allowClick: () => performance.now() >= skipClickUntil.current };
}
