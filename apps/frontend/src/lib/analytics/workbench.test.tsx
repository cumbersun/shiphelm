import { StrictMode, type ReactNode } from 'react';
import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BoardResponse } from '@/api/workbenchApi';

vi.mock('./index', async () => ({ ...await import('./events'), reportCollectRequest: vi.fn() }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: { getState: () => ({ user: { roles: ['DEV', 'ADMIN'] } }) } }));
import { reportCollectRequest } from './index';
import { WORKBENCH_EVENTS } from './events/workbench';
import { reportWorkbenchContextEvent, reportWorkbenchEvent } from './workbench';
import { useWorkbenchExposure } from '@/views/workbench/board/useWorkbenchExposure';

let visibility = 'visible';
const data: BoardResponse = { generatedAt: '2026-10-29', columns: [{ status: 'pending', count: 42, groups: [] }] };
const initial = { data, isFetching: false, isError: false, tab: 'board', filter: 'all' };
beforeEach(() => {
    vi.clearAllMocks();
    visibility = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility as DocumentVisibilityState);
});
afterEach(() => { vi.restoreAllMocks(); window.history.replaceState({}, '', '/'); });

it('owns all six required fields, timestamp units and deterministic current roles', () => {
    vi.spyOn(Date, 'now').mockReturnValue(1790000000123);
    reportWorkbenchEvent(WORKBENCH_EVENTS.CARD_CLICK, { lane: 'pending', event: 'spoof', page: 'other', role: 'other' });
    expect(reportCollectRequest).toHaveBeenCalledWith('codrive_card_click', {
        event: 'codrive_card_click', page: 'workbench', module: 'codrive_workbench', action: 'click',
        role: 'ADMIN,DEV', ts: 1790000000123, lane: 'pending',
    });
});
it('does not attribute shared Abee controls on other pages to the workbench', () => {
    window.history.replaceState({}, '', '/release-dashboard');
    reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_OPEN, { entry: 'fab' });
    expect(reportCollectRequest).not.toHaveBeenCalled();
    window.history.replaceState({}, '', '/');
    reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_OPEN, { entry: 'fab' });
    expect(reportCollectRequest).toHaveBeenCalledWith(WORKBENCH_EVENTS.ABEE_OPEN, expect.objectContaining({ entry: 'fab' }));
});

describe('visible board exposure', () => {
    it('waits for success, uses server totals, and ignores rerenders and optimistic cache updates', () => {
        const { rerender } = renderHook(useWorkbenchExposure, { initialProps: { ...initial, data: undefined as BoardResponse | undefined, isFetching: true } });
        expect(reportCollectRequest).not.toHaveBeenCalled();
        rerender({ ...initial, isFetching: false });
        expect(reportCollectRequest).toHaveBeenCalledTimes(1);
        expect(reportCollectRequest).toHaveBeenLastCalledWith(WORKBENCH_EVENTS.BOARD_EXPOSE, expect.objectContaining({ lane_counts: { pending: 42 }, active_filter: 'all' }));
        rerender({ ...initial, data: { ...data, generatedAt: 'optimistic' } });
        expect(reportCollectRequest).toHaveBeenCalledTimes(1);
        rerender({ ...initial, isFetching: true });
        expect(reportCollectRequest).toHaveBeenCalledTimes(1);
        rerender(initial);
        expect(reportCollectRequest).toHaveBeenCalledTimes(2);
    });
    it('does not count hidden tabs or failed refreshes and counts returning to the visible board', () => {
        visibility = 'hidden';
        const { rerender } = renderHook(useWorkbenchExposure, { initialProps: initial });
        expect(reportCollectRequest).not.toHaveBeenCalled();
        act(() => { visibility = 'visible'; document.dispatchEvent(new Event('visibilitychange')); });
        expect(reportCollectRequest).toHaveBeenCalledTimes(1);
        rerender({ ...initial, tab: 'mentions' });
        expect(reportCollectRequest).toHaveBeenCalledTimes(1);
        rerender(initial);
        expect(reportCollectRequest).toHaveBeenCalledTimes(1);
        rerender({ ...initial, isFetching: true });
        rerender(initial);
        expect(reportCollectRequest).toHaveBeenCalledTimes(2);
        rerender({ ...initial, isFetching: true });
        rerender({ ...initial, isError: true });
        expect(reportCollectRequest).toHaveBeenCalledTimes(2);
    });
    it('does not double count StrictMode and reports the new active filter', () => {
        const wrapper = ({ children }: { children: ReactNode }) => <StrictMode>{children}</StrictMode>;
        const { rerender } = renderHook(useWorkbenchExposure, { wrapper, initialProps: initial });
        expect(reportCollectRequest).toHaveBeenCalledTimes(1);
        rerender({ ...initial, filter: 'overdue' });
        expect(reportCollectRequest).toHaveBeenCalledTimes(2);
        expect(reportCollectRequest).toHaveBeenLastCalledWith(WORKBENCH_EVENTS.BOARD_EXPOSE, expect.objectContaining({ active_filter: 'overdue' }));
    });
});
