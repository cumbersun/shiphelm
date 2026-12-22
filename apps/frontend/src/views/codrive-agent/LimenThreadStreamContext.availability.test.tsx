import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider, focusManager, onlineManager } from '@tanstack/react-query';
import { MemoryRouter, useNavigate } from 'react-router-dom';
import type { ReactNode } from 'react';
import { useLimenThreads } from '@/hooks/useLimenThreads';
import { LimenThreadStreamProvider } from './LimenThreadStreamContext';
import { LimenThreadListPanel } from './LimenThreadListPanel';
import { useAgentOverlayStore } from './store/agentOverlayStore';
import { useScopedLimenStore, useLimenSessionStore } from './store/limenSessionStore';

vi.mock('./hooks/useCodriveAgentVisibility', () => ({ useCodriveAgentVisibility: () => true }));
vi.mock('@/api/limen/config', async (importOriginal) => ({
    ...await importOriginal<typeof import('@/api/limen/config')>(),
    fetchAbeeConfig: async () => ({ limen: { assistant_id: 'current', legacy_assistant_ids: [] } }),
}));
// 本轮只测历史初始化；消息流是独立依赖，不模拟历史 hook、React Query 或 SDK。
vi.mock('@/hooks/useLimenThreadStream', () => ({
    useLimenThreadStream: () => ({ messages: [], isLoading: false }),
}));

let client: QueryClient;
let fetchMock: ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

async function advance(ms = 1000) {
    await act(async () => { await vi.advanceTimersByTimeAsync(ms); });
}

async function observeOutage() {
    // 覆盖 SDK 默认指数退避与外层重试的完整窗口，避免只验证第一秒无请求。
    for (let i = 0; i < 120; i += 1) await advance();
}

beforeEach(() => {
    vi.useFakeTimers();
    client = new QueryClient({ defaultOptions: { queries: { retry: 1, retryDelay: 0, gcTime: Infinity } } });
    fetchMock = vi.fn(async () => new Response('{"error":"unavailable"}', {
        status: 503, headers: { 'Content-Type': 'application/json' },
    }));
    vi.stubGlobal('fetch', fetchMock);
    useAgentOverlayStore.setState({ open: false });
    useLimenSessionStore.setState({ threadId: null, resumeAttempted: false });
});

