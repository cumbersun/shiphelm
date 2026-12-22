import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { getLaunchableGatewayTools, getInstalledGatewayTools, useLaunchGatewayTaskMutation } from '@/api/gatewayApi';

vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: { getState: () => ({ user: { userId: 'user-1' } }) } }));
vi.mock('@/utils/request', () => ({ request: {} }));
afterEach(() => vi.unstubAllGlobals());

function mockGatewayFetch(action: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>) {
    const fetcher = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (String(input).endsWith('/api/gateway/maintenance')) {
            return Promise.resolve(new Response(JSON.stringify({ code: 200, data: { protocol: 1, nonce: 'a'.repeat(64) } })));
        }
        return action(input, init);
    });
    vi.stubGlobal('fetch', fetcher);
    return fetcher;
}

it('reads asynchronous skill failure from Gateway and rejects the launch action', async () => {
    const fetchMock = vi.fn()
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 200, data: { task_id: 'task-1', message: 'accepted' } })))
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 200, data: { task_id: 'task-1', status: 'failed', stage: 'installing_skills', progress: 40, error: 'Skill coder 下载失败：403' } })));
    const allRequests = mockGatewayFetch(fetchMock);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useLaunchGatewayTaskMutation('http://gateway.local'), {
        wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await act(async () => {
        await expect(result.current.mutateAsync({ task_id: 'task-1', platform: 'codex-gui', prompt: '' })).rejects.toThrow('Skill coder 下载失败：403');
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(fetchMock).toHaveBeenNthCalledWith(1, 'http://gateway.local/api/launch', expect.objectContaining({ method: 'POST' }));
    expect(fetchMock).toHaveBeenNthCalledWith(2, 'http://gateway.local/api/launch?task_id=task-1', expect.objectContaining({ headers: expect.objectContaining({ 'X-User-Id': 'user-1' }) }));
    expect(allRequests).toHaveBeenCalledTimes(3);
    expect(fetchMock.mock.calls[0][1].headers.Authorization).toBe(`Bearer ${'a'.repeat(64)}`);
    expect(fetchMock.mock.calls[1][1].headers.Authorization).toBeUndefined();
    client.clear();
});

it('keeps the launch pending until Gateway confirms success', async () => {
    let resolveProgress!: (response: Response) => void;
    const fetchMock = vi.fn()
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 200, data: { task_id: 'task-2', message: 'accepted' } })))
        .mockImplementationOnce(() => new Promise<Response>((resolve) => { resolveProgress = resolve; }));
    mockGatewayFetch(fetchMock);
    const client = new QueryClient();
    const { result } = renderHook(() => useLaunchGatewayTaskMutation('http://gateway.local'), {
        wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    let launch!: Promise<unknown>;
    act(() => { launch = result.current.mutateAsync({ task_id: 'task-2', platform: 'codex-gui', prompt: '' }); });
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(result.current.isPending).toBe(true);
    expect(result.current.isSuccess).toBe(false);
    await act(async () => {
        resolveProgress(new Response(JSON.stringify({ code: 200, data: { task_id: 'task-2', status: 'success', stage: 'completed', progress: 100 } })));
        await expect(launch).resolves.toEqual({ task_id: 'task-2', message: 'accepted' });
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    client.clear();
});

it.each(['codex', 'claude'])('launches %s CLI with its canonical name before a legacy fallback', async (platform) => {
    const [tool] = getInstalledGatewayTools({ enabled: true, platforms: [{ name: platform, mode: 'cli', status: 'installed' }] });
    const fetchMock = vi.fn()
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 400, message: 'unsupported platform' }), { status: 400 }))
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 200, data: { task_id: 'task-cli', message: 'accepted' } })))
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 200, data: { task_id: 'task-cli', status: 'success', stage: 'completed', progress: 100 } })));
    const allRequests = mockGatewayFetch(fetchMock);
    const client = new QueryClient();
    const { result } = renderHook(() => useLaunchGatewayTaskMutation('http://gateway.local'), {
        wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await act(async () => {
        await result.current.mutateAsync({ task_id: 'task-cli', platform: tool.launchPlatform, prompt: '' });
    });
    expect(JSON.parse(fetchMock.mock.calls[0][1].body).platform).toBe(`${platform}-cli`);
    expect(JSON.parse(fetchMock.mock.calls[1][1].body).platform).toBe(platform);
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(allRequests).toHaveBeenCalledTimes(5);
    expect(fetchMock.mock.calls[0][1].headers.Authorization).toBe(`Bearer ${'a'.repeat(64)}`);
    expect(fetchMock.mock.calls[1][1].headers.Authorization).toBe(`Bearer ${'a'.repeat(64)}`);
    expect(fetchMock.mock.calls[2][1].headers.Authorization).toBeUndefined();
    client.clear();
});


it('lists Cursor CLI for detection without offering the unsupported legacy launch', () => {
    const status = { enabled: true, platforms: [
        { name: 'cursor', mode: 'gui', status: 'installed' },
        { name: 'cursor-cli', mode: 'cli', status: 'installed' },
        { name: 'codex-cli', mode: 'cli', status: 'installed' },
    ] };
    expect(getInstalledGatewayTools(status).map(tool => tool.key)).toEqual(['cursor-gui', 'cursor-cli', 'codex-cli']);
    expect(getLaunchableGatewayTools(status).map(tool => tool.key)).toEqual(['cursor-gui', 'codex-cli']);
});
