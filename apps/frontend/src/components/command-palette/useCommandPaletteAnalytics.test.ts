import { renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useCommandPaletteAnalytics, type CommandPaletteSearchSnapshot } from './useCommandPaletteAnalytics';

const report = vi.hoisted(() => vi.fn());

vi.mock('@/lib/analytics', () => ({
    COMMAND_PALETTE_EVENTS: {
        OPEN: 'codrive_cmdk_open',
        SEARCH_RESULT: 'codrive_cmdk_search_result',
        ACTION_RESULT: 'codrive_cmdk_action_result',
    },
    reportCollectRequest: report,
}));

const snapshot = (overrides: Partial<CommandPaletteSearchSnapshot> = {}): CommandPaletteSearchSnapshot => ({
    signature: 'sig',
    updatedAt: 1,
    failed: false,
    resultCount: 3,
    unavailableCount: 0,
    scope: null,
    keywordLength: 4,
    filterCount: 0,
    mode: 'search',
    ...overrides,
});

describe('useCommandPaletteAnalytics', () => {
    beforeEach(() => report.mockClear());

    it('每次打开生成新会话并记录入口', () => {
        const { rerender } = renderHook(({ open }) => useCommandPaletteAnalytics(open, 'sidebar'), { initialProps: { open: true } });
        rerender({ open: false });
        rerender({ open: true });
        const opens = report.mock.calls.filter(([event]) => event === 'codrive_cmdk_open');
        expect(opens).toHaveLength(2);
        expect(opens[0][1]).toMatchObject({ source: 'sidebar' });
        expect(opens[0][1].session_id).not.toBe(opens[1][1].session_id);
    });

    it('仅会话内第一次成功操作标记 is_first_success，失败不计入', () => {
        const { result } = renderHook(() => useCommandPaletteAnalytics(true, 'shortcut'));
        result.current.trackAction('copy', { result: 'fail' });
        result.current.trackAction('open', { targetType: 'requirement', newTab: false, withKeyword: true });
        result.current.trackAction('favorite');
        const actions = report.mock.calls.filter(([event]) => event === 'codrive_cmdk_action_result').map(([, params]) => params);
        expect(actions.map((params) => params.is_first_success)).toEqual([false, true, false]);
        expect(actions[1]).toMatchObject({ action_type: 'open', result: 'success', target_type: 'requirement', new_tab: false, with_keyword: true });
        expect(typeof actions[1].elapsed_ms).toBe('number');
    });

    it('关闭后不再上报操作', () => {
        const { result, rerender } = renderHook(({ open }) => useCommandPaletteAnalytics(open, 'shortcut'), { initialProps: { open: true } });
        rerender({ open: false });
        result.current.trackAction('open');
        expect(report.mock.calls.some(([event]) => event === 'codrive_cmdk_action_result')).toBe(false);
    });

    it('按来源失败数区分搜索状态，并对同一次返回去重', () => {
        const { result } = renderHook(() => useCommandPaletteAnalytics(true, 'shortcut'));
        result.current.trackSearch(snapshot());
        result.current.trackSearch(snapshot());
        result.current.trackSearch(snapshot({ updatedAt: 2, unavailableCount: 2 }));
        result.current.trackSearch(snapshot({ updatedAt: 3, unavailableCount: 5, resultCount: 0 }));
        result.current.trackSearch(snapshot({ updatedAt: 4, scope: 'bug', unavailableCount: 1, resultCount: 0 }));
        result.current.trackSearch(snapshot({ updatedAt: 5, failed: true, resultCount: 0 }));
        result.current.trackSearch(snapshot());
        const searches = report.mock.calls.filter(([event]) => event === 'codrive_cmdk_search_result').map(([, params]) => params);
        expect(searches.map((params) => params.search_status)).toEqual(['success', 'partial_fail', 'all_fail', 'all_fail', 'all_fail']);
        expect(searches[0]).toMatchObject({ result_count: 3, scope: 'all', keyword_length: 4, mode: 'search' });
        expect(searches[3]).toMatchObject({ scope: 'bug' });
    });
});
