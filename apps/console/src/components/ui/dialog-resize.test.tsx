import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Dialog } from './dialog';
const key = 'test-console-sheet-width';
const mount = (resizable = true) => render(<Dialog open onOpenChange={vi.fn()} title="操作记录" sheet resizable={resizable} widthStorageKey={key}><p>记录内容</p></Dialog>);
beforeEach(() => { localStorage.removeItem(key); vi.stubGlobal('innerWidth', 1280); });
afterEach(() => vi.unstubAllGlobals());
it('drags the left edge, clamps bounds, stops on release and restores the saved width', () => {
    const view = mount(); const handle = screen.getByRole('separator', { name: '调整抽屉宽度' });
    expect(handle.getAttribute('aria-valuenow')).toBe('768');
    fireEvent.pointerDown(handle, {button:0,clientX:512}); fireEvent.pointerMove(handle,{clientX:312});
    expect(handle.getAttribute('aria-valuenow')).toBe('968');
    expect(screen.getByRole('dialog').style.getPropertyValue('--sheet-width')).toBe('968px');
    fireEvent.pointerMove(handle,{clientX:-1000}); expect(handle.getAttribute('aria-valuenow')).toBe('1120');
    fireEvent.pointerUp(handle); fireEvent.pointerMove(handle,{clientX:512}); expect(handle.getAttribute('aria-valuenow')).toBe('1120');
    view.unmount(); mount(); expect(screen.getByRole('separator').getAttribute('aria-valuenow')).toBe('1120');
});
it('supports keyboard and reset, and does not expose resizing on narrow screens or regular sheets', () => {
    const view = mount(); const handle=screen.getByRole('separator');
    fireEvent.keyDown(handle,{key:'ArrowLeft'}); expect(handle.getAttribute('aria-valuenow')).toBe('784');
    fireEvent.keyDown(handle,{key:'Home'}); expect(handle.getAttribute('aria-valuenow')).toBe('480');
    fireEvent.keyDown(handle,{key:'End'}); expect(handle.getAttribute('aria-valuenow')).toBe('1120');
    fireEvent.doubleClick(handle); expect(handle.getAttribute('aria-valuenow')).toBe('768');
    vi.stubGlobal('innerWidth',390); fireEvent(window,new Event('resize')); expect(screen.queryByRole('separator')).toBeNull();
    expect(localStorage.getItem(key)).toBe('768');
    vi.stubGlobal('innerWidth',1024); fireEvent(window,new Event('resize')); expect(screen.getByRole('separator').getAttribute('aria-valuenow')).toBe('768');
    view.unmount(); mount(false); expect(screen.queryByRole('separator')).toBeNull();
});
