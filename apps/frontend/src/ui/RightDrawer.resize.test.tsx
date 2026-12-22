import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { RightDrawer } from './RightDrawer';
import type { DrawerResizeOptions } from './useDrawerResize';

vi.unmock('@gate/popover');
const options = { storageKey: 'test-detail', minWidth: 640 };
const storedWidth = () => localStorage.getItem('codrive:drawer-width:test-detail');
const panel = () => document.querySelector<HTMLElement>('[data-right-drawer-content]')!;
const handle = () => screen.getByRole('separator', { name: '调整抽屉宽度' });
let sidebarRight = 0;
let notifySidebarResize: () => void;
const tree = (resize: DrawerResizeOptions = options, width = '1000px') => <RightDrawer open onOpenChange={() => undefined} width={width} resize={resize}>
    <input aria-label="草稿" defaultValue="尚未保存" />
</RightDrawer>;

beforeEach(() => {
    sidebarRight = 0;
    notifySidebarResize = () => undefined;
    vi.stubGlobal('ResizeObserver', class {
        constructor(private callback: ResizeObserverCallback) {}
        observe(target: Element) {
            if (target.matches('[data-app-sidebar]')) notifySidebarResize = () => this.callback([], this as unknown as ResizeObserver);
        }
        unobserve() {}
        disconnect() {}
    });
    localStorage.clear();
    vi.stubGlobal('innerWidth', 1440);
    vi.stubGlobal('PointerEvent', class extends MouseEvent {
        pointerId: number;
        constructor(type: string, init: PointerEventInit = {}) { super(type, init); this.pointerId = init.pointerId ?? 1; }
    });
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        if (this.matches('[data-app-sidebar]')) return new DOMRect(0, 0, sidebarRight, 900);
        if (this.matches('[data-right-drawer-content]')) {
            const width = this.style.width.endsWith('px') ? Number.parseFloat(this.style.width) : 1000;
            return new DOMRect(1440 - 10 - width, 10, width, 800);
        }
        return new DOMRect();
    });
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); localStorage.clear(); });

it('drags the left edge, keeps the editor mounted, and reports the live width to navigation', async () => {
    const close = vi.fn();
    render(<RightDrawer open onOpenChange={close} width="1000px" resize={options} animateResize
        navigation={(width) => <output aria-label="导航宽度">{width}</output>}>
        <input aria-label="草稿" defaultValue="尚未保存" />
    </RightDrawer>);
    await screen.findByRole('separator');
    const draft = screen.getByLabelText('草稿');
    fireEvent.pointerDown(handle(), { clientX: 428, button: 0, pointerId: 1 });
    fireEvent.pointerMove(handle(), { clientX: 328, pointerId: 1 });
    await waitFor(() => expect(panel().style.width).toBe('1100px'));
    expect(panel().style.transition).toBe('none');
    expect(screen.getByLabelText('导航宽度').textContent).toBe('1100px');
    fireEvent.pointerUp(handle(), { clientX: 328, pointerId: 1 });
    expect(storedWidth()).toBe('1100');
    expect(screen.getByLabelText('草稿')).toBe(draft);
    expect(close).not.toHaveBeenCalled();
});

it('clamps to the minimum and viewport limit and supports keyboard adjustment', async () => {
    render(tree());
    await screen.findByRole('separator');
    fireEvent.keyDown(handle(), { key: 'Home' });
    expect(panel().style.width).toBe('640px');
    fireEvent.keyDown(handle(), { key: 'ArrowLeft' });
    expect(panel().style.width).toBe('664px');
    fireEvent.keyDown(handle(), { key: 'End' });
    expect(panel().style.width).toBe('1420px');
    fireEvent.pointerDown(handle(), { clientX: 12, button: 0 });
    fireEvent.pointerMove(handle(), { clientX: -200 });
    fireEvent.pointerUp(handle(), { clientX: -200 });
    expect(panel().style.width).toBe('1420px');
});

it('expands left-anchored panels when their right edge moves right', async () => {
    render(tree({ ...options, resizeEdge: 'right' }));
    await screen.findByRole('separator');
    fireEvent.pointerDown(handle(), { clientX: 1000, button: 0, pointerId: 1 });
    fireEvent.pointerMove(handle(), { clientX: 1120, pointerId: 1 });
    fireEvent.pointerUp(handle(), { clientX: 1120, pointerId: 1 });
    expect(panel().style.width).toBe('1120px');
    expect(storedWidth()).toBe('1120');
    fireEvent.keyDown(handle(), { key: 'ArrowLeft' });
    expect(panel().style.width).toBe('1096px');
    fireEvent.keyDown(handle(), { key: 'ArrowRight' });
    expect(panel().style.width).toBe('1120px');
});

