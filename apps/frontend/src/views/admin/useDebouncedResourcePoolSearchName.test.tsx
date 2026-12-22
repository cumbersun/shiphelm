import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useDebouncedResourcePoolSearchName } from './useDebouncedResourcePoolSearchName';

describe('useDebouncedResourcePoolSearchName', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('uses the latest trimmed name after 300ms without firing for earlier input', () => {
        const { result, rerender } = renderHook(
            ({ name }: { name: string }) => useDebouncedResourcePoolSearchName(name),
            { initialProps: { name: '' } },
        );

        rerender({ name: 'Al' });
        act(() => vi.advanceTimersByTime(200));
        rerender({ name: ' Alice ' });

        act(() => vi.advanceTimersByTime(299));
        expect(result.current).toBe('');

        act(() => vi.advanceTimersByTime(1));
        expect(result.current).toBe('Alice');
    });
});
