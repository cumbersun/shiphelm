import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import { GatewayProxyPanel, GatewaySetupModal } from '../GatewayProxyPanel';
import { useGatewayStatusQuery } from '@/api/gatewayApi';

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get: api.get, post: api.post } }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: Object.assign((selector: (value: object) => unknown) => selector({ user: { userId: 'poll-test' } }), { getState: () => ({ user: { userId: 'poll-test' } }) }) }));
vi.mock('@gate/gate-ui', async original => ({ ...await original<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));

function QueryProbe() {
    const query = useGatewayStatusQuery('http://127.0.0.1:18082');
    return <output data-testid="query-state">{query.status}:{query.fetchStatus}</output>;
}

let client: QueryClient;
const pending: Array<{ resolve: (value: Response) => void; reject: (reason: Error) => void }> = [];
beforeEach(() => {
    client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
    api.get.mockResolvedValue({ data: { install_command: 'install-demo' } });
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
    vi.stubGlobal('fetch', vi.fn((url: string) => url.includes('/cli-status/')
        ? Promise.resolve(new Response(JSON.stringify({ data: { provider: url.split('/').pop(), installed: false } })))
        : new Promise<Response>((resolve, reject) => pending.push({ resolve, reject }))));
});
afterEach(() => { cleanup(); client.clear(); pending.length = 0; vi.unstubAllGlobals(); vi.clearAllMocks(); });

test('failed background checks preserve menu state, command and focus; recovery still advances', async () => {
    render(<QueryClientProvider client={client}><ThemeProvider><QueryProbe /><GatewayProxyPanel /><GatewaySetupModal open onClose={() => {}} /></ThemeProvider></QueryClientProvider>);
    expect(await screen.findByText('正在检查本机连接…')).toBeTruthy();
    await waitFor(() => expect(pending.length).toBe(1));
    await act(async () => { pending.shift()!.reject(new Error('offline')); });
    const command = await screen.findByRole('button', { name: '复制安装提示词' });
    await expireAutomaticWindow();
    const recheck = screen.getByRole('button', { name: '重新检测' });
    recheck.focus();
    for (let attempt = 0; attempt < 3; attempt++) {
        // Use the real Query observer/refetch lifecycle; only the HTTP boundary is fake.
        act(() => { void client.refetchQueries({ queryKey: ['gateway', 'status'] }); });
        await waitFor(() => expect(pending.length).toBe(1));
        await waitFor(() => expect(screen.getByTestId('query-state').textContent).toBe('pending:fetching'));
        expect(screen.queryByText('正在检查本机连接…')).toBeNull();
        expect(screen.getByText('未配置')).toBeTruthy();
        expect(screen.getByRole('button', { name: '复制安装提示词' })).toBe(command);
        expect(document.activeElement).toBe(recheck);
        await act(async () => { pending.shift()!.reject(new Error('offline')); });
        await waitFor(() => expect(client.isFetching({ queryKey: ['gateway', 'status'] })).toBe(0));
    }
    expect(api.get).toHaveBeenCalledTimes(3); // Configuration query + command, neither remounted on polls.
    fireEvent.click(recheck);
    expect(screen.queryByText('正在自动检测…')).toBeNull();
    expect(screen.getByRole('button', { name: '复制安装提示词' })).toBe(command);
    await waitFor(() => expect(pending.length).toBe(1));
    await act(async () => { pending.shift()!.resolve(new Response(JSON.stringify({ enabled: true, platforms: [{ name: 'codex', status: 'installed', mode: 'cli' }] }), { status: 200 })); });
    expect(await screen.findByRole('button', { name: '查看配置' })).toBeTruthy();
    expect(await screen.findByRole('button', { name: '完成' })).toBeTruthy();
    expect(screen.queryByText('install-demo')).toBeNull();
}, 20000);

test('connection menu reports manual refresh and does not treat cached data as a successful retry', async () => {
    render(<QueryClientProvider client={client}><ThemeProvider><GatewayProxyPanel /></ThemeProvider></QueryClientProvider>);
    const status = { enabled: true, platforms: [{ name: 'codex', status: 'installed', mode: 'cli' }] };
    await waitFor(() => expect(pending.length).toBe(1));
    await act(async () => { pending.shift()!.resolve(new Response(JSON.stringify(status), { status: 200 })); });
    await screen.findByRole('button', { name: '查看配置' });
    const manage = screen.getByRole('button', { name: '连接管理' });
    expect(manage.parentElement).toBe(screen.getByRole('button', { name: '查看配置' }).parentElement);
    expect(manage.closest('.gateway-menu-heading')).toBeNull();
    expect(manage.getAttribute('title')).toBe('连接管理');
    fireEvent.click(manage);
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    const busy = screen.getByRole('button', { name: '检测中…' });
    expect(busy.hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('正在检查本机服务和工具，请稍候…')).toBeTruthy();
    fireEvent.click(busy);
    await waitFor(() => expect(pending.length).toBe(1));
    await act(async () => { pending.shift()!.resolve(new Response(JSON.stringify(status), { status: 200 })); });
    await screen.findByText('本机连接正常。');
    expect(screen.getByText(/检测完成 ·/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await waitFor(() => expect(pending.length).toBe(1));
    await act(async () => { pending.shift()!.reject(new Error('offline')); });
    await screen.findByText('暂未连接本机服务，请检查服务是否启动及浏览器的本地网络权限。');
    expect(screen.queryByText('本机连接正常。')).toBeNull();
    expect(screen.getByRole('button', { name: '重新检测' }).hasAttribute('disabled')).toBe(false);
});


test.each([false, true])('sidebar has one configuration entry and handles switching inside the dialog; normal status reachable=%s', async statusReachable => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: ['http://localhost:5173'] };
    const status = { enabled: true, gateway_version: '1.0.0', platforms: [{ name: 'codex', mode: 'cli', status: 'installed' }] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target, install_command: 'install-demo' } : { gateway_id: 'device', online: false } }));
    api.post.mockResolvedValue({ data: { install_token: 'fixture-token', backend_url: target.backend_url, gateway_id: 'device' } });
    const localFetch = vi.fn(async (url: string, init?: RequestInit) => {
        if (url.endsWith('/api/gateway/environment')) return new Response(JSON.stringify({ code: 200, data: init?.method === 'POST'
            ? { task_id: 'switch', action: 'switch_environment', status: 'running', stage: 'binding', backend_url: target.backend_url }
            : { protocol: 1, nonce: 'fixture-nonce', backend_url: 'http://gate-codriver-pre.fulltrust.link', target } }));
        return statusReachable ? new Response(JSON.stringify(status)) : new Response('{}', { status: 403 });
    });
    vi.stubGlobal('fetch', localFetch);
    render(<QueryClientProvider client={client}><ThemeProvider><GatewayProxyPanel /></ThemeProvider></QueryClientProvider>);
    const configure = await screen.findByRole('button', { name: statusReachable ? '查看配置' : '授权连接' });
    await waitFor(() => expect(configure.hasAttribute('disabled')).toBe(false));
    expect(screen.queryByRole('region', { name: '授权连接' })).toBeNull();
    fireEvent.click(configure);
    const switchButton = within(await screen.findByRole('region', { name: '授权连接' })).getByRole('button', { name: '授权连接' });
    expect(screen.getByText('点击下方的「授权连接」，授权 Codrive 使用本地 AI 工具执行任务。')).toBeTruthy();
    expect(screen.getByText('授权连接', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(screen.queryByRole('button', { name: '复制安装提示词' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
    expect(screen.queryByText(/可选/)).toBeNull();
    fireEvent.keyDown(document.body, { key: 'Escape' });
    await waitFor(() => expect(switchButton.isConnected).toBe(false));
    fireEvent.click(configure);
    fireEvent.click(await screen.findByRole('button', { name: '授权连接' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/local-gateway/install-token?switch_environment=1', {}, { skipErrorToast: true }));
    await waitFor(() => expect(localFetch).toHaveBeenCalledWith(expect.stringContaining('/api/gateway/environment'), expect.objectContaining({
        method: 'POST', body: JSON.stringify({ action: 'switch_environment', backend: target.backend_url, token: 'fixture-token', gateway_id: 'device' }),
    })));
});

test('sidebar update stays in step one during restart and advances after the target version returns', async () => {
    let version = '0.4.11';
    let offline = false;
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.4.12' } });
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
        if (!url.endsWith('/api/gateway/status')) return new Response('{}', { status: 404 });
        if (offline) throw new Error('restarting');
        return new Response(JSON.stringify({ enabled: true, gateway_version: version, latest_version: '0.4.12',
            warn_message: version === '0.4.11' ? '建议升级' : '',
            platforms: [{ name: 'codex', mode: 'cli', status: 'installed' }] }));
    }));
    render(<QueryClientProvider client={client}><ThemeProvider><GatewayProxyPanel /></ThemeProvider></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '更新 Codrive CLI' }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    expect(screen.getByRole('navigation', { name: '配置进度' }).textContent).toContain('授权连接');
    expect(screen.getByText('环境配置', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    fireEvent.mouseEnter(screen.getByRole('button', { name: '更新说明' }));
    expect((await screen.findByRole('tooltip')).textContent).toContain('更新会保留配置和账号连接');
    offline = true;
    await expireAutomaticWindow();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await screen.findByText(/当前版本：未检测到/);
    expect(screen.getByRole('heading', { name: '更新 Codrive CLI' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '复制安装提示词' })).toBeNull();
    offline = false;
    version = '0.4.12';
    await expireAutomaticWindow();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await screen.findByRole('button', { name: '完成' });
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
}, 20000);

async function expireAutomaticWindow() {
    const now = vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 60_000);
    try {
        await screen.findByRole('button', { name: '重新检测' }, { timeout: 6500 });
    } finally { now.mockRestore(); }
}

test('sidebar open update notices a withdrawn latest version on its automatic check', async () => {
    let latest = '0.4.12';
    api.get.mockImplementation(async () => ({ data: { install_command: 'install-demo', latest_version: latest } }));
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/api/gateway/status')
        ? new Response(JSON.stringify({ enabled: true, gateway_version: '0.4.11', latest_version: latest,
            warn_message: latest === '0.4.12' ? '建议升级' : '', platforms: [{ name: 'codex', mode: 'cli', status: 'installed' }] }))
        : new Response('{}', { status: 404 })));
    render(<QueryClientProvider client={client}><ThemeProvider><GatewayProxyPanel /></ThemeProvider></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '更新 Codrive CLI' }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    latest = '0.4.11';
    await screen.findByRole('button', { name: '完成' }, { timeout: 6500 });
    expect(api.post).not.toHaveBeenCalled();
}, 10000);

test('sidebar account step synchronizes recommendation appearance, withdrawal and completed update', async () => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    let latest = '0.4.11';
    let installed = '0.4.11';
    let cachedLatest = '0.4.11';
    api.get.mockImplementation(async (url: string) => url === '/api/gateway/config'
        ? { data: { environment: target, install_command: 'install-demo', latest_version: latest } } : { data: { online: false } });
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify({ code: 200, data:
        url.endsWith('/api/gateway/environment') ? { protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target }
        : url.endsWith('/api/gateway/status') ? { enabled: true, gateway_version: installed, latest_version: cachedLatest, platforms: [{ name: 'codex', mode: 'cli', status: 'installed' }] }
        : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' }
    }))));
    render(<QueryClientProvider client={client}><ThemeProvider><GatewayProxyPanel /></ThemeProvider></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '查看配置' }));
    const bind = await screen.findByRole('button', { name: '授权连接' });
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    latest = '0.4.12';
    await screen.findByText('有新版本可用 · 0.4.11 → 0.4.12', {}, { timeout: 6500 });
    expect(bind.hasAttribute('disabled')).toBe(false);
    cachedLatest = '0.4.12';
    latest = '0.4.11';
    await waitFor(() => expect(screen.queryByText(/有新版本可用/)).toBeNull(), { timeout: 6500 });
    expect(screen.getByRole('button', { name: '授权连接' })).toBe(bind);
    latest = '0.4.12';
    await screen.findByText('有新版本可用 · 0.4.11 → 0.4.12', {}, { timeout: 6500 });
    fireEvent.click(document.querySelector('.gateway-update-suggestion button')!);
    await screen.findByRole('button', { name: '复制更新提示词' });
    installed = '0.4.12';
    await screen.findByRole('button', { name: '授权连接' }, { timeout: 6500 });
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    expect(screen.getByText('授权连接', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(api.post).not.toHaveBeenCalled();
}, 35000);

