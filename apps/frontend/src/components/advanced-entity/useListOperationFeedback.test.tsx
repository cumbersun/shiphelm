import { act, renderHook } from '@testing-library/react';
import { expect, it } from 'vitest';
import { useListOperationFeedback } from './useListOperationFeedback';

it('initial load and subsequent background fetches never claim a control', () => {
    const { result, rerender } = renderHook(({ pending, scope }) => useListOperationFeedback(pending, scope), { initialProps: { pending: true, scope: 'all' } });
    expect(result.current.owns('sort')).toBe(false);
    rerender({ pending: false, scope: 'all' });
    act(() => result.current.begin('sort'));
    rerender({ pending: true, scope: 'all' });
    expect(result.current.owns('sort')).toBe(true);
    expect(result.current.owns('filter')).toBe(false);
    rerender({ pending: false, scope: 'all' });
    expect(result.current.owns('sort')).toBe(false);
    expect(result.current.matches('sort')).toBe(true); // Keeps failure/retry ownership.
    rerender({ pending: true, scope: 'all' });
    expect(result.current.owns('sort')).toBe(false);
});

it('retry belongs to its initiator and changing views removes ownership', () => {
    const { result, rerender } = renderHook(({ pending, scope }) => useListOperationFeedback(pending, scope), { initialProps: { pending: false, scope: 'all' } });
    act(() => result.current.begin('filter'));
    rerender({ pending: true, scope: 'all' });
    rerender({ pending: false, scope: 'all' });
    act(() => result.current.begin('filter'));
    rerender({ pending: true, scope: 'all' });
    expect(result.current.owns('filter')).toBe(true);
    rerender({ pending: true, scope: 'mine' });
    expect(result.current.owns('filter')).toBe(false);
    expect(result.current.matches('filter')).toBe(false);
});
