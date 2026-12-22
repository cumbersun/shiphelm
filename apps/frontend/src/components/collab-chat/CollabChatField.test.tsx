import { act, cleanup, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { CollabChatField } from './CollabChatField';
import { usePendingSave } from './usePendingSave';

const mocks = vi.hoisted(() => ({ create: vi.fn() }));
vi.mock('@gate/gate-ui', () => ({
    Avatar: () => null,
    Button: ({ children, onClick }: any) => <button type="button" onClick={onClick}>{children}</button>,
    Tooltip: ({ children }: any) => children,
    showNotification: vi.fn(),
}));
vi.mock('@/ui/Dialog', () => {
    const Dialog = ({ open, children }: any) => (open ? children : null);
    Dialog.Content = ({ children }: any) => <div>{children}</div>;
    Dialog.Footer = ({ children }: any) => <div>{children}</div>;
    return { Dialog };
});
vi.mock('@/api/larkChatApi', () => {
    const idle = () => ({ mutate: vi.fn(), isPending: false });
    return {
        useLarkChatQuery: () => ({ data: undefined }),
        useLarkChatInfoQuery: () => ({ data: undefined }),
        useLarkChatSearchQuery: () => ({ data: [], isFetching: false }),
        useCreateLarkChat: () => ({ mutate: mocks.create, isPending: false }),
        useBindLarkChat: idle,
        useRebindLarkChat: idle,
        useUnbindLarkChat: idle,
        useRepairLarkChat: idle,
        useJoinLarkChat: idle,
    };
});

afterEach(() => {
    cleanup();
    mocks.create.mockReset();
});

function deferred() {
    let resolve!: (value: boolean) => void;
    const promise = new Promise<boolean>((done) => { resolve = done; });
    return { promise, resolve };
}

it('自动拉群 waits for the pending member save before creating the chat', async () => {
    const save = deferred();
    render(<CollabChatField beforeMutate={() => save.promise} objectId="req-1" objectType="requirement" />);

    fireEvent.click(screen.getByRole('button', { name: '创建协作群' }));
    expect(mocks.create).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '创建协作群' })).toHaveProperty('disabled', true);

    await act(async () => save.resolve(true));
    expect(mocks.create).toHaveBeenCalledTimes(1);
    expect(mocks.create.mock.calls[0][0]).toEqual({ recreate: false });
});

it('does not create the chat when the member save fails', async () => {
    render(<CollabChatField beforeMutate={() => Promise.resolve(false)} objectId="req-1" objectType="requirement" />);

    await act(async () => {
        fireEvent.click(screen.getByRole('button', { name: '创建协作群' }));
    });
    expect(mocks.create).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '创建协作群' })).toHaveProperty('disabled', false);
});

it('usePendingSave waits for the latest tracked save and clears it once settled', async () => {
    const { result } = renderHook(() => usePendingSave());
    await expect(result.current.wait()).resolves.toBe(true);

    const failed = deferred();
    result.current.track(failed.promise);
    const waiting = result.current.wait();
    failed.resolve(false);
    await expect(waiting).resolves.toBe(false);
    // 失败的那次结束后不再挡住下一次建群
    await expect(result.current.wait()).resolves.toBe(true);
});