test('sidebar cached installation offers reinstall when the local executable was deleted', async () => {
    const status = { enabled: true, gateway_version: '0.5.0', platforms: [{ name: 'codex', mode: 'cli', status: 'installed' }] };
    client.setQueryData(['gateway', 'status', 'http://127.0.0.1:18082'], status);
    let offline = true;
    vi.stubGlobal('fetch', vi.fn(async () => {
        if (offline) throw new Error('removed executable');
        return new Response(JSON.stringify(status));
    }));
    render(<QueryClientProvider client={client}><ThemeProvider><GatewayProxyPanel /></ThemeProvider></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '配置连接' }));
    await screen.findByText('安装 Codrive CLI，让 Codrive 能使用本机的 AI 工具完成任务。您可以使用以下两种方式安装。');
    fireEvent.click(screen.getByRole('button', { name: '查看常用命令' }));
    await screen.findByRole('heading', { name: '常用命令' });
    fireEvent.click(screen.getByRole('button', { name: '返回连接配置' }));
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(screen.getByText('安装 Codrive CLI，让 Codrive 能使用本机的 AI 工具完成任务。您可以使用以下两种方式安装。')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    offline = false;
    await act(async () => { await client.refetchQueries({ queryKey: ['gateway', 'status'] }); });
    await screen.findByRole('button', { name: '完成' });
    expect(screen.queryByRole('button', { name: '复制安装提示词' })).toBeNull();
});
