import { act, renderHook, waitFor } from '@testing-library/react';
import { expect, it } from 'vitest';
import { useResource } from './useResource';
import { ApiError } from './api';

it('hides results from another query and ignores late responses', async () => {
    let resolveOld!: (value: string) => void;
    let resolveNew!: (value: string) => void;
    const oldRequest = new Promise<string>((resolve) => {
        resolveOld = resolve;
    });
    const newRequest = new Promise<string>((resolve) => {
        resolveNew = resolve;
    });
    const { result, rerender } = renderHook(
        ({ key }) =>
            useResource(() => (key === 'old' ? oldRequest : newRequest), key),
        { initialProps: { key: 'old' } },
    );
    rerender({ key: 'new' });
    expect(result.current.data).toBeUndefined();
    await act(async () => resolveNew('new results'));
    await act(async () => resolveOld('stale results'));
    expect(result.current.data).toBe('new results');
});
it('clears cached protected data after an authorization failure', async () => {
    let forbidden = false;
    const { result } = renderHook(() =>
        useResource(async () => {
            if (forbidden) throw new ApiError('无权限', 403);
            return 'protected';
        }, 'members'),
    );
    await waitFor(() => expect(result.current.data).toBe('protected'));
    forbidden = true;
    await act(async () => {
        await result.current.refresh();
    });
    expect(result.current.data).toBeUndefined();
    expect(result.current.error?.message).toBe('无权限');
});
