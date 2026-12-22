import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { ProviderSetupPanel } from './ProviderSetupPanel';
import { environmentReadiness } from '@/views/local-conversation/readiness';
import type { GatewayStatus } from '@/views/local-conversation/api';
import type { SetupSnapshot } from './providerSetupClient';

const api = vi.hoisted(() => ({ post: vi.fn(), userID: 'u1' }));
vi.mock('@gate/gate-ui', async (original) => ({ ...await original<typeof import('@gate/gate-ui')>() }));
vi.mock('@/utils/request', () => ({ request: { post: api.post } }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (state: object) => unknown) => select({ user: { userId: api.userID } }) }));
beforeEach(() => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); api.userID = 'u1'; });
const initial: SetupSnapshot = { provider: 'codex', revision: 0, installation: { state: 'unknown' }, authentication: { state: 'unknown' }, readiness: 'unknown', next_action: 'check', job: null };
function fixture(value: SetupSnapshot) {
    let snapshot = value;
    const mutations: object[] = [];
    api.post.mockResolvedValue({ data: { ticket: 'one-use' } });
    vi.stubGlobal('fetch', vi.fn(async (input: string, init: RequestInit) => {
        if (input.endsWith('/session')) return new Response(JSON.stringify({ data: { token: 'local', expires_at: new Date(Date.now() + 60_000).toISOString() } }));
        if (init.method === 'POST') {
            mutations.push(JSON.parse(String(init.body)));
            if (input.endsWith('/cancel') && snapshot.job) {
                snapshot = { ...snapshot, authentication: { state: 'login_required' }, next_action: 'login', job: { ...snapshot.job, status: 'cancelled', phase: 'completed', revision: snapshot.job.revision + 1 } };
                return new Response(JSON.stringify({ data: snapshot.job }));
            }
            snapshot = { ...initial, job: { id: 'j', provider: 'codex', action: 'prepare', revision: 1, status: 'running', phase: 'downloading' } };
            return new Response(JSON.stringify({ data: snapshot.job }));
        }
        return new Response(JSON.stringify({ data: snapshot }));
    }));
    return { mutations, update: (next: SetupSnapshot) => { snapshot = next; } };
}
test('mount only reads state; duplicate clicks start once; reopen restores active job without new login', async () => {
    const { mutations } = fixture(initial);
    const view = () => <ThemeProvider><ProviderSetupPanel gatewayID="g" provider="codex" onChanged={() => {}} onContinue={() => {}} /></ThemeProvider>;
    const page = render(view());
    const prepare = await screen.findByRole('button', { name: '准备 Codex' });
    await waitFor(() => expect(prepare.hasAttribute('disabled')).toBe(false));
    expect(mutations).toHaveLength(0);
    fireEvent.click(prepare); fireEvent.click(prepare);
    expect(await screen.findByText('正在下载工具…')).toBeTruthy();
    expect(mutations).toHaveLength(1);
    page.unmount(); render(view());
    expect(await screen.findByRole('button', { name: '取消' })).toBeTruthy();
    expect(mutations).toHaveLength(1);
});
test('authentication is separate from installation and continue preserves caller state', async () => {
    fixture({ ...initial, installation: { state: 'installed' }, authentication: { state: 'login_required' }, readiness: 'action_required', next_action: 'login' });
    const resume = vi.fn();
    const page = render(<ThemeProvider><ProviderSetupPanel gatewayID="g" provider="codex" onChanged={() => {}} onContinue={resume} /></ThemeProvider>);
    expect(await screen.findByRole('button', { name: '登录 Codex' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '继续对话' })).toBeNull();
    expect(resume).not.toHaveBeenCalled();
    page.unmount();
    fixture({ ...initial, installation: { state: 'installed' }, authentication: { state: 'authenticated' }, readiness: 'ready' });
    render(<ThemeProvider><ProviderSetupPanel gatewayID="g" provider="codex" onChanged={() => {}} onContinue={resume} /></ThemeProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '继续对话' }));
    expect(resume).toHaveBeenCalledOnce();
});

test('recovering a lost create response permits a new attempt after the recovered job fails', async () => {
    let snapshot: SetupSnapshot = { ...initial, installation: { state: 'installed' }, authentication: { state: 'login_required' }, next_action: 'login' };
    const requests: string[] = [];
    api.post.mockResolvedValue({ data: { ticket: 'once' } });
    vi.stubGlobal('fetch', vi.fn(async (input: string, init: RequestInit) => {
        if (input.endsWith('/session')) return new Response(JSON.stringify({ data: { token: 'local', expires_at: new Date(Date.now() + 60_000).toISOString() } }));
        if (init.method === 'POST') {
            const body = JSON.parse(String(init.body));
            requests.push(body.client_request_id);
            snapshot = { ...snapshot, job: { id: `j${requests.length}`, provider: 'codex', action: 'login', client_request_id: body.client_request_id, status: 'failed', phase: 'completed', revision: 2, error_code: 'login_incomplete' } };
            if (requests.length === 1) throw new TypeError('response lost');
            return new Response(JSON.stringify({ data: snapshot.job }));
        }
        return new Response(JSON.stringify({ data: snapshot }));
    }));
    render(<ThemeProvider><ProviderSetupPanel gatewayID="g" provider="codex" onChanged={() => {}} onContinue={() => {}} /></ThemeProvider>);
    const login = await screen.findByRole('button', { name: '登录 Codex' });
    await waitFor(() => expect(login.hasAttribute('disabled')).toBe(false));
    fireEvent.click(login);
    fireEvent.click(await screen.findByRole('button', { name: '重新读取状态' }));
    const retry = await screen.findByRole('button', { name: '登录 Codex' });
    fireEvent.click(retry);
    await waitFor(() => expect(requests).toHaveLength(2));
    expect(requests[1]).not.toBe(requests[0]);
});
test.each(['unknown', 'login_required', 'expired'])('only enabled explicit auth failures block sending: %s', state => {
    const gateway: GatewayStatus = { gateway_id: 'g', online: true, upgrade_required: false, supports_conversation_ws_v1: true, supports_provider_setup_v1: true, setup_providers: ['codex'], provider_capabilities: [{ provider: 'codex', installed: true, available: true, models: [], version: 'v', model_catalog_source: 'cli', setup: { protocol_version: 1, actions: ['prepare', 'login', 'check'], installation_state: 'installed', authentication_state: state, readiness: 'unknown' } }] };
    expect(environmentReadiness(gateway, true, false, true).ready).toBe(state === 'unknown');
    gateway.setup_providers = [];
    expect(environmentReadiness(gateway, true, false, true).ready).toBe(true);
});

