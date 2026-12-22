import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useResponsiveSidebar } from './useResponsiveSidebar';

afterEach(() => vi.restoreAllMocks());
describe('responsive navigation', () => {
    it('temporarily collapses on narrow screens and restores the desktop preference', () => {
        let matches = false;
        let change = () => {};
        vi.spyOn(window, 'matchMedia').mockImplementation(() => ({
            get matches() { return matches; }, addEventListener: (_: string, fn: () => void) => { change = fn; }, removeEventListener: vi.fn(),
        }) as unknown as MediaQueryList);
        const persist = vi.fn();
        const { result, rerender } = renderHook(({ path }) => useResponsiveSidebar(false, persist, path), { initialProps: { path: '/projects' } });
        expect(result.current.collapsed).toBe(false);
        act(() => { matches = true; change(); });
        expect(result.current.collapsed).toBe(true);
        act(() => result.current.onCollapsedChange(false));
        expect(result.current.collapsed).toBe(false);
        rerender({ path: '/tasks' });
        expect(result.current.collapsed).toBe(true);
        act(() => { matches = false; change(); });
        expect(result.current.collapsed).toBe(false);
        expect(persist).not.toHaveBeenCalled();
        act(() => result.current.onCollapsedChange(true));
        expect(persist).toHaveBeenCalledWith(true);
    });
    it('starts collapsed on narrow screens even when desktop preference is expanded', () => {
        vi.spyOn(window, 'matchMedia').mockReturnValue({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() } as unknown as MediaQueryList);
        const { result } = renderHook(() => useResponsiveSidebar(false, vi.fn(), '/projects'));
        expect(result.current.collapsed).toBe(true);
    });
});
