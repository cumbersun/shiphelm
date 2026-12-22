import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useAppStore } from '@/store/useAppStore';
import { useNarrowViewportSidebarCollapse } from './useNarrowViewportSidebarCollapse';

beforeEach(() => {
    vi.useFakeTimers();
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1000 });
    useAppStore.setState({ sidebarCollapsed: false });
});
afterEach(() => vi.useRealTimers());

it('restores the expanded sidebar after leaving the requirement pages', () => {
    const page = renderHook(() => useNarrowViewportSidebarCollapse());
    expect(useAppStore.getState().sidebarCollapsed).toBe(true);
    page.unmount();
    act(() => { vi.runAllTimers(); });
    expect(useAppStore.getState().sidebarCollapsed).toBe(false);
});

it('keeps the sidebar collapsed when the detail page hands over to the execution page', () => {
    const detail = renderHook(() => useNarrowViewportSidebarCollapse());
    detail.unmount();
    const execution = renderHook(() => useNarrowViewportSidebarCollapse());
    act(() => { vi.runAllTimers(); });
    expect(useAppStore.getState().sidebarCollapsed).toBe(true);
    execution.unmount();
    act(() => { vi.runAllTimers(); });
    expect(useAppStore.getState().sidebarCollapsed).toBe(false);
});

it('leaves a sidebar the user already collapsed untouched', () => {
    useAppStore.setState({ sidebarCollapsed: true });
    const page = renderHook(() => useNarrowViewportSidebarCollapse());
    page.unmount();
    act(() => { vi.runAllTimers(); });
    expect(useAppStore.getState().sidebarCollapsed).toBe(true);
});

it('does nothing on wide viewports', () => {
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 });
    const page = renderHook(() => useNarrowViewportSidebarCollapse());
    expect(useAppStore.getState().sidebarCollapsed).toBe(false);
    page.unmount();
});
