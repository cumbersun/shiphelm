import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useFloatingAgentAvoidance } from './useFloatingAgentAvoidance';

let panel: HTMLElement;
let left: number;
beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('innerWidth', 1280);
    vi.stubGlobal('innerHeight', 720);
    left = 900;
    panel = document.createElement('aside');
    panel.setAttribute('data-property-sidebar', '');
    panel.getBoundingClientRect = () => ({ left, right: 1280, top: 50, bottom: 720, width: 1280 - left, height: 670 }) as DOMRect;
    document.body.append(panel);
});
afterEach(() => { panel.remove(); vi.useRealTimers(); vi.unstubAllGlobals(); });
function setup() {
    return renderHook(({ x, dragging }) => useFloatingAgentAvoidance({ x, y: 530 }, false, dragging), {
        initialProps: { x: 1180, dragging: false },
    });
}
async function notify(change: () => void) {
    await act(async () => { change(); await Promise.resolve(); vi.runOnlyPendingTimers(); });
}
it('keeps the dropped position through unrelated DOM changes and animation notifications', async () => {
    const view = setup();
    expect(view.result.current?.position.x).toBe(840);
    view.rerender({ x: 840, dragging: true });
    expect(view.result.current).toBeNull();
    view.rerender({ x: 1100, dragging: true });
    view.rerender({ x: 1100, dragging: false });
    expect(view.result.current?.position.x).toBe(1100);
    await notify(() => panel.append(document.createElement('span')));
    await notify(() => {
        document.dispatchEvent(new Event('transitionend'));
        window.dispatchEvent(new Event('resize'));
    });
    expect(view.result.current?.position.x).toBe(1100);
});
it('resumes avoidance when the panel size changes', async () => {
    const view = setup();
    view.rerender({ x: 1100, dragging: true });
    view.rerender({ x: 1100, dragging: false });
    await notify(() => { left = 800; document.dispatchEvent(new Event('transitionend')); });
    expect(view.result.current?.position.x).toBe(740);
});
it('resumes avoidance after closing and reopening the panel', async () => {
    const view = setup();
    view.rerender({ x: 1100, dragging: true });
    view.rerender({ x: 1100, dragging: false });
    await notify(() => panel.setAttribute('data-open', 'false'));
    expect(view.result.current?.position.x).toBe(1100);
    await notify(() => panel.setAttribute('data-open', 'true'));
    expect(view.result.current?.position.x).toBe(840);
});
