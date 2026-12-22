import { act, fireEvent, render, renderHook, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useLimenThreadStream } from './useLimenThreadStream';
import { useAgentMessageAutoScroll } from '../views/codrive-agent/useAgentMessageAutoScroll';

afterEach(() => { vi.unstubAllGlobals(); window.sessionStorage.clear(); });

function sdkServer({ failedHistory = false, finish = false, fail = false, metadata = false, unavailable = false } = {}) {
    const requests: { method: string; path: string }[] = [];
    let settled = false;
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(input instanceof Request ? input.url : String(input), window.location.origin);
        const method = init?.method ?? 'GET';
        requests.push({ method, path: url.pathname + url.search });
        if (method === 'PATCH') return Response.json({ thread_id: 'thread-1', metadata: {} });
        if (url.pathname.endsWith('/state')) return Response.json({
            values: { messages: settled ? [{ id: 'answer', type: 'ai', content: '附件已读取' }] : [] },
            tasks: failedHistory && !settled ? [{ id: 'old-failed', error: 'FAILED', interrupts: [] }] : [],
            next: [], checkpoint: { thread_id: 'thread-1', checkpoint_id: 'head', checkpoint_ns: '' },
        });
        if (url.pathname.endsWith('/cancel')) { settled = true; return Response.json({ cancel_requested: true, status: 'cancelled' }); }
        if (url.pathname.endsWith('/runs')) return Response.json(settled ? [] : [{
            run_id: 'run-current', thread_id: 'thread-1', status: 'running', created_at: '2026-11-18T12:00:00Z', updated_at: '2026-11-18T12:00:00Z',
        }]);
        if (url.pathname.endsWith('/runs/stream')) {
            if (unavailable) return Response.json({ detail: 'Thread not found' }, { status: 404 });
            return new Response(new ReadableStream({
                start(controller) {
                    const encode = (s: string) => new TextEncoder().encode(s);
                    controller.enqueue(encode('event: metadata\ndata: {"run_id":"run-current"}\n\n'));
                    if (fail) {
                        controller.enqueue(encode('event: error\ndata: {"error":"FAILED","message":"new stream failed"}\n\n'));
                        controller.close();
                    } else if (finish) {
                        settled = true;
                        controller.enqueue(encode('event: values\ndata: {"messages":[{"id":"answer","type":"ai","content":"附件已读取"}]}\n\n'));
                        controller.close();
                    } else init?.signal?.addEventListener('abort', () => controller.error(new DOMException('Aborted', 'AbortError')), { once: true });
                },
            }), { headers: { 'Content-Type': 'text/event-stream', ...(metadata ? { 'Content-Location': '/threads/thread-1/runs/run-current' } : {}) } });
        }
        throw new Error(`Unexpected request ${method} ${url.pathname}`);
    }));
    return requests;
}

it('stops the real SDK locally and cancels the current owned run even when initial response metadata is unavailable', async () => {
    const requests = sdkServer();
    const { result } = renderHook(() => useLimenThreadStream({ threadId: 'thread-1', assistantId: 'abee' }));
    await waitFor(() => expect(requests.some(r => r.path.endsWith('/state'))).toBe(true));
    act(() => result.current.submit('只写验收手册，不调用工具'));
    await waitFor(() => expect(result.current.isLoading).toBe(true));
    await act(async () => { await result.current.stop(); });
    await waitFor(() => expect(result.current.isLoading).toBe(false));
    expect(requests.filter(r => r.path.includes('/cancel'))).toEqual([
        { method: 'POST', path: '/api/abee/limen/threads/thread-1/runs/run-current/cancel?wait=1&action=interrupt' },
    ]);
    expect(requests.filter(r => r.method === 'POST' && r.path.endsWith('/runs/stream'))).toHaveLength(1);
});

