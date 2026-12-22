import { afterEach, expect, it, vi } from 'vitest';
import { fetchLocalGateway, streamGatewayChat } from '@/api/gatewayApi';

vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: { getState: () => ({ user: { userId: 'user-1' } }) } }));
vi.mock('@/utils/request', () => ({ request: {} }));
afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); });

const gateway = 'http://127.0.0.1:18082';
const nonce = 'a'.repeat(64);
const handshake = () => new Response(JSON.stringify({ code: 200, data: { protocol: 1, nonce } }));

it.each([
    ['/api/chat', 'POST'], ['/api/usage', 'GET'], ['/api/usage/claude/login', 'POST'],
    ['/api/launch', 'POST'], ['/api/fs/ls', 'POST'], ['/api/workspace', 'POST'], ['/api/gateway/enable', 'PUT'],
    ['/api/launch?task_id=task-1', 'post'], ['/api/workspace?card_id=card-1', 'PoSt'],
])('authenticates %s before sending its %s request', async (path, method) => {
    const fetcher = vi.fn().mockResolvedValueOnce(handshake())
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 200, data: { ok: true } })));
    vi.stubGlobal('fetch', fetcher);
    await expect(fetchLocalGateway(gateway, path, { method, credentials: 'include', redirect: 'follow' })).resolves.toEqual({ ok: true });
    expect(fetcher.mock.calls[0][0]).toBe(`${gateway}/api/gateway/maintenance`);
    expect(fetcher.mock.calls[1][0]).toBe(`${gateway}${path}`);
    expect(fetcher.mock.calls[1][1]).toMatchObject({
        method, credentials: 'omit', redirect: 'error', cache: 'no-store',
        headers: { Authorization: `Bearer ${nonce}`, 'X-User-Id': 'user-1' },
    });
});

it.each<[string, string | undefined]>([
    ['/api/launch?task_id=task-1', undefined], ['/api/launch?task_id=task-1', 'GET'],
    ['/api/launch?task_id=task-1', 'get'], ['/api/launch?task_id=task-1', 'GeT'],
    ['/api/workspace?card_id=card-1', undefined], ['/api/workspace?card_id=card-1', 'GET'],
    ['/api/workspace?card_id=card-1', 'get'], ['/api/workspace?card_id=card-1', 'GeT'],
])('reads %s with method %s without a nonce or handshake', async (path, method) => {
    const fetcher = vi.fn().mockResolvedValue(new Response(JSON.stringify({ code: 200, data: { ok: true } })));
    vi.stubGlobal('fetch', fetcher);
    await expect(fetchLocalGateway(gateway, path, { method })).resolves.toEqual({ ok: true });
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(fetcher.mock.calls[0][0]).toBe(`${gateway}${path}`);
    expect(fetcher.mock.calls[0][1].headers).toEqual({ 'Content-Type': 'application/json', 'X-User-Id': 'user-1' });
});

it('authenticates usage when the request omits method and defaults to GET', async () => {
    const fetcher = vi.fn().mockResolvedValueOnce(handshake())
        .mockResolvedValueOnce(new Response(JSON.stringify({ code: 200, data: { ok: true } })));
    vi.stubGlobal('fetch', fetcher);
    await expect(fetchLocalGateway(gateway, '/api/usage')).resolves.toEqual({ ok: true });
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect(fetcher.mock.calls[0][0]).toBe(`${gateway}/api/gateway/maintenance`);
    expect(fetcher.mock.calls[1][1].headers.Authorization).toBe(`Bearer ${nonce}`);
});

it.each([403, 404, 503])('never sends a legacy action when the handshake returns %d', async (status) => {
    const fetcher = vi.fn().mockResolvedValue(new Response('{}', { status }));
    vi.stubGlobal('fetch', fetcher);
    await expect(fetchLocalGateway(gateway, '/api/launch', { method: 'POST' })).rejects.toThrow('无法验证本机连接');
    expect(fetcher).toHaveBeenCalledTimes(1);
});

it('protects SSE chat and keeps its event decoding', async () => {
    const fetcher = vi.fn().mockResolvedValueOnce(handshake()).mockResolvedValueOnce(new Response(
        'data: {"type":"delta","text":"hello"}\n\ndata: {"type":"done","text":"hello"}\n\n',
    ));
    vi.stubGlobal('fetch', fetcher);
    const events = [];
    for await (const event of streamGatewayChat(gateway, [{ role: 'user', content: 'test' }])) events.push(event);
    expect(events).toEqual([{ type: 'delta', text: 'hello' }, { type: 'done', text: 'hello' }]);
    expect(fetcher.mock.calls[1][1]).toMatchObject({ headers: { Authorization: `Bearer ${nonce}` }, redirect: 'error', credentials: 'omit' });
});

