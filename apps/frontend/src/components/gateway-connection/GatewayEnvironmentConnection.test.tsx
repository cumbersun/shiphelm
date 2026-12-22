import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { GatewayEnvironmentConnection } from './GatewayEnvironmentConnection';
import { useGatewayEnvironment } from './useGatewayEnvironment';
const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: Object.assign((select: (s: unknown) => unknown) => select({ user: { userId: 'user-1' } }), { getState: () => ({ user: { userId: 'user-1' } }) }) }));
vi.mock('@gate/gate-ui', () => ({ Tooltip: ({ children }: any) => children, Button: ({ children, type: _type, size: _size, ...props }: any) => <button {...props}>{children}</button> }));
vi.mock('@/ui', () => ({ InlineLoading: () => <span>加载中</span> }));
const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: ['http://localhost:5173'] };
function View({ connected }: { connected: () => void }) { const control = useGatewayEnvironment(true, connected); return <GatewayEnvironmentConnection control={control} />; }
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });

test.each([false, true])('one click binds and switches automatically; target already bound=%s', async bound => {
    let requested = false;
    let polls = 0;
    const connected = vi.fn();
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config' ? { environment: target } : { gateway_id: requested || bound ? 'device-local' : undefined, online: requested } }));
    api.post.mockResolvedValue({ data: { install_token: 'once', backend_url: target.backend_url, gateway_id: bound ? 'device-local' : '' } });
    const fetch = vi.fn(async (_url: string, options?: RequestInit) => {
        if (options?.method === 'POST') { requested = true; return new Response(JSON.stringify({ code: 200, data: { task_id: 'switch-1', action: 'switch_environment', status: 'running', stage: 'binding', backend_url: target.backend_url } })); }
        polls++;
        return new Response(JSON.stringify({ code: 200, data: { protocol: 1, nonce: 'nonce', backend_url: requested ? target.backend_url : 'http://gate-aicp.test.halftrust.xyz', target,
            job: requested ? { task_id: 'switch-1', action: 'switch_environment', status: 'success', stage: 'completed', gateway_id: 'device-local', backend_url: target.backend_url } : undefined } }));
    });
    vi.stubGlobal('fetch', fetch);
    render(<View connected={connected} />);
    const button = await screen.findByRole('button', { name: '授权连接' });
    await waitFor(() => expect(button.hasAttribute('disabled')).toBe(false));
    fireEvent.click(button);
    await screen.findByText('正在验证并保存当前账号的连接…');
    await waitFor(() => expect(connected).toHaveBeenCalledTimes(1), { timeout: 5000 });
    expect(screen.getByText('授权连接成功，Codrive 已可使用本机工具。')).toBeTruthy();
    expect(api.post).toHaveBeenCalledTimes(1);
    const calls = fetch.mock.calls.filter(([, options]) => options?.method === 'POST');
    expect(calls).toHaveLength(1);
    expect(JSON.parse(String(calls[0][1]?.body))).toEqual({ action: 'switch_environment', backend: target.backend_url, token: 'once', gateway_id: bound ? 'device-local' : '' });
    expect(polls).toBeGreaterThan(1);
});

test('token failure preserves environment and offers retry without submitting local mutation', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config' ? { environment: target } : { online: false } }));
    api.post.mockRejectedValue(new Error('登录已过期'));
    const fetch = vi.fn(async () => new Response(JSON.stringify({ code: 200, data: { protocol: 1, nonce: 'nonce', backend_url: 'http://gate-aicp.test.halftrust.xyz', target } })));
    vi.stubGlobal('fetch', fetch);
    render(<View connected={vi.fn()} />);
    const button = await screen.findByRole('button', { name: '授权连接' });
    await waitFor(() => expect(button.hasAttribute('disabled')).toBe(false)); fireEvent.click(button);
    expect((await screen.findByRole('alert')).textContent).toContain('登录已过期');
    expect(api.post).toHaveBeenCalledTimes(1);
});


test.each([
    'http://127.0.0.1:9580',
    'http://localhost:9580/',
    'http://gate-aicp.test.halftrust.xyz',
    'http://gate-codriver-pre.fulltrust.link/',
    'http://gate-codriver.fulltrust.link',
    'https://custom.example.com',
])('authorization copy is consistent for backend %s', async (backend) => {
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config' ? { environment: target } : { online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: { protocol: 1, nonce: 'nonce', backend_url: backend, target } }))));
    const view = render(<View connected={vi.fn()} />);
    await waitFor(() => expect(view.container.querySelector('.gateway-caption')?.textContent).toBe('点击下方的「授权连接」，授权 Codrive 使用本地 AI 工具执行任务。'));
    expect(view.container.textContent).not.toContain(backend);
});