afterEach(() => {
    cleanup();
    client.clear();
    focusManager.setFocused(undefined);
    onlineManager.setOnline(true);
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

describe('Limen 停服时隔离历史查询', () => {
    it('登录后的业务内容立即渲染，未打开 Abee 不请求历史；打开后才尝试一次', async () => {
        render(<LimenThreadStreamProvider><div>需求业务内容</div></LimenThreadStreamProvider>, { wrapper: Wrapper });
        expect(screen.getByText('需求业务内容')).toBeTruthy();
        await observeOutage();
        expect(fetchMock).not.toHaveBeenCalled();

        act(() => { useAgentOverlayStore.setState({ open: true }); });
        await observeOutage();
        expect(fetchMock).toHaveBeenCalledTimes(1);
        expect(screen.getByText('需求业务内容')).toBeTruthy();
        expect(useLimenSessionStore.getState().threadId).toBeNull();
    });

    it.each([503, 502, 'network'] as const)('%s：主路及旧助手各请求一次，失败后聚焦、重连、重新挂载都不自动重试', async (failure) => {
        vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        fetchMock.mockImplementation(async () => {
            if (failure === 'network') throw new TypeError('Failed to fetch');
            return new Response('unavailable', { status: failure });
        });
        const filter = { assistantId: 'current', createSource: 'codrive-abee-floating', legacyAssistantIds: ['old'] };
        const first = renderHook(() => useLimenThreads(filter), { wrapper: Wrapper });
        await observeOutage();
        expect(first.result.current.isError).toBe(true);
        expect(fetchMock).toHaveBeenCalledTimes(2);

        act(() => { focusManager.setFocused(false); onlineManager.setOnline(false); });
        act(() => { focusManager.setFocused(true); onlineManager.setOnline(true); });
        await observeOutage();
        first.unmount();
        const second = renderHook(() => useLimenThreads(filter), { wrapper: Wrapper });
        await observeOutage();
        expect(second.result.current.isError).toBe(true);
        expect(fetchMock).toHaveBeenCalledTimes(2);
    });

    it('主路成功而旧路失败时，仍显示主路历史，不反复请求旧路', async () => {
        vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        const primary = { thread_id: 'primary', updated_at: '2026-11-18T00:00:00Z', metadata: { entry: 'floating' } };
        fetchMock.mockImplementation(async (_url: string, init: RequestInit) => {
            const body = JSON.parse(init.body as string);
            return body.metadata?.assistant_id
                ? new Response('unavailable', { status: 503 })
                : new Response(JSON.stringify([primary]), { headers: { 'Content-Type': 'application/json' } });
        });
        const { result } = renderHook(() => useLimenThreads({
            assistantId: 'current', createSource: 'codrive-abee-floating', legacyAssistantIds: ['old'],
        }), { wrapper: Wrapper });
        await observeOutage();
        expect(result.current.isSuccess).toBe(true);
        expect(result.current.data).toEqual([primary]);
        expect(fetchMock).toHaveBeenCalledTimes(2);
    });

    it('显示加载失败，手动重试可在服务恢复后加载历史', async () => {
        render(<LimenThreadListPanel entry="floating" assistantId="current" currentThreadId={null}
            onSelect={() => undefined} onClose={() => undefined} />, { wrapper: Wrapper });
        await observeOutage();
        expect(screen.getByText('会话列表加载失败')).toBeTruthy();
        expect(fetchMock).toHaveBeenCalledTimes(1);
        fetchMock.mockImplementation(async () => new Response(JSON.stringify([{
            thread_id: 'restored', updated_at: '2026-11-18T00:00:00Z', metadata: {}, extracted: { title: '恢复的历史' },
        }]), { headers: { 'Content-Type': 'application/json' } }));
        fireEvent.click(screen.getByRole('button', { name: '重试' }));
        await advance();
        expect(screen.getByText('恢复的历史')).toBeTruthy();
        expect(screen.queryByText('会话列表加载失败')).toBeNull();
        expect(fetchMock).toHaveBeenCalledTimes(2);
        const [url, init] = fetchMock.mock.calls[1] as unknown as [string, RequestInit];
        expect(String(url)).toContain('/api/abee/limen/threads/search');
        expect(init.method).toBe('POST');
        expect(JSON.parse(init.body as string)).toMatchObject({ limit: 50, metadata: { create_source: 'codrive-abee-floating' } });
    });

    it('服务正常时仍自动接回本入口最近历史', async () => {
        useAgentOverlayStore.setState({ open: true });
        fetchMock.mockImplementation(async () => new Response(JSON.stringify([
            { thread_id: 'activity', updated_at: '2026-11-18T02:00:00Z', metadata: { entry: 'activity' } },
            { thread_id: 'floating', updated_at: '2026-11-18T01:00:00Z', metadata: { entry: 'floating' } },
        ]), { headers: { 'Content-Type': 'application/json' } }));
        function CurrentThread() {
            return <span data-testid="scope-thread">{useScopedLimenStore(state => state.threadId)}</span>;
        }
        render(<LimenThreadStreamProvider><CurrentThread /></LimenThreadStreamProvider>, { wrapper: Wrapper });
        await advance();
        await advance();
        await advance();
        expect(screen.getByTestId('scope-thread').textContent).toBe('floating');
        expect(fetchMock).toHaveBeenCalledTimes(1);
    });
});

it('isolates thread and draft across global, A, B, then restores A', async () => {
    function Probe() {
        const navigate = useNavigate();
        const session = useScopedLimenStore(state => state);
        return <>
            <span data-testid="session">{session.threadId}/{session.draft}</span>
            <button onClick={() => navigate('/?spaceId=A')}>space A</button>
            <button onClick={() => navigate('/?spaceId=B')}>space B</button>
            <button onClick={() => { session.setThreadId('thread-A'); session.setDraft('draft-A'); }}>edit</button>
        </>;
    }
    render(<MemoryRouter><LimenThreadStreamProvider><Probe /></LimenThreadStreamProvider></MemoryRouter>, { wrapper: Wrapper });
    await advance();
    fireEvent.click(screen.getByText('space A'));
    fireEvent.click(screen.getByText('edit'));
    fireEvent.click(screen.getByText('space B'));
    expect(screen.getByTestId('session').textContent).toBe('/');
    fireEvent.click(screen.getByText('space A'));
    expect(screen.getByTestId('session').textContent).toBe('thread-A/draft-A');
});