it('remembers the width across reopening, isolates types and restores it after fullscreen', async () => {
    const first = render(tree());
    await screen.findByRole('separator');
    fireEvent.keyDown(handle(), { key: 'ArrowLeft' });
    expect(storedWidth()).toBe('1024');
    first.unmount();
    const next = render(tree());
    await screen.findByRole('separator');
    expect(panel().style.width).toBe('1024px');
    next.rerender(tree({ ...options, disabled: true }, 'calc(100vw - 24px)'));
    expect(screen.queryByRole('separator')).toBeNull();
    expect(panel().style.width).toBe('calc(100vw - 24px)');
    next.rerender(tree());
    expect(panel().style.width).toBe('1024px');
    next.unmount();
    render(tree({ ...options, storageKey: 'another-detail' }));
    expect(panel().style.width).not.toBe('1024px');
});

it('double-click resets the default width and removes the stored override', async () => {
    render(tree());
    await screen.findByRole('separator');
    fireEvent.keyDown(handle(), { key: 'ArrowLeft' });
    fireEvent.doubleClick(handle());
    expect(storedWidth()).toBeNull();
    expect(panel().style.width).toContain('1000px');
});

it.each(['Escape', 'pointercancel'])('cancels dragging with %s without closing or saving and cleans up cursor styles', async (reason) => {
    const close = vi.fn();
    render(<RightDrawer open onOpenChange={close} width="1000px" resize={options}>body</RightDrawer>);
    await screen.findByRole('separator');
    fireEvent.pointerDown(handle(), { clientX: 428, button: 0 });
    fireEvent.pointerMove(handle(), { clientX: 328 });
    await waitFor(() => expect(panel().style.width).toBe('1100px'));
    if (reason === 'Escape') fireEvent.keyDown(handle(), { key: 'Escape' });
    else fireEvent.pointerCancel(handle());
    expect(panel().style.width).toContain('1000px');
    expect(storedWidth()).toBeNull();
    expect(document.body.style.cursor).not.toBe('ew-resize');
    expect(close).not.toHaveBeenCalled();
});

it('fits a shrinking viewport without overwriting the preferred width and removes an unusable handle', async () => {
    localStorage.setItem('codrive:drawer-width:test-detail', '1200');
    const view = render(tree());
    await screen.findByRole('separator');
    act(() => { vi.stubGlobal('innerWidth', 600); window.dispatchEvent(new Event('resize')); });
    expect(panel().style.width).toBe('580px');
    expect(screen.queryByRole('separator')).toBeNull();
    expect(storedWidth()).toBe('1200');
    act(() => { vi.stubGlobal('innerWidth', 1440); window.dispatchEvent(new Event('resize')); });
    expect(panel().style.width).toBe('1200px');
    fireEvent.pointerDown(handle(), { button: 0, clientX: 228 });
    view.unmount();
    expect(document.body.style.cursor).not.toBe('ew-resize');
});

it('leaves unconfigured drawers unchanged', () => {
    render(<RightDrawer open onOpenChange={() => undefined} width="500px">body</RightDrawer>);
    expect(screen.queryByRole('separator')).toBeNull();
    expect(panel().style.width).toBe('500px');
});

it('stops saved widths, keyboard resizing and pointer dragging at the visible sidebar', async () => {
    sidebarRight = 200;
    localStorage.setItem('codrive:drawer-width:test-detail', '1400');
    render(<><aside data-app-sidebar />{tree()}</>);
    await screen.findByRole('separator');
    expect(panel().style.width).toBe('1230px');
    expect(storedWidth()).toBe('1400');
    fireEvent.keyDown(handle(), { key: 'End' });
    expect(panel().style.width).toBe('1230px');
    fireEvent.pointerDown(handle(), { clientX: 200, button: 0 });
    fireEvent.pointerMove(handle(), { clientX: -100 });
    fireEvent.pointerUp(handle(), { clientX: -100 });
    expect(panel().style.width).toBe('1230px');
});

it('tracks sidebar collapse and expansion without replacing the preferred width', async () => {
    sidebarRight = 200;
    localStorage.setItem('codrive:drawer-width:test-detail', '1400');
    render(<><aside data-app-sidebar />{tree()}</>);
    await screen.findByRole('separator');
    act(() => { sidebarRight = 60; notifySidebarResize(); });
    expect(panel().style.width).toBe('1370px');
    act(() => { sidebarRight = 200; notifySidebarResize(); });
    expect(panel().style.width).toBe('1230px');
    expect(storedWidth()).toBe('1400');
});

it('prioritizes sidebar clearance over the old drawer minimum on narrow viewports', async () => {
    sidebarRight = 200;
    vi.stubGlobal('innerWidth', 1100);
    localStorage.setItem('codrive:drawer-width:test-detail', '1200');
    render(<><aside data-app-sidebar /><RightDrawer open onOpenChange={() => undefined}
        width="1000px" minWidth="960px" resize={{ ...options, minWidth: 960 }}>body</RightDrawer></>);
    await waitFor(() => expect(panel().style.width).toBe('890px'));
    expect(panel().style.minWidth).toBe('0px');
    expect(screen.queryByRole('separator')).toBeNull();
    expect(storedWidth()).toBe('1200');
});
