import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Button } from '@gate/gate-ui';
import type { WORKBENCH_TOUR_STEPS } from '../constant';
import '../style.css';

type Box = { left: number; top: number; width: number; height: number; bottom: number };
export function TourOverlay({ step, definition, loading, saving, error, onPrevious, onNext }: {
    step: number; definition: typeof WORKBENCH_TOUR_STEPS[number]; loading: boolean; saving: boolean; error: string;
    onPrevious: () => void; onNext: () => void;
}) {
    const panel = useRef<HTMLElement>(null);
    const next = useRef<HTMLButtonElement>(null);
    const [box, setBox] = useState<Box | null>(null);
    const [position, setPosition] = useState({ left: 12, top: 12 });
    const [positionedTarget, setPositionedTarget] = useState<string | null>(null);
    useLayoutEffect(() => {
        const startedAt = performance.now();
        let positioned = false;
        let useCenteredFallback = false;
        function measure() {
            const targets = [...document.querySelectorAll(definition.target)].filter(el => el.getBoundingClientRect().width && el.getBoundingClientRect().height);
            // A lazy route may not have mounted its target yet. Keep the mask,
            // but do not flash a centered card before the anchored position.
            if (!positioned && !loading && targets.length === 0 && innerWidth >= 520 && performance.now() - startedAt < 1500) {
                setBox(null);
                setPositionedTarget(null);
                return;
            }
            // Once the missing-target fallback is shown, keep it stable for
            // this step even if a very slow route eventually finishes loading.
            if (!positioned && !loading && targets.length === 0 && innerWidth >= 520) useCenteredFallback = true;
            const rects = targets.map(el => el.getBoundingClientRect());
            const left = Math.min(...rects.map(r => r.left));
            const top = Math.min(...rects.map(r => r.top));
            const right = Math.max(...rects.map(r => r.right));
            const bottom = Math.max(...rects.map(r => r.bottom));
            const visible = !useCenteredFallback && rects.length > 0 && left >= 0 && top >= 0 && right <= innerWidth && bottom < innerHeight - 12 && innerWidth >= 520;
            const area = visible ? { left: Math.max(0, left - 4), top: Math.max(0, top - 4), width: right - left + 8, height: bottom - top + 8, bottom: bottom + 4 } : null;
            setBox(old => JSON.stringify(old) === JSON.stringify(area) ? old : area);
            const width = panel.current?.offsetWidth ?? 340;
            const height = panel.current?.offsetHeight ?? 200;
            const pos = { left: area ? Math.max(12, Math.min(area.left, innerWidth - width - 12)) : Math.max(12, (innerWidth - width) / 2),
                top: area ? Math.max(12, Math.min(area.bottom + 12, innerHeight - height - 12)) : Math.max(12, (innerHeight - height) / 2) };
            setPosition(old => old.left === pos.left && old.top === pos.top ? old : pos);
            positioned = true;
            setPositionedTarget(definition.target);
        }
        measure();
        // Track lazy routes and portal menus without observing our own overlay updates.
        const timer = window.setInterval(measure, 200);
        window.addEventListener('resize', measure);
        window.addEventListener('scroll', measure, true);
        return () => { clearInterval(timer); window.removeEventListener('resize', measure); window.removeEventListener('scroll', measure, true); };
    }, [definition.target, error, loading]);
    const positioned = positionedTarget === definition.target;
    useEffect(() => { if (positioned) next.current?.focus(); }, [step, loading, positioned]);
    useEffect(() => {
        const shell = document.querySelector<HTMLElement>('.app-layout-shell');
        const wasInert = shell?.inert;
        if (shell) shell.inert = true;
        const originalFocus = document.activeElement;
        function trap(event: KeyboardEvent) {
            if (event.key === 'Escape') { event.preventDefault(); event.stopImmediatePropagation(); }
            if (event.key !== 'Tab') return;
            const items = [...document.querySelectorAll<HTMLButtonElement>('.workbench-tour button:not(:disabled)')];
            if (!items.length) return;
            event.preventDefault(); event.stopImmediatePropagation();
            const index = items.indexOf(document.activeElement as HTMLButtonElement);
            items[(index + (event.shiftKey ? -1 : 1) + items.length) % items.length]?.focus();
        }
        function guardFocus(event: FocusEvent) {
            if (!(event.target instanceof Element) || !event.target.closest('.workbench-tour')) next.current?.focus();
        }
        document.addEventListener('keydown', trap, true);
        document.addEventListener('focusin', guardFocus, true);
        return () => {
            if (shell) shell.inert = wasInert ?? false;
            document.removeEventListener('keydown', trap, true); document.removeEventListener('focusin', guardFocus, true);
            if (originalFocus instanceof HTMLElement && originalFocus.isConnected) originalFocus.focus();
        };
    }, []);
    return createPortal(<div className="workbench-tour">
        <svg className="workbench-tour-mask" aria-hidden="true" width="100%" height="100%">
            <defs><mask id="workbench-tour-cutout"><rect width="100%" height="100%" fill="white" />{box && <rect {...{ x: box.left, y: box.top, width: box.width, height: box.height }} rx="8" fill="black" />}</mask></defs>
            <rect width="100%" height="100%" className="workbench-tour-dim" mask="url(#workbench-tour-cutout)" />
            {box && <rect x={box.left} y={box.top} width={box.width} height={box.height} rx="8" className="workbench-tour-ring" />}
        </svg>
        {box && (step === 0 || step === 6) && <button className="workbench-tour-entry" style={{ left: box.left, top: box.top, width: box.width, height: box.height }}
            aria-label={step === 0 ? '工作台，继续引导' : '消息中心，继续引导'} disabled={loading || saving} onClick={onNext} />}
        <section ref={panel} className="workbench-tour-card" style={{ ...position, visibility: positioned ? 'visible' : 'hidden' }} role="dialog" aria-modal="true" aria-labelledby="workbench-tour-title" aria-describedby="workbench-tour-description">
            <div className="workbench-tour-progress" aria-live="polite">{step + 1} / 8</div>
            <h2 id="workbench-tour-title">{definition.title}</h2>
            <p id="workbench-tour-description">{definition.description}</p>
            {error && <div className="workbench-tour-error" role="alert">{error}</div>}
            <div className="workbench-tour-actions">
                {step > 0 && <Button size="sm" radius={6} type="secondary" disabled={saving || loading} onClick={onPrevious}>上一步</Button>}
                <Button ref={next} size="sm" radius={6} type="primary" loading={saving || loading} onClick={onNext}>{error ? '重试' : step === 7 ? '完成引导' : '下一步'}</Button>
            </div>
        </section>
    </div>, document.body);
}
