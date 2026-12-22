import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { OverflowTooltipText } from './OverflowTooltipText';
import { ThemeProvider } from '@gate/gate-ui';

// Exercise the actual shared tooltip timer rather than the synchronous UI mock.
vi.unmock('@gate/gate-ui');
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe('OverflowTooltipText delayed disclosure', () => {
    function mount() {
        vi.useFakeTimers();
        vi.stubGlobal('matchMedia', vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn(), addListener: vi.fn(), removeListener: vi.fn() }));
        vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(500);
        vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(140);
        render(<ThemeProvider><OverflowTooltipText enterDelay={500}>产品方案设计 ｜ 登录体验升级</OverflowTooltipText></ThemeProvider>);
        return screen.getByText('产品方案设计 ｜ 登录体验升级');
    }

    it('waits before showing the complete truncated title', async () => {
        const title = mount();
        fireEvent.mouseEnter(title);
        await act(async () => { await vi.advanceTimersByTimeAsync(499); });
        expect(screen.queryByRole('tooltip')).toBeNull();
        await act(async () => { await vi.advanceTimersByTimeAsync(1); });
        expect(screen.getByRole('tooltip').textContent).toBe('产品方案设计 ｜ 登录体验升级');
    });

    it('does not flash a tooltip when the pointer quickly leaves', async () => {
        const title = mount();
        fireEvent.mouseEnter(title);
        await act(async () => { await vi.advanceTimersByTimeAsync(200); });
        fireEvent.mouseLeave(title);
        await act(async () => { await vi.advanceTimersByTimeAsync(600); });
        expect(screen.queryByRole('tooltip')).toBeNull();
    });
});