it('does not send chat content if the nonce is missing', async () => {
    const fetcher = vi.fn().mockResolvedValue(new Response(JSON.stringify({ code: 200, data: { protocol: 1 } })));
    vi.stubGlobal('fetch', fetcher);
    const stream = streamGatewayChat(gateway, [{ role: 'user', content: 'private prompt' }]);
    await expect(stream.next()).rejects.toThrow('有效连接凭据');
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(fetcher.mock.calls[0][1].body).toBeUndefined();
});

function pendingHandshake() {
    return vi.fn((_url: string, init: RequestInit) => new Promise<Response>((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => reject(init.signal?.reason), { once: true });
    }));
}

it('cancels the handshake and never starts the action after caller cancellation', async () => {
    const fetcher = pendingHandshake();
    vi.stubGlobal('fetch', fetcher);
    const controller = new AbortController();
    const action = fetchLocalGateway(gateway, '/api/launch', { method: 'POST', signal: controller.signal });
    const rejected = expect(action).rejects.toMatchObject({ name: 'AbortError' });
    controller.abort();
    await rejected;
    expect(fetcher).toHaveBeenCalledTimes(1);
});

it('does not send even a handshake when already cancelled', async () => {
    const fetcher = vi.fn();
    vi.stubGlobal('fetch', fetcher);
    const controller = new AbortController();
    controller.abort();
    await expect(fetchLocalGateway(gateway, '/api/fs/ls', { method: 'POST', signal: controller.signal })).rejects.toMatchObject({ name: 'AbortError' });
    expect(fetcher).not.toHaveBeenCalled();
});

it('keeps the request deadline active throughout the handshake', async () => {
    vi.useFakeTimers();
    const fetcher = pendingHandshake();
    vi.stubGlobal('fetch', fetcher);
    const action = fetchLocalGateway(gateway, '/api/launch', { method: 'POST' }, 50);
    const rejected = expect(action).rejects.toThrow('本地代理连接超时');
    await vi.advanceTimersByTimeAsync(50);
    await rejected;
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
});

it('bounds the SSE handshake even without a caller signal', async () => {
    vi.useFakeTimers();
    const fetcher = pendingHandshake();
    vi.stubGlobal('fetch', fetcher);
    const chat = streamGatewayChat(gateway, [{ role: 'user', content: 'test' }]);
    const rejected = expect(chat.next()).rejects.toMatchObject({ name: 'AbortError' });
    await vi.advanceTimersByTimeAsync(5000);
    await rejected;
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
});

it('preserves cancellation while reading a successful business response body', async () => {
    let readingBody = false;
    const fetcher = vi.fn().mockResolvedValueOnce(handshake()).mockImplementationOnce((_url: string, init: RequestInit) => {
        const response = new Response('{}');
        vi.spyOn(response, 'json').mockImplementation(() => new Promise((_resolve, reject) => {
            readingBody = true;
            init.signal?.addEventListener('abort', () => reject(init.signal?.reason), { once: true });
        }));
        return Promise.resolve(response);
    });
    vi.stubGlobal('fetch', fetcher);
    const controller = new AbortController();
    const action = fetchLocalGateway(gateway, '/api/launch', { method: 'POST', signal: controller.signal });
    const rejected = expect(action).rejects.toMatchObject({ name: 'AbortError' });
    await vi.waitFor(() => expect(readingBody).toBe(true));
    controller.abort();
    await rejected;
});

it('does not apply the handshake deadline to an established chat stream', async () => {
    vi.useFakeTimers();
    let output!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({ start(controller) { output = controller; } });
    const fetcher = vi.fn().mockResolvedValueOnce(handshake()).mockResolvedValueOnce(new Response(body));
    vi.stubGlobal('fetch', fetcher);
    let finished = false;
    const events: unknown[] = [];
    const reading = (async () => {
        for await (const event of streamGatewayChat(gateway, [{ role: 'user', content: 'test' }])) events.push(event);
        finished = true;
    })();
    await vi.advanceTimersByTimeAsync(0);
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect(vi.getTimerCount()).toBe(0);
    await vi.advanceTimersByTimeAsync(6000);
    expect(finished).toBe(false);
    output.enqueue(new TextEncoder().encode('data: {"type":"done","text":"complete"}\n\n'));
    output.close();
    await reading;
    expect(events).toEqual([{ type: 'done', text: 'complete' }]);
});
