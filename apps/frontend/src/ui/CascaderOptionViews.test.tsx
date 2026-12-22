import type { ReactNode } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { CascaderOptionLabel } from './CascaderOptionViews';
import { PropertyTag } from './PropertyTag';

vi.mock('@gate/gate-ui', () => ({ Tooltip: ({ opened, label, children }: { opened: boolean; label: string; children: ReactNode }) => <>{children}{opened && <span role="tooltip">{label}</span>}</> }));
let resize: Array<() => void>;
let available: number;
beforeEach(() => {
    resize = []; available = 200;
    vi.stubGlobal('ResizeObserver', class { constructor(callback: () => void) { resize.push(callback); } observe() {} disconnect() {} });
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => available);
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(20);
    vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockReturnValue(20);
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) { return (this.textContent?.length ?? 0) * 10; });
    // JSDOM does not lay out Tailwind classes; only the layout/style boundary is simulated.
    const nativeStyle = window.getComputedStyle;
    vi.spyOn(window, 'getComputedStyle').mockImplementation(element => { const result = nativeStyle(element); result.overflowX = 'hidden'; result.overflowY = 'hidden'; return result; });
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('only shows the full value when clipped, and closes again after widening', () => {
    render(<button><CascaderOptionLabel text="主导业务线名称">主导业务线名称</CascaderOptionLabel></button>);
    fireEvent.mouseEnter(screen.getByText('主导业务线名称'));
    expect(screen.queryByRole('tooltip')).toBeNull();
    act(() => { available = 30; resize.forEach(callback => callback()); });
    expect(screen.getByRole('tooltip').textContent).toBe('主导业务线名称');
    act(() => { available = 200; resize.forEach(callback => callback()); });
    expect(screen.queryByRole('tooltip')).toBeNull();
});

it('rechecks changed text and supports keyboard focus without a native title', () => {
    const { rerender } = render(<button><CascaderOptionLabel text="短值">短值</CascaderOptionLabel></button>);
    fireEvent.focus(screen.getByRole('button'));
    expect(screen.queryByRole('tooltip')).toBeNull();
    const long = '足够长的属性文本'.repeat(4);
    rerender(<button><CascaderOptionLabel text={long}>{long}</CascaderOptionLabel></button>);
    expect(screen.getByRole('tooltip').textContent).toBe(long);
    expect(document.querySelector('[title]')).toBeNull();
    fireEvent.blur(screen.getByRole('button'));
    expect(screen.queryByRole('tooltip')).toBeNull();
});

it('detects clipping inside a tag even when the outer wrapper fits', () => {
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) {
        return this.parentElement?.classList.contains('property-tag') ? 260 : 100;
    });
    render(<CascaderOptionLabel text="长项目名"><PropertyTag variant="mono" tone="brand">长项目名</PropertyTag></CascaderOptionLabel>);
    fireEvent.mouseEnter(screen.getByText('长项目名'));
    expect(screen.getByRole('tooltip').textContent).toBe('长项目名');
});

it('ignores hidden measuring nodes and suppresses previews during editing', () => {
    const content = <><span>短值</span><span aria-hidden>{'测量副本'.repeat(20)}</span></>;
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) { return this.hasAttribute('aria-hidden') ? 800 : 20; });
    const { rerender } = render(<CascaderOptionLabel text="短值">{content}</CascaderOptionLabel>);
    fireEvent.mouseEnter(screen.getByText('短值'));
    expect(screen.queryByRole('tooltip')).toBeNull();
    rerender(<CascaderOptionLabel text="短值" alwaysShow disabled>{content}</CascaderOptionLabel>);
    expect(screen.queryByRole('tooltip')).toBeNull();
});