test('tool row installs once, offers login after installation and refreshes readiness after login', async () => {
    let snapshot: SetupSnapshot = { ...initial, provider: 'cursor', installation: { state: 'not_installed' }, next_action: 'prepare' };
    const actions: string[] = [];
    const changed = vi.fn();
    api.post.mockResolvedValue({ data: { ticket: 'one-use' } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
        if (url.endsWith('/session')) return new Response(JSON.stringify({ data: { token: 'local', expires_at: new Date(Date.now() + 60_000).toISOString() } }));
        if (init.method === 'POST') {
            const input = JSON.parse(String(init.body));
            actions.push(input.action);
            const loggedIn = input.action === 'login';
            snapshot = { ...snapshot, installation: { state: 'installed' }, authentication: { state: loggedIn ? 'authenticated' : 'login_required' }, readiness: loggedIn ? 'ready' : 'action_required', next_action: loggedIn ? 'check' : 'login', job: { id: `j${actions.length}`, provider: 'cursor', action: input.action, client_request_id: input.client_request_id, status: 'succeeded', phase: 'completed', revision: actions.length } };
            return new Response(JSON.stringify({ data: snapshot.job }));
        }
        return new Response(JSON.stringify({ data: snapshot }));
    }));
    render(<ThemeProvider><ProviderSetupPanel gatewayID="g" provider="cursor" compact current onChanged={changed} onContinue={vi.fn()} /></ThemeProvider>);
    const install = await screen.findByRole('button', { name: '安装 Cursor CLI' });
    await waitFor(() => expect(install.hasAttribute('disabled')).toBe(false));
    expect(actions).toEqual([]);
    fireEvent.click(install); fireEvent.click(install);
    const login = await screen.findByRole('button', { name: '登录 Cursor CLI' });
    expect(actions).toEqual(['prepare']);
    expect(screen.getByText('已安装 · 需要登录')).toBeTruthy();
    fireEvent.click(login);
    expect(await screen.findByText('已登录 · 可以执行')).toBeTruthy();
    expect(actions).toEqual(['prepare', 'login']);
    expect(api.post).toHaveBeenCalledWith('/api/execution/local-gateway/setup-ticket', { gateway_id: 'g', provider: 'cursor' }, expect.anything());
    await waitFor(() => expect(changed).toHaveBeenCalledTimes(2));
});

test('an installed tool with unknown login state checks auth instead of reinstalling', async () => {
    const { mutations } = fixture(initial);
    render(<ThemeProvider><ProviderSetupPanel gatewayID="g" provider="codex" compact capability={{ provider: 'codex', installed: true, available: true, version: '1', models: [], model_catalog_source: 'cli' }} onChanged={vi.fn()} onContinue={vi.fn()} /></ThemeProvider>);
    const check = await screen.findByRole('button', { name: '检查登录 Codex CLI' });
    await waitFor(() => expect(check.hasAttribute('disabled')).toBe(false));
    expect(screen.getByText('已安装 · 登录状态待确认')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '安装 Codex CLI' })).toBeNull();
    fireEvent.click(check);
    await waitFor(() => expect(mutations).toEqual([expect.objectContaining({ action: 'check' })]));
});

test('tool row restores pending official login and permits cancellation without starting another job', async () => {
    const { mutations } = fixture({ ...initial, provider: 'cursor', installation: { state: 'installed' }, authentication: { state: 'authenticating' }, job: { id: 'waiting', provider: 'cursor', action: 'login', status: 'waiting_user', phase: 'authorizing', revision: 1, authorization: { url: 'https://cursor.com/login?state=fixture' } } });
    render(<ThemeProvider><ProviderSetupPanel gatewayID="g" provider="cursor" compact onChanged={vi.fn()} onContinue={vi.fn()} /></ThemeProvider>);
    expect(await screen.findByRole('link', { name: '浏览器未打开？继续 Cursor 官方登录' })).toBeTruthy();
    expect(mutations).toEqual([]);
    fireEvent.click(screen.getByRole('button', { name: '取消 Cursor 操作' }));
    await waitFor(() => expect(fetch).toHaveBeenCalledWith(expect.stringContaining('/jobs/waiting/cancel'), expect.objectContaining({ method: 'POST' })));
    expect(await screen.findByRole('button', { name: '登录 Cursor CLI' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: '浏览器未打开？继续 Cursor 官方登录' })).toBeNull();
});