it('reattaches a stale failed history head only after the explicit new SDK stream succeeds, without replaying a run', async () => {
    const requests = sdkServer({ failedHistory: true, finish: true, metadata: true });
    const reattach = vi.fn();
    const { result, rerender } = renderHook(({ tid }: { tid: string | null }) => useLimenThreadStream({ threadId: tid, assistantId: 'abee', onStreamDesynced: reattach }), { initialProps: { tid: 'thread-1' as string | null } });
    await waitFor(() => expect(result.current.error).toBe('FAILED'));
    act(() => result.current.submit('只读附件后请继续回答'));
    await waitFor(() => expect(result.current.messages.some(m => m.content === '附件已读取')).toBe(true));
    expect(result.current.error).toBeUndefined();
    await waitFor(() => expect(reattach).toHaveBeenCalledTimes(1));
    expect(requests.filter(r => r.method === 'POST' && r.path.endsWith('/runs/stream'))).toHaveLength(1);
    expect(requests.filter(r => r.path.endsWith('/state'))).toHaveLength(1);
    // The existing provider detaches/re-attaches the same thread; only its read state refreshes.
    rerender({ tid: null });
    await act(async () => { await Promise.resolve(); });
    rerender({ tid: 'thread-1' });
    await waitFor(() => expect(result.current.error).toBeUndefined());
    await waitFor(() => expect(result.current.messages.some(m => m.content === '附件已读取')).toBe(true));
    expect(requests.filter(r => r.method === 'POST' && r.path.endsWith('/runs/stream'))).toHaveLength(1);
});

it('hides the failed history card during the new stream and preserves explicit cancellation', async () => {
    sdkServer({ failedHistory: true });
    const { result } = renderHook(() => useLimenThreadStream({ threadId: 'thread-1', assistantId: 'abee' }));
    await waitFor(() => expect(result.current.error).toBe('FAILED'));
    act(() => result.current.submit('继续读取上轮附件'));
    await waitFor(() => expect(result.current.isLoading).toBe(true));
    expect(result.current.error).toBeUndefined();
    await act(async () => { await result.current.stop(); });
    expect(result.current.error).toBeUndefined();
});

it('shows a failure received from the new stream even after dismissing an old failure', async () => {
    sdkServer({ failedHistory: true, fail: true, metadata: true });
    const { result } = renderHook(() => useLimenThreadStream({ threadId: 'thread-1', assistantId: 'abee' }));
    await waitFor(() => expect(result.current.error).toBe('FAILED'));
    act(() => result.current.submit('继续读取上轮附件'));
    await waitFor(() => expect(result.current.error).toMatchObject({ message: 'new stream failed' }));
});

it('positions the first restored messages when a thread ID arrived before its history', () => {
    function List({ threadId, loaded }: { threadId: string; loaded: boolean }) {
        const { viewportRef, contentRef, onScroll } = useAgentMessageAutoScroll(false, threadId, loaded);
        return <div ref={viewportRef} onScroll={onScroll} aria-label="消息列表"><div ref={contentRef}>{loaded && '历史消息'}</div></div>;
    }
    const { getByLabelText, rerender } = render(<List threadId="original" loaded={false} />);
    const viewport = getByLabelText('消息列表');
    Object.defineProperties(viewport, { scrollHeight: { value: 2000 }, clientHeight: { value: 300 } });
    fireEvent.scroll(viewport);
    rerender(<List threadId="original" loaded />);
    expect(viewport.scrollTop).toBe(2000);
    viewport.scrollTop = 400;
    fireEvent.scroll(viewport);
    rerender(<List threadId="original" loaded />);
    expect(viewport.scrollTop).toBe(400);
    rerender(<List threadId="other" loaded />);
    expect(viewport.scrollTop).toBe(2000);
});

it('keeps normal successful streaming on the existing SDK path without a history reload or cancellation', async () => {
    const requests = sdkServer({ finish: true, metadata: true });
    const reattach = vi.fn();
    const { result } = renderHook(() => useLimenThreadStream({ threadId: 'thread-1', assistantId: 'abee', onStreamDesynced: reattach }));
    await waitFor(() => expect(requests.some(r => r.path.endsWith('/state'))).toBe(true));
    act(() => result.current.submit('只生成文字'));
    await waitFor(() => expect(result.current.messages.some(m => m.content === '附件已读取')).toBe(true));
    expect(reattach).not.toHaveBeenCalled();
    expect(requests.some(r => r.path.includes('/cancel'))).toBe(false);
});

it('shows an unavailable thread without replay or lookup of another run when submit returns 404 before creation', async () => {
    const requests = sdkServer({ unavailable: true });
    const { result } = renderHook(() => useLimenThreadStream({ threadId: 'thread-1', assistantId: 'abee' }));
    act(() => result.current.submit('仅生成预览'));
    await waitFor(() => expect(result.current.error).toMatchObject({ name: 'ThreadUnavailable' }));
    await act(() => result.current.retry());
    expect(requests.filter(request => request.path.endsWith('/runs/stream'))).toHaveLength(1);
    expect(requests.filter(request => request.path.includes('/runs?'))).toHaveLength(0);
});
