import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ThemeProvider, showNotification } from '@gate/gate-ui';
import { GatewayConnectionDialog, type GatewayConnectionDialogProps } from './GatewayConnectionDialog';
import { GatewayCommand, GeneratedGatewayCommand } from './GatewayCommand';
import { connectionStage, type ConnectionSnapshot } from './connectionState';

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), copy: vi.fn(), userID: 'u1' }));
vi.mock('@/utils/request', () => ({ request: { get: api.get, post: api.post } }));
vi.mock('@/utils/clipboard', () => ({ copyText: api.copy }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: Object.assign((selector: (value: object) => unknown) => selector({ user: { userId: api.userID, username: '测试用户' } }), { getState: () => ({ user: { userId: api.userID } }) }) }));
vi.mock('@gate/gate-ui', async (original) => ({ ...await original<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));
const local = { enabled: true, gateway_version: '0.5.0', platforms: [{ name: 'codex', status: 'installed', mode: 'cli' }] };
const gateway = { gateway_id: 'device', online: true, supports_conversation_ws_v1: true, upgrade_required: false, provider_capabilities: [{ provider: 'codex', available: true, installed: true, models: [], version: '1', model_catalog_source: 'cli' }] };
const base: GatewayConnectionDialogProps = { entry: 'execution', open: true, onClose: vi.fn(), onRecheck: vi.fn(), checked: true, localOnline: false };

test('tools step exposes installation and native login actions independently for all enabled providers', async () => {
    const capabilities = ['codex', 'cursor', 'claude'].map(provider => ({ provider, installed: provider === 'codex', available: provider === 'codex', version: provider === 'codex' ? '1' : '', models: [], model_catalog_source: 'cli', setup: { protocol_version: 1, actions: ['prepare', 'login', 'check'], installation_state: provider === 'codex' ? 'installed' : 'not_installed', authentication_state: provider === 'codex' ? 'authenticated' : 'unknown', readiness: provider === 'codex' ? 'ready' : 'action_required' } }));
    const enabledGateway = { ...gateway, supports_provider_setup_v1: true, setup_providers: ['codex', 'cursor', 'claude'], provider_capabilities: capabilities };
    const mutations: { provider: string; action: string }[] = [];
    const snapshots = Object.fromEntries(capabilities.map(cap => [cap.provider, { provider: cap.provider, revision: 0, installation: { state: cap.setup.installation_state }, authentication: { state: cap.setup.authentication_state }, readiness: cap.setup.readiness, next_action: cap.installed ? 'check' : 'prepare', job: null as object | null }]));
    api.post.mockResolvedValue({ data: { ticket: 'once' } });
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
        if (url.endsWith('/session')) return new Response(JSON.stringify({ data: { token: 'local', expires_at: new Date(Date.now() + 60_000).toISOString() } }));
        const provider = url.match(/\/providers\/(codex|cursor|claude)/)?.[1];
        if (!provider) return new Response('{}', { status: 404 });
        if (init?.method === 'POST') {
            const input = JSON.parse(String(init.body));
            mutations.push({ provider, action: input.action });
            snapshots[provider] = { ...snapshots[provider], installation: { state: 'installed' }, authentication: { state: 'login_required' }, readiness: 'action_required', next_action: 'login', job: { id: 'installed', provider, action: input.action, client_request_id: input.client_request_id, revision: 1, status: 'succeeded', phase: 'completed' } };
            return new Response(JSON.stringify({ data: snapshots[provider].job }));
        }
        return new Response(JSON.stringify({ data: snapshots[provider] }));
    }));
    const recheck = vi.fn();
    render(view({ gateway: enabledGateway, localStatus: local, localOnline: true, provider: 'cursor', onRecheck: recheck }));
    expect(screen.getByText('选择你要使用的 AI 工具，完成安装并登录后，Codrive 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。')).toBeTruthy();
    const cursor = screen.getByRole('region', { name: 'Cursor CLI' });
    const install = await within(cursor).findByRole('button', { name: '安装 Cursor CLI' });
    await waitFor(() => expect(install.hasAttribute('disabled')).toBe(false));
    expect(screen.getByRole('button', { name: '安装 Claude Code CLI' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '安装 Codex CLI' })).toBeNull();
    expect(mutations).toEqual([]);
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(install);
    expect(await within(cursor).findByRole('button', { name: '登录 Cursor CLI' })).toBeTruthy();
    expect(mutations).toEqual([{ provider: 'cursor', action: 'prepare' }]);
    await waitFor(() => expect(recheck).toHaveBeenCalledOnce());
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(true);
});

test.each(['setup', 'commands', 'service', 'update'] as const)('opening %s ignores historical maintenance results', async initialView => {
    for (const status of ['success', 'failed'] as const) {
        const recheck = vi.fn();
        const fetch = vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
            protocol: 1, nonce: 'nonce', autostart: false, autostart_supported: true,
            job: { task_id: 'historical', action: 'restart', status, stage: 'completed', error: '历史操作失败' },
        } })));
        vi.stubGlobal('fetch', fetch);
        render(view({ localStatus: { ...local, maintenance_protocol: 1 }, gateway, localOnline: true, initialView, onRecheck: recheck }));
        await waitFor(() => expect(fetch).toHaveBeenCalled());
        await act(async () => {});
        expect(screen.queryByText('操作已完成。')).toBeNull();
        expect(screen.queryByText('本机服务已重启。')).toBeNull();
        expect(screen.queryByText('历史操作失败')).toBeNull();
        expect(recheck).not.toHaveBeenCalled();
        cleanup();
    }
});

test.each(['running', 'success'] as const)('a newly requested action reports success after a %s response', async status => {
    let enabled = false;
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
            enabled = true;
            return new Response(JSON.stringify({ code: 200, data: { task_id: 'new-auto', action: 'autostart', status, stage: status === 'running' ? 'preparing' : 'completed' } }));
        }
        return new Response(JSON.stringify({ code: 200, data: {
            protocol: 1, nonce: 'nonce', autostart: enabled, autostart_supported: true,
            job: enabled ? { task_id: 'new-auto', action: 'autostart', status: 'success', stage: 'completed' } : undefined,
        } }));
    }));
    const recheck = vi.fn();
    render(view({ localStatus: { ...local, maintenance_protocol: 1 }, gateway, localOnline: true, initialView: 'service', onRecheck: recheck }));
    expect(screen.queryByRole('checkbox', { name: '登录电脑后自动启动' })).toBeNull();
    if (status === 'running') expect(await screen.findByText('正在准备…')).toBeTruthy();
    expect(await screen.findByText('已开启登录电脑后自动启动。', {}, { timeout: 4000 })).toBeTruthy();
    await waitFor(() => expect(recheck).toHaveBeenCalledOnce(), { timeout: 4000 });
});

test('an observed running operation retains its failure feedback', async () => {
    let failed = false;
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', autostart: false, autostart_supported: true,
        job: { task_id: 'active-update', action: 'update', status: failed ? 'failed' : 'running', stage: 'waiting', error: '更新失败，请重试' },
    } }))));
    render(view({ localStatus: { ...local, maintenance_protocol: 1 }, gateway, localOnline: true, initialView: 'update' }));
    expect(await screen.findByText(/正在等待任务完成/)).toBeTruthy();
    failed = true;
    expect(await screen.findByText('更新失败，请重试', {}, { timeout: 4000 })).toBeTruthy();
});

test('installation guidance has one title and retains the terminal instructions', async () => {
    render(view());
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(screen.queryAllByRole('heading', { level: 2 })).toHaveLength(0);
    expect(screen.getByText('安装 Codrive CLI，让 Codrive 能使用本机的 AI 工具完成任务。您可以使用以下两种方式安装。')).toBeTruthy();
    expect(screen.getByRole('tablist', { name: '安装方式' })).toBeTruthy();
});
function view(props: Partial<GatewayConnectionDialogProps> = {}) { return <ThemeProvider><GatewayConnectionDialog {...base} {...props} /></ThemeProvider>; }
// Open the real compatibility entry; credentials must not be requested while collapsed.
async function openManualBinding() {
    await act(async () => {});
    const summary = screen.getByText('其他操作');
    const details = summary.closest('details')!;
    expect(details.open).toBe(false);
    const requests = api.post.mock.calls.length;
    fireEvent.click(summary);
    await waitFor(() => expect(details.open).toBe(true));
    await waitFor(() => expect(api.post.mock.calls.length).toBe(requests + 1));
}
beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.5.0' } });
    api.post.mockResolvedValue({ data: { install_command: 'bind-demo' } });
    api.copy.mockResolvedValue(true);
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.useRealTimers(); vi.unstubAllGlobals(); api.userID = 'u1'; });

test.each<[Partial<ConnectionSnapshot>, string]>([
    [{ checked: false }, 'checking'],
    [{ platformError: true }, 'platform-error'],
    [{}, 'install'],
    [{ knownInstalled: true }, 'start'],
    [{ gateway: { ...gateway, online: false } }, 'start'],
    [{ gateway }, 'browser'],
    [{ localStatus: local }, 'bind'],
    [{ localStatus: local, gateway: { ...gateway, online: false } }, 'network'],
    [{ localStatus: local, gateway }, 'browser'],
    [{ localOnline: true, gateway }, 'tools'],
    [{ localStatus: local, gateway, upgradeRequired: true }, 'upgrade'],
    [{ entry: 'menu', localStatus: local, platformError: true }, 'tools'],
    [{ entry: 'menu', localStatus: { ...local, enabled: false } }, 'disabled'],
])('resolves independent connection facts %j', (props, expected) => {
    expect(connectionStage({ ...base, ...props })).toBe(expected);
});

test('menu installs, detects tools and completes without requesting account binding', async () => {
    const close = vi.fn();
    const page = render(view({ entry: 'menu', onClose: close }));
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(screen.queryByText('连接账号')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '复制安装提示词' }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('<platform-install-command>\ninstall-demo\n</platform-install-command>')));
    expect(screen.queryByText('本机连接已就绪')).toBeNull();
    page.rerender(view({ entry: 'menu', localStatus: local, onClose: close }));
    expect(screen.getByText('已安装，登录未验证')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '完成' }));
    expect(close).toHaveBeenCalledOnce();
    expect(api.post).not.toHaveBeenCalled();
});

test('execution issues a manual binding command only after installation and opening fallback; observed binding advances to tools', async () => {
    const page = render(view());
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(api.post).not.toHaveBeenCalled();
    page.rerender(view({ localStatus: local }));
    await openManualBinding();
    await screen.findByRole('button', { name: '复制绑定命令' });
    expect(api.post).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: '复制绑定命令' }));
    expect(screen.queryByText('选择你要使用的 AI 工具，完成安装并登录后，Codrive 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。')).toBeNull();
    page.rerender(view({ localStatus: local, gateway, localOnline: true }));
    expect(screen.getByText('选择你要使用的 AI 工具，完成安装并登录后，Codrive 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '复制绑定命令' })).toBeNull();
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(false);
    expect(api.post).toHaveBeenCalledOnce();
});

test.each([false, true])('offline bound device exposes manual binding fallback only when local service is reachable, reachable=%s', async reachable => {
    render(view({ gateway: { ...gateway, online: false }, localStatus: reachable ? local : undefined }));
    if (reachable) {
        expect(screen.getByText('本机服务尚未连接平台')).toBeTruthy();
        expect(screen.queryByText('~/.local/bin/codriver-gateway start')).toBeNull();
        await openManualBinding();
        await screen.findByRole('button', { name: '复制绑定命令' });
        expect(api.post).toHaveBeenCalledOnce();
    } else {
        expect(screen.getByRole('button', { name: '查看常用命令' })).toBeTruthy();
        expect(api.post).not.toHaveBeenCalled();
    }
    expect(api.get.mock.calls.every(([url]) => url === '/api/gateway/config')).toBe(true); // Read-only environment discovery must not issue binding credentials.
});

test('replacing a bound device requires confirmation and opening fallback before issuing a command', async () => {
    render(view({ localStatus: local, gateway, localOnline: true }));
    fireEvent.click(screen.getByText('更多操作'));
    fireEvent.click(screen.getByRole('button', { name: '改用此电脑' }));
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认并生成命令' }));
    await openManualBinding();
    await screen.findByRole('button', { name: '复制绑定命令' });
    expect(api.post).toHaveBeenCalledOnce();
});

test('slow initial check and platform failure never offer a new binding', () => {
    const page = render(view({ checked: false }));
    expect(screen.getByText('正在检查本机连接…')).toBeTruthy();
    page.rerender(view({ platformError: true }));
    expect(screen.getByText('暂时无法确认账号连接')).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    expect(api.get.mock.calls.every(([url]) => url === '/api/gateway/config')).toBe(true); // Read-only environment discovery must not issue binding credentials.
});

test('same-device reconnect can return to tools after explicit recheck without an ID change', async () => {
    const props = { localStatus: local, gateway, localOnline: true };
    const page = render(view(props));
    fireEvent.click(screen.getByText('更多操作'));
    fireEvent.click(screen.getByRole('button', { name: '改用此电脑' }));
    fireEvent.click(screen.getByRole('button', { name: '确认并生成命令' }));
    await openManualBinding();
    await screen.findByRole('button', { name: '复制绑定命令' });
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    page.rerender(view({ ...props, checking: true }));
    page.rerender(view(props));
    expect(screen.getByText('选择你要使用的 AI 工具，完成安装并登录后，Codrive 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '复制绑定命令' })).toBeNull();
});

test('unsuccessful manual recheck reports the observed state and retains the command', async () => {
    const page = render(view({ entry: 'menu' }));
    await screen.findByRole('button', { name: '复制安装提示词' });
    await expireAutomaticWindow();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    page.rerender(view({ entry: 'menu', checking: true }));
    page.rerender(view({ entry: 'menu' }));
    expect(screen.getByText('安装 Codrive CLI，让 Codrive 能使用本机的 AI 工具完成任务。您可以使用以下两种方式安装。')).toBeTruthy();
    expect(screen.getByRole('button', { name: '复制安装提示词' })).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
}, 20000);

test('CLI unavailable blocks completion and explicit refresh can recover', () => {
    const refresh = vi.fn();
    const page = render(view({ gateway: { ...gateway, provider_capabilities: [] }, localOnline: true, onCheckTools: refresh }));
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    expect(refresh).toHaveBeenCalledTimes(2);
    page.rerender(view({ gateway, localOnline: true, checkingTools: true, onCheckTools: refresh }));
    expect(screen.getByRole('button', { name: /检测中/ }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(true);
    page.rerender(view({ gateway, localOnline: true, onCheckTools: refresh }));
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(false);
});

test('update checks the target version, not just a still-running old process', async () => {
    const page = render(view({ entry: 'menu', initialView: 'update', localStatus: { ...local, gateway_version: '0.4.0' } }));
    await screen.findByText(/等待目标版本 0.5.0/);
    expect(screen.queryByRole('button', { name: '继续检查连接' })).toBeNull();
    page.rerender(view({ entry: 'menu', initialView: 'update', localStatus: local }));
    expect(screen.queryByRole('button', { name: '继续检查连接' })).toBeNull();
    expect(screen.getByText('以下是 Codrive CLI 检测到的 AI 工具，请查看常用工具是否已安装并登录。')).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
});

test('management commands are individually visible and never executed by the browser', () => {
    render(view({ entry: 'menu', initialView: 'commands' }));
    for (const [command, name] of [['start', '启动'], ['stop', '停止'], ['restart', '重启'], ['status', '查看状态']]) {
        fireEvent.click(screen.getByRole('tab', { name }));
        expect(screen.getByText(`~/.local/bin/codriver-gateway ${command}`)).toBeTruthy();
        expect(screen.getByRole('button', { name: `复制${name}命令` })).toBeTruthy();
    }
    expect(api.post).not.toHaveBeenCalled();
    expect(api.get.mock.calls.every(([url]) => url === '/api/gateway/config')).toBe(true); // Read-only environment discovery must not issue binding credentials.
});

test('expired token is removed and explicitly regenerated', async () => {
    vi.useFakeTimers();
    render(<ThemeProvider><GeneratedGatewayCommand kind="bind" copyButton /></ThemeProvider>);
    await act(async () => {});
    expect(screen.getByRole('button', { name: '复制绑定命令' })).toBeTruthy();
    await act(async () => { vi.advanceTimersByTime(600_001); });
    expect(screen.queryByRole('button', { name: '复制绑定命令' })).toBeNull();
    expect(screen.queryByRole('button', { name: '复制命令' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重新获取命令' }));
    await act(async () => {});
    expect(api.post).toHaveBeenCalledTimes(2);
});

test('account switch and closing discard pending commands and ignore late responses', async () => {
    let resolve!: (value: unknown) => void;
    api.post.mockImplementationOnce(() => new Promise(r => { resolve = r; })).mockResolvedValue({ data: { install_command: 'new-account-command' } });
    const page = render(view({ localStatus: local }));
    await openManualBinding();
    api.userID = 'u2';
    page.rerender(view({ localStatus: local }));
    expect(api.post).toHaveBeenCalledOnce();
    await openManualBinding();
    fireEvent.click(await screen.findByRole('button', { name: '复制绑定命令' }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith('new-account-command'));
    await act(async () => { resolve({ data: { install_command: 'old-account-command' } }); });
    expect(screen.queryByText('old-account-command')).toBeNull();
    page.rerender(view({ open: false, localStatus: local }));
    expect(screen.queryByRole('button', { name: '复制绑定命令' })).toBeNull();
});

test('command retrieval failure offers retry and never reports success', async () => {
    api.get.mockRejectedValue(new Error('offline'));
    render(view({ entry: 'menu' }));
    await screen.findByText(/暂时无法获取安装命令/);
    api.get.mockResolvedValue({ data: { install_command: 'retry-install' } });
    fireEvent.click(screen.getByRole('button', { name: '重新获取命令' }));
    fireEvent.click(await screen.findByRole('button', { name: '复制安装提示词' }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('<platform-install-command>\nretry-install\n</platform-install-command>')));
    expect(screen.queryByText('本机连接已就绪')).toBeNull();
});

test('binding command failures offer update and status guidance without installing or binding automatically', async () => {
    render(view({ localStatus: local, localOnline: true }));
    await openManualBinding();
    await screen.findByRole('button', { name: '复制绑定命令' });
    expect(screen.queryByText(/unknown flag 或 unknown command/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '更新 Codrive CLI' }));
    expect(await screen.findByRole('button', { name: '复制更新提示词' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '更新说明' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '返回' })).toBeNull();
    cleanup();
    render(view({ localStatus: local, localOnline: true }));
    await openManualBinding();
    expect(await screen.findByRole('button', { name: '复制绑定命令' })).toBeTruthy();
    expect(api.post).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole('button', { name: '查看状态命令' }));
    expect(screen.getByText('~/.local/bin/codriver-gateway status')).toBeTruthy();
    expect(api.copy).not.toHaveBeenCalled();
});

test('binding restart preserves progress and the command while local and platform states recover separately', async () => {
    const page = render(view({ localStatus: local, localOnline: true }));
    await openManualBinding();
    const command = await screen.findByText('复制绑定命令');
    page.rerender(view({}));
    expect(screen.getByText('正在等待连接恢复…')).toBeTruthy();
    expect(screen.getByText('环境配置').parentElement?.getAttribute('data-state')).toBe('done');
    expect(screen.getByText('授权连接', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(screen.queryByText('安装本机连接服务')).toBeNull();
    expect(screen.queryByRole('button', { name: '复制命令' })).toBeNull();
    expect(screen.getByText('复制绑定命令')).toBe(command);
    page.rerender(view({ localStatus: local, localOnline: true }));
    expect(screen.getByText('正在等待连接恢复…')).toBeTruthy();
    page.rerender(view({ localStatus: local, localOnline: true, gateway: { ...gateway, online: false } }));
    expect(screen.getByText('正在等待连接恢复…')).toBeTruthy();
    page.rerender(view({ localStatus: local, localOnline: true, gateway }));
    expect(screen.getByText('选择你要使用的 AI 工具，完成安装并登录后，Codrive 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。')).toBeTruthy();
    expect(screen.queryByText('正在等待连接恢复…')).toBeNull();
    expect(api.post).toHaveBeenCalledTimes(1);
});

test('recovery timeout offers safe actions without reinstalling or regenerating credentials', async () => {
    const recheck = vi.fn();
    const page = render(view({ localStatus: local, localOnline: true, onRecheck: recheck }));
    await openManualBinding();
    await screen.findByRole('button', { name: '复制绑定命令' });
    vi.useFakeTimers();
    page.rerender(view({ onRecheck: recheck }));
    act(() => vi.advanceTimersByTime(20_000));
    page.rerender(view({ platformError: true, onRecheck: recheck }));
    act(() => vi.advanceTimersByTime(10_000));
    expect(screen.getByText('连接尚未恢复')).toBeTruthy();
    expect(screen.getByText('环境配置').parentElement?.getAttribute('data-state')).toBe('done');
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '查看启动命令' }));
    expect(screen.getByText('~/.local/bin/codriver-gateway start')).toBeTruthy();
    expect(api.post).toHaveBeenCalledTimes(1);
    expect(api.get.mock.calls.every(([url]) => url === '/api/gateway/config')).toBe(true); // Read-only environment discovery must not issue binding credentials.
    page.rerender(view({ localStatus: local, localOnline: true }));
    fireEvent.click(screen.getByRole('button', { name: '查看连接命令' }));
    expect(screen.getByRole('button', { name: '复制绑定命令' })).toBeTruthy();
    expect(api.post).toHaveBeenCalledTimes(1);
});

test('same-device binding restart retains its credential command until connection recovers', async () => {
    const props = { localStatus: local, gateway, localOnline: true };
    const page = render(view(props));
    fireEvent.click(screen.getByText('更多操作'));
    fireEvent.click(screen.getByRole('button', { name: '改用此电脑' }));
    fireEvent.click(screen.getByRole('button', { name: '确认并生成命令' }));
    await openManualBinding();
    const command = await screen.findByText('复制绑定命令');
    page.rerender(view({ gateway: { ...gateway, online: false } }));
    expect(screen.getByText('正在等待连接恢复…')).toBeTruthy();
    expect(screen.getByText('复制绑定命令')).toBe(command);
    expect(api.post).toHaveBeenCalledOnce();
    page.rerender(view(props));
    expect(screen.getByText('选择你要使用的 AI 工具，完成安装并登录后，Codrive 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。')).toBeTruthy();
    expect(api.post).toHaveBeenCalledOnce();
});

test('closing during recovery resets transient progress and timers', async () => {
    const page = render(view({ localStatus: local, localOnline: true }));
    await openManualBinding();
    await screen.findByRole('button', { name: '复制绑定命令' });
    vi.useFakeTimers();
    page.rerender(view({}));
    expect(screen.getByText('正在等待连接恢复…')).toBeTruthy();
    page.rerender(view({ open: false }));
    act(() => vi.advanceTimersByTime(30_000));
    page.rerender(view({ gateway: { ...gateway, online: false } }));
    act(() => vi.advanceTimersByTime(300));
    expect(screen.getByText('安装 Codrive CLI，让 Codrive 能使用本机的 AI 工具完成任务。您可以使用以下两种方式安装。')).toBeTruthy();
    expect(screen.queryByText('连接尚未恢复')).toBeNull();
});


test('menu detection keeps GUI clients and CLI tools distinct', () => {
    render(view({ entry: 'menu', localOnline: true, localStatus: { ...local, platforms: [
        { name: 'cursor', mode: 'gui', status: 'installed' },
        { name: 'codex', mode: 'gui', status: 'installed' },
        { name: 'claude', mode: 'cli', status: 'installed' },
    ] } }));
    for (const name of ['Cursor GUI（客户端）', 'Codex GUI（客户端）', 'Claude Code CLI']) expect(screen.getByText(name)).toBeTruthy();
    expect(screen.queryByText('Cursor GUI CLI')).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});


test('detected tools complete the last step with an icon, including the completion screen', () => {
    render(view({ entry: 'menu', localStatus: local, localOnline: true }));
    const marker = screen.getByText('环境检测').parentElement!;
    expect(marker.getAttribute('data-state')).toBe('done');
    expect(marker.querySelector('svg')).toBeTruthy();
    expect(marker.textContent).not.toContain('✓');
    expect(screen.getByText('环境检测').parentElement?.getAttribute('data-state')).toBe('done');
    expect(screen.getByRole('button', { name: '完成' })).toBeTruthy();
});

test('unavailable tool cannot complete setup; no installed tools stay current', () => {
    const unavailable = { ...gateway, provider_capabilities: [{ ...gateway.provider_capabilities[0], available: false, probe_error_code: 'login_required' }] };
    const page = render(view({ gateway: unavailable, localOnline: true, localStatus: local }));
    expect(screen.getByText('环境检测').parentElement?.getAttribute('data-state')).toBe('current');
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(true);
    page.rerender(view({ entry: 'menu', localStatus: { enabled: true, platforms: [] }, localOnline: true }));
    expect(screen.getByText('环境检测').parentElement?.getAttribute('data-state')).toBe('current');
});

test.each(['codex', 'cursor', 'claude'])('installed %s is displayed without changing the host selection', (provider) => {
    const capability = { ...gateway.provider_capabilities[0], provider, installed: true, available: false };
    render(view({ gateway: { ...gateway, provider_capabilities: [capability] }, localOnline: true, provider }));
    const name = provider === 'claude' ? 'Claude Code' : provider === 'cursor' ? 'Cursor' : 'Codex';
    expect(screen.queryByRole('radio')).toBeNull();
    expect(screen.getByText(`${name} CLI（当前工具）`)).toBeTruthy();
    expect(screen.getByText(`${name} CLI 已安装，请检查登录或配置后重新检测。`)).toBeTruthy();
    expect(screen.queryByText(/可以发送消息|已就绪，可以执行/)).toBeNull();
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(true);
});


test('shows one missing-tool notice and replaces it with the latest check result', () => {
    const missing = { ...gateway, provider_capabilities: [{ ...gateway.provider_capabilities[0], provider: 'claude', installed: false }] };
    const props = { gateway: missing, localOnline: true, provider: 'claude' };
    const page = render(view(props));
    const notice = screen.getByRole('status').textContent!;
    page.rerender(view({ ...props, checkMessage: notice }));
    expect(screen.getAllByText(notice)).toHaveLength(1);
    page.rerender(view({ ...props, checkMessage: '重新检测失败，请检查 Codrive CLI 连接与版本后重试' }));
    expect(screen.queryByText(notice)).toBeNull();
    expect(screen.getByRole('status').textContent).toBe('重新检测失败，请检查 Codrive CLI 连接与版本后重试');
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(true);
});

test('menu detects Cursor CLI independently of Cursor GUI', () => {
    render(view({ entry: 'menu', localStatus: { enabled: true, platforms: [{ name: 'cursor-cli', mode: 'cli', status: 'installed' }] } }));
    expect(screen.getByText('Cursor CLI')).toBeTruthy();
    expect(screen.queryByText('Cursor GUI')).toBeNull();
    expect(screen.getByText('环境检测').parentElement?.getAttribute('data-state')).toBe('done');
});

test('modern binding only issues a token after explicit confirmation and never renders it', async () => {
    const fetch = vi.fn(async (_url: string, init?: RequestInit) => new Response(JSON.stringify({code:200,data: init?.method === 'POST' ? {task_id:'binding',action:'bind',status:'running',stage:'binding'} : {protocol:1,nonce:'nonce',autostart:false,autostart_supported:true}})));
    vi.stubGlobal('fetch', fetch);
    api.post.mockResolvedValue({data:{install_token:'private-one-time-token',backend_url:'https://backend.test'}});
    render(view({localStatus:{...local,maintenance_protocol:1}}));
    const confirm=await screen.findByRole('button',{name:'绑定并连接'});
    await waitFor(()=>expect(confirm.hasAttribute('disabled')).toBe(false));
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    await screen.findByText('正在连接当前账号…');
    expect(fetch.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(1);
    const call=fetch.mock.calls.find(([, init])=>init?.method==='POST');
    expect(JSON.parse(call![1]!.body as string)).toEqual({action:'bind',token:'private-one-time-token',backend:'https://backend.test'});
    expect(call![1]!.headers).toMatchObject({Authorization:'Bearer nonce'});
    expect(screen.queryByText(/private-one-time-token/)).toBeNull();
});

test('modern update resumes durable waiting state and permits cancellation', async () => {
    const fetch=vi.fn(async (_url:string,init?:RequestInit)=>new Response(JSON.stringify({code:200,data:init?.method==='POST'?{task_id:'update-1',action:'update',status:'running',stage:'waiting'}:{protocol:1,nonce:'fresh',autostart:false,autostart_supported:true,job:{task_id:'update-1',action:'update',status:'running',stage:'waiting'}}})));
    vi.stubGlobal('fetch',fetch);
    render(view({localStatus:{...local,maintenance_protocol:1},gateway,localOnline:true,initialView:'update'}));
    await screen.findByText('正在等待任务完成，暂不接收新任务…');
    expect((await screen.findByRole('button',{name:'复制更新提示词'})).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button',{name:'取消等待'}));
    await waitFor(()=>expect(fetch.mock.calls.some(([,init])=>init?.body===JSON.stringify({action:'cancel'}))).toBe(true));
});

test('installed but unavailable tool cannot complete setup',()=>{
    render(view({localStatus:local,localOnline:true,gateway:{...gateway,provider_capabilities:[{...gateway.provider_capabilities[0],available:false,probe_error_code:'login_required'}]}}));
    expect(screen.getByText('已安装，需要检查登录或配置')).toBeTruthy();
    expect(screen.getByRole('button',{name:'完成'}).hasAttribute('disabled')).toBe(true);
});

test('modern service settings update autostart without running terminal commands',async()=>{
    const fetch=vi.fn(async (_url:string,init?:RequestInit)=>new Response(JSON.stringify({code:200,data:init?.method==='POST'?{task_id:'auto',action:'autostart',status:'running',stage:'preparing'}:{protocol:1,nonce:'nonce',autostart:false,autostart_supported:true}})));
    vi.stubGlobal('fetch',fetch);
    render(view({localStatus:{...local,maintenance_protocol:1},gateway,localOnline:true,initialView:'service'}));
    expect(screen.queryByRole('checkbox', { name: '登录电脑后自动启动' })).toBeNull();
    await waitFor(()=>expect(fetch.mock.calls.some(([,init])=>init?.body===JSON.stringify({action:'autostart',enabled:true}))).toBe(true));
    expect(screen.queryByText('~/.local/bin/codriver-gateway start')).toBeNull();
});

test('desktop first installation uses the existing bridge and returns to recheck',async()=>{
    const install=vi.fn(async()=>({ok:true}));window.aicpDesktop={isDesktop:true,installGateway:install} as never;
    try{
      const recheck=vi.fn();render(view({onRecheck:recheck}));
      fireEvent.click(await screen.findByRole('button',{name:'安装本机服务'}));
      await waitFor(()=>expect(recheck).toHaveBeenCalledOnce());expect(install).toHaveBeenCalledOnce();
    }finally{delete window.aicpDesktop;}
});


test('legacy service management guides migration without offering unsupported stop command',async()=>{
 render(view({localStatus:local,gateway,localOnline:true,initialView:'service'}));
 expect(screen.queryByText('~/.local/bin/codriver-gateway stop')).toBeNull();
 fireEvent.click(screen.getByRole('button',{name:'更新 Codrive CLI'}));
 await screen.findByRole('button', { name: '复制更新提示词' });
 expect(api.post).not.toHaveBeenCalled();
});

test('web installation shows terminal instructions and ignores obsolete native installer metadata', async () => {
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', installer_url: 'https://release.test/installer.zip' } });
    const recheck = vi.fn();
    render(view({ onRecheck: recheck }));
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(screen.queryByRole('link', { name: /下载.*安装/ })).toBeNull();
    expect(screen.getByRole('tablist', { name: '安装方式' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '复制安装提示词' }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('<platform-install-command>\ninstall-demo\n</platform-install-command>')));
    const feedback = await screen.findByText('已复制');
    expect(feedback.closest('.gateway-command')?.querySelector('code')?.textContent).toContain('install-demo');
    expect(screen.getByRole('tab', { name: '提示词安装' }).getAttribute('aria-selected')).toBe('true');
    expect(showNotification).not.toHaveBeenCalled();
    expect(recheck).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
});

test('update copies the standard installation command', async () => {
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.6.0' } });
    render(view({ localStatus: local, localOnline: true, gateway, initialView: 'update' }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    fireEvent.click(screen.getByRole('button', { name: '复制更新提示词' }));
    await waitFor(() => expect(api.copy).toHaveBeenLastCalledWith(expect.stringContaining('<platform-install-command>\ninstall-demo\n</platform-install-command>')));
});

test('manual update recheck shows progress, blocks duplicates and reports an unchanged version', async () => {
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.6.0' } });
    let finish!: () => void;
    const recheck = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
    render(view({ entry: 'menu', initialView: 'update', localStatus: local, onRecheck: recheck }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    await expireAutomaticWindow();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await act(async () => {});
    expect(screen.queryByText('正在自动检测…')).toBeNull();
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    expect(recheck).toHaveBeenCalledOnce();
    await act(async () => finish());
    expect(screen.getByText(/当前版本：0.5.0，等待目标版本 0.6.0/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
}, 20000);

test.each([0, 1])('tool recheck shows a notice only for an empty list: %s', async count => {
    render(view({ entry: 'menu', localStatus: { ...local, platforms: count ? local.platforms : [] }, onRecheck: async () => {} }));
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await screen.findByRole('button', { name: '重新检测' });
    expect(Boolean(screen.queryByText(/检测完成 ·/))).toBe(count === 0);
    expect(Boolean(screen.queryByText('未检测到本机工具，请检查安装情况后重试。'))).toBe(count === 0);
});

test('failed manual request keeps automatic checking silent', async () => {
    render(view({ onRecheck: async () => { throw new Error('offline'); } }));
    await expireAutomaticWindow();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await act(async () => {});
    expect(screen.queryByText('检测失败，请检查连接后重试。')).toBeNull();
    expect(screen.queryByText(/检测完成 ·/)).toBeNull();
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
}, 20000);

test('update recheck explains a version mismatch', async () => {
    render(view({ entry: 'menu', initialView: 'update', localStatus: { ...local, gateway_version: '0.4.3' }, onRecheck: async () => {} }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    await expireAutomaticWindow();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await screen.findByText(/当前版本：0.4.3，等待目标版本 0.5.0/);
    expect(screen.queryByRole('button', { name: '继续检查连接' })).toBeNull();
}, 20000);

test('switching tools ignores late manual feedback', async () => {
    let finish!: () => void;
    const check = () => new Promise<void>(resolve => { finish = resolve; });
    const page = render(view({ localStatus: local, gateway, localOnline: true, onCheckTools: check }));
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    page.rerender(view({ localStatus: local, gateway, localOnline: true, provider: 'cursor', onCheckTools: check }));
    await act(async () => finish());
    expect(screen.queryByText(/检测完成 ·/)).toBeNull();
    expect(screen.queryByText('正在检测，请稍候…')).toBeNull();
});

test('service page removes back navigation, keeps close and confirms before stopping', async () => {
    const fetch = vi.fn(async (_url: string, init?: RequestInit) => new Response(JSON.stringify({ code: 200, data: init?.method === 'POST' ? { task_id: 'stop', action: 'stop', status: 'running', stage: 'waiting' } : { protocol: 1, nonce: 'nonce', autostart: true, autostart_supported: true } })));
    vi.stubGlobal('fetch', fetch);
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const close = vi.fn();
    try {
        render(view({ localStatus: { ...local, maintenance_protocol: 1 }, gateway, localOnline: true, initialView: 'service', onClose: close }));
        await waitFor(() => expect(screen.getByRole('button', { name: '停止服务' }).hasAttribute('disabled')).toBe(false));
        expect(screen.queryByRole('button', { name: '返回' })).toBeNull();
        expect(screen.getByRole('button', { name: '重启连接' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '停止服务' }));
        expect(confirm).toHaveBeenCalledOnce();
        expect(fetch.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(0);
        confirm.mockReturnValue(true);
        fireEvent.click(screen.getByRole('button', { name: '停止服务' }));
        await waitFor(() => expect(fetch.mock.calls.some(([, init]) => init?.body === JSON.stringify({ action: 'stop' }))).toBe(true));
        expect(screen.getByRole('button', { name: '重启连接' }).hasAttribute('disabled')).toBe(true);
        fireEvent.keyDown(document.body, { key: 'Escape' });
        expect(close).toHaveBeenCalledOnce();
    } finally { confirm.mockRestore(); }
});


test('command copy uses an icon, shows success in place and resets after two seconds', async () => {
    vi.useFakeTimers();
    render(<GatewayCommand command="codriver-gateway status" />);
    const button = screen.getByRole('button', { name: '复制命令' });
    expect(button.textContent).toBe('');
    expect(button.querySelector('svg')).toBeTruthy();
    await act(async () => { fireEvent.click(button); });
    expect(api.copy).toHaveBeenCalledWith('codriver-gateway status');
    expect(button.dataset.copied).toBe('true');
    expect(screen.getByRole('status').textContent).toBe('已复制');
    act(() => { vi.advanceTimersByTime(2000); });
    expect(button.dataset.copied).toBeUndefined();
    expect(screen.getByRole('status').textContent).toBe('');
});

test('failed copy stays retryable and never reports success', async () => {
    api.copy.mockRejectedValueOnce(new Error('clipboard denied'));
    render(<GatewayCommand command="codriver-gateway status" />);
    const button = screen.getByRole('button', { name: '复制命令' });
    fireEvent.click(button);
    await screen.findByText('复制失败，请手动复制');
    expect(button.dataset.copied).toBeUndefined();
    fireEvent.click(button);
    await waitFor(() => expect(button.dataset.copied).toBe('true'));
});

test('changing the command ignores an old pending copy result', async () => {
    let finish!: (ok: boolean) => void;
    api.copy.mockReturnValueOnce(new Promise<boolean>(resolve => { finish = resolve; }));
    const copied = vi.fn();
    const page = render(<GatewayCommand command="old" onCopied={copied} />);
    fireEvent.click(screen.getByRole('button', { name: '复制命令' }));
    page.rerender(<GatewayCommand command="new" onCopied={copied} />);
    await act(async () => { finish(true); });
    expect(screen.getByRole('button', { name: '复制命令' }).dataset.copied).toBeUndefined();
    expect(copied).not.toHaveBeenCalled();
});

test.each(['setup', 'commands', 'update', 'service'] as const)('Gateway %s dialog has no footer back button and can close', async initialView => {
    const close = vi.fn();
    render(view({ entry: 'menu', initialView, onClose: close }));
    await act(async () => {});
    expect(screen.queryByRole('button', { name: '返回' })).toBeNull();
    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(close).toHaveBeenCalledOnce();
});


test('offline binding command preserves the current backend environment without invoking local binding', async () => {
    const command = "codriver-gateway service bind --backend-url https://test-backend.example --bind-token fixture-token";
    const localFetch = vi.fn();
    vi.stubGlobal('fetch', localFetch);
    api.post.mockResolvedValue({ data: { install_command: command } });
    render(view({ gateway: { ...gateway, online: false }, localStatus: local }));
    await openManualBinding();
    await screen.findByRole('button', { name: '复制绑定命令' });
    expect(api.post).toHaveBeenCalledWith('/api/execution/local-gateway/install-token', {});
    expect(screen.getByText(/当前平台生成的绑定命令/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '复制绑定命令' }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith(command));
    expect(localFetch).not.toHaveBeenCalled();
});

test.each([true, false])('modern update copies the install command without submitting maintenance (copy=%s)', async copied => {
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.6.0' } });
    const fetch = vi.fn(async () => new Response('{}', { status: 403 }));
    vi.stubGlobal('fetch', fetch);
    api.copy.mockResolvedValue(copied);
    render(view({ localStatus: { ...local, maintenance_protocol: 1 }, gateway, localOnline: true, initialView: 'update' }));
    fireEvent.click(await screen.findByRole('button', { name: '复制更新提示词' }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('<platform-install-command>\ninstall-demo\n</platform-install-command>')));
    const feedback = await screen.findByText(copied ? '已复制' : '复制失败，请手动复制');
    expect(feedback.closest('.gateway-command')?.querySelector('button')?.getAttribute('aria-label')).toBe('复制更新提示词');
    if (copied) expect(showNotification).not.toHaveBeenCalled();
    else expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error' }));
    expect(fetch.mock.calls.some((call: unknown[]) => (call[1] as RequestInit | undefined)?.method === 'POST')).toBe(false);
    expect(api.post).not.toHaveBeenCalled();
});


test.each([
    { localStatus: undefined, localOnline: false },
    { localStatus: local, localOnline: true },
])('update always uses the copy button when maintenance capabilities are unavailable: %j', async (connection) => {
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.6.0' } });
    render(view({ ...connection, initialView: 'update' }));
    const button = await screen.findByRole('button', { name: '复制更新提示词' });
    expect(screen.getByRole('tab', { name: '提示词更新' }).getAttribute('aria-selected')).toBe('true');
    fireEvent.click(button);
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('<platform-install-command>\ninstall-demo\n</platform-install-command>')));
    const feedback = await screen.findByText('已复制');
    expect(feedback.closest('.gateway-command')?.contains(button)).toBe(true);
    expect(screen.getByRole('tab', { name: '提示词更新' }).getAttribute('aria-selected')).toBe('true');
    expect(showNotification).not.toHaveBeenCalled();
});

test('manual binding button copies without showing credentials or installation feedback', async () => {
    render(<ThemeProvider><GatewayCommand command="private-bind-command" buttonOnly buttonLabel="复制绑定命令" copiedMessage="命令已经复制，请到终端执行绑定" /></ThemeProvider>);
    expect(screen.queryByText('private-bind-command')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '复制绑定命令' }));
    await waitFor(() => expect(api.copy).toHaveBeenCalledWith('private-bind-command'));
    expect(screen.getByText('命令已经复制，请到终端执行绑定')).toBeTruthy();
    expect(screen.queryByText('已复制')).toBeNull();
    expect(showNotification).not.toHaveBeenCalled();
});

test.each(['menu', 'execution'] as const)('%s handles environment connection in the same account step', async entry => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { install_command: 'install-demo', environment: target } : { online: false } }));
    const fetch = vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: 'http://gate-aicp.test.halftrust.xyz', target,
    } })));
    vi.stubGlobal('fetch', fetch);
    const close = vi.fn();
    render(view({ entry, localStatus: local, localOnline: true, onClose: close }));
    expect(await screen.findByRole('button', { name: '授权连接' })).toBeTruthy();
    expect(screen.getByText('授权连接', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(screen.queryByText(/可选/)).toBeNull();
    expect(screen.queryByRole('button', { name: '完成' })).toBeNull();
    expect(screen.queryByRole('button', { name: '复制安装提示词' })).toBeNull();
    expect(close).not.toHaveBeenCalled();
    expect(api.post).not.toHaveBeenCalled();
    expect(fetch.mock.calls.some((call: unknown[]) => (call[1] as RequestInit | undefined)?.method === 'POST')).toBe(false);
});

test('explicit environment connection stays in the shared steps and verifies tools before completion', async () => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    let requested = false;
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target } : { gateway_id: requested ? 'device' : undefined, online: requested } }));
    api.post.mockResolvedValue({ data: { install_token: 'one-time', backend_url: target.backend_url } });
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') requested = true;
        const job = { task_id: 'connection', action: 'switch_environment', status: 'success', stage: 'completed', backend_url: target.backend_url, gateway_id: 'device' };
        return new Response(JSON.stringify({ code: 200, data: init?.method === 'POST' ? job : {
            protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target, job: requested ? job : undefined,
        } }));
    }));
    const checkTools = vi.fn(async () => {});
    const page = render(view({ localStatus: local, localOnline: true, onCheckTools: checkTools }));
    fireEvent.click(await screen.findByRole('button', { name: '授权连接' }));
    expect(screen.getByRole('navigation', { name: '配置进度' })).toBeTruthy();
    expect(screen.getByText('授权连接', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(screen.queryByRole('button', { name: '完成' })).toBeNull();
    await waitFor(() => expect(api.post).toHaveBeenCalledOnce());
    page.rerender(view({ localStatus: local, localOnline: true, gateway, onCheckTools: checkTools }));
    await waitFor(() => expect(checkTools).toHaveBeenCalledOnce(), { timeout: 4000 });
    expect(screen.getByText('选择你要使用的 AI 工具，完成安装并登录后，Codrive 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。')).toBeTruthy();
    expect(screen.getByRole('button', { name: '完成' }).hasAttribute('disabled')).toBe(false);
    expect(api.post).toHaveBeenCalledOnce();
});

test('automatic checks stop after one minute, retry renews them and closing cancels them', async () => {
    vi.useFakeTimers();
    const recheck = vi.fn(async () => {});
    const page = render(view({ entry: 'menu', onRecheck: recheck }));
    await act(async () => {});
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
    expect(document.querySelector('.gateway-check-feedback')).toBeNull();
    for (let index = 0; index < 12; index++) await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(recheck).toHaveBeenCalledTimes(11);
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
    expect(screen.queryByText(/自动检测已暂停/)).toBeNull();
    await act(async () => { await vi.advanceTimersByTimeAsync(60_000); });
    expect(recheck).toHaveBeenCalledTimes(11);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '重新检测' })); });
    expect(recheck).toHaveBeenCalledTimes(12);
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
    expect(document.querySelector('.gateway-check-feedback')).toBeNull();
    expect(screen.queryByText(/自动检测已暂停/)).toBeNull();
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(recheck).toHaveBeenCalledTimes(13);
    page.unmount();
    await act(async () => { await vi.advanceTimersByTimeAsync(60_000); });
    expect(recheck).toHaveBeenCalledTimes(13);
});

test('copying installation command renews detection without claiming installation succeeded', async () => {
    vi.useFakeTimers();
    const recheck = vi.fn(async () => {});
    render(view({ entry: 'menu', onRecheck: recheck }));
    await act(async () => {});
    await act(async () => { await vi.advanceTimersByTimeAsync(60_000); });
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
    expect(screen.queryByText(/自动检测已暂停/)).toBeNull();
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '复制安装提示词' })); });
    expect(screen.queryByText(/自动检测已暂停/)).toBeNull();
    expect(screen.queryByRole('button', { name: '完成' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test('an unknown platform status cannot offer environment binding using cached local discovery', async () => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target } : { online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: 'http://gate-aicp.test.halftrust.xyz', target,
    } }))));
    render(view({ platformError: true, localStatus: local, localOnline: true }));
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(screen.getByText('暂时无法确认账号连接')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '授权连接' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test('automatic polling does not overlap a pending manual check', async () => {
    vi.useFakeTimers();
    let finish!: () => void;
    const check = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
    render(view({ entry: 'menu', onRecheck: check }));
    await act(async () => {});
    vi.setSystemTime(Date.now() + 60_000);
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
    expect(check).toHaveBeenCalledOnce();
    await act(async () => finish());
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
});


test.each([true, false])('environment authorization shows a single action; switching=%s', async switching => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target } : { gateway_id: switching ? 'device' : undefined, online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: switching ? 'http://gate-codriver-pre.fulltrust.link' : target.backend_url, target,
    } }))));
    render(view({ localStatus: local, localOnline: true }));
    await screen.findByRole('button', { name: '授权连接' });
    expect(screen.getByText('点击下方的「授权连接」，授权 Codrive 使用本地 AI 工具执行任务。')).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
});

test('required upgrade keeps the first step through a service restart', async () => {
    const page = render(view({ gateway, upgradeRequired: true, localStatus: { ...local, gateway_version: '0.4.0' }, localOnline: true }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    page.rerender(view({ gateway: { ...gateway, online: false }, localOnline: false }));
    expect(screen.getByRole('heading', { name: '更新 Codrive CLI' })).toBeTruthy();
    expect(screen.getByText('环境配置', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(screen.queryByText('暂未连接本机服务')).toBeNull();
    page.rerender(view({ gateway, localStatus: local, localOnline: true }));
    await screen.findByRole('button', { name: '完成' });
    expect(api.post).not.toHaveBeenCalled();
});

async function expireAutomaticWindow() {
    const now = vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 60_000);
    try {
        await screen.findByRole('button', { name: '重新检测' }, { timeout: 6500 });
    } finally { now.mockRestore(); }
}

test.each(['menu', 'execution'] as const)('automatic %s update refreshes a withdrawn target and advances without rebinding', async entry => {
    vi.useFakeTimers();
    let target = '0.6.0';
    api.get.mockImplementation(async () => ({ data: { install_command: 'install-demo', latest_version: target } }));
    render(view({ entry, initialView: 'update', localStatus: local, localOnline: true, gateway, onRecheck: async () => {} }));
    await act(async () => {});
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    expect(screen.getByText(/等待目标版本 0.6.0/)).toBeTruthy();
    target = '0.5.0';
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(screen.getByRole('button', { name: '完成' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test('failed version refresh cannot complete update; timed-out retry refreshes the target and hides its button', async () => {
    vi.useFakeTimers();
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.6.0' } });
    render(view({ entry: 'menu', initialView: 'update', localStatus: local, localOnline: true, onRecheck: async () => {} }));
    await act(async () => {});
    api.get.mockRejectedValue(new Error('offline'));
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(screen.getByRole('heading', { name: '更新 Codrive CLI' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '完成' })).toBeNull();
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    await act(async () => { await vi.advanceTimersByTimeAsync(55_000); });
    expect(screen.getAllByRole('button', { name: '重新检测' })).toHaveLength(1);
    expect(screen.queryByText('自动检测已暂停')).toBeNull();
    api.get.mockResolvedValue({ data: { install_command: 'install-demo', latest_version: '0.5.0' } });
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    await act(async () => {});
    expect(screen.getByRole('button', { name: '完成' })).toBeTruthy();
});

test.each(['menu', 'execution'] as const)('%s binding keeps its primary action when a recommended update appears', async entry => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target, install_command: 'install-demo', latest_version: '0.6.0' } : { online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target,
    } }))));
    const props = { entry, localStatus: local, localOnline: true };
    const page = render(view(props));
    const bind = await screen.findByRole('button', { name: '授权连接' });
    expect(screen.queryByRole('button', { name: '更新 Codrive CLI' })).toBeNull();
    const newer = { ...local, latest_version: '0.6.0', warn_message: '建议升级' };
    page.rerender(view({ ...props, localStatus: newer }));
    expect(screen.getByText('有新版本可用 · 0.5.0 → 0.6.0')).toBeTruthy();
    expect(screen.getByRole('button', { name: '授权连接' })).toBe(bind);
    expect(bind.hasAttribute('disabled')).toBe(false);
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    page.rerender(view({ ...props, localStatus: { ...newer, latest_version: '0.5.0' } }));
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    page.rerender(view({ ...props, localStatus: newer }));
    fireEvent.click(screen.getByRole('button', { name: '更新 Codrive CLI' }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    expect(screen.getByText('环境配置', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test.each(['menu', 'execution'] as const)('%s account retry refreshes the recommendation after timeout and preserves it on config failure', async entry => {
    vi.useFakeTimers();
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    let latest = '0.5.0';
    let failed = false;
    api.get.mockImplementation(async (url: string) => {
        if (url !== '/api/gateway/config') return { data: { online: false } };
        if (failed) throw new Error('offline');
        return { data: { environment: target, latest_version: latest } };
    });
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target,
    } }))));
    render(view({ entry, localStatus: local, localOnline: true, onRecheck: async () => {} }));
    await act(async () => {});
    vi.setSystemTime(Date.now() + 60_000);
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    latest = '0.6.0';
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重新检测' }));
    await act(async () => {});
    expect(screen.getByText('有新版本可用 · 0.5.0 → 0.6.0')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    failed = true;
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(screen.getByText('有新版本可用 · 0.5.0 → 0.6.0')).toBeTruthy();
    expect(screen.getByRole('button', { name: '授权连接' }).hasAttribute('disabled')).toBe(false);
    failed = false;
    latest = '0.5.0';
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test('recommended update remains clickable while background version refresh is pending and ignores its late response', async () => {
    vi.useFakeTimers();
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    const config = { environment: target, install_command: 'install-demo', latest_version: '0.6.0' };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config' ? config : { online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target,
    } }))));
    render(view({ localStatus: { ...local, latest_version: '0.6.0' }, localOnline: true, onRecheck: async () => {} }));
    await act(async () => {});
    let finish!: (value: unknown) => void;
    let pending = true;
    api.get.mockImplementation((url: string) => {
        if (url === '/api/gateway/config' && pending) {
            pending = false;
            return new Promise(resolve => { finish = resolve; });
        }
        return Promise.resolve({ data: url === '/api/gateway/config' ? config : { online: false } });
    });
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    const update = screen.getByRole('button', { name: '更新 Codrive CLI' });
    expect(update.hasAttribute('disabled')).toBe(false);
    fireEvent.click(update);
    await act(async () => {});
    expect(screen.getByRole('button', { name: '复制更新提示词' })).toBeTruthy();
    await act(async () => { finish({ data: { ...config, latest_version: '9.0.0' } }); });
    expect(screen.getByText(/等待目标版本 0.6.0/)).toBeTruthy();
    expect(screen.queryByText(/9.0.0/)).toBeNull();
});

test.each(['menu', 'execution'] as const)('%s recommended update is not blocked by a previous offline binding observation', async entry => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target, install_command: 'install-demo', latest_version: '0.6.0' } : { online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target,
    } }))));
    const props = { entry, localStatus: { ...local, latest_version: '0.6.0' }, localOnline: true };
    const page = render(view(props));
    await screen.findByRole('button', { name: '授权连接' });
    page.rerender(view({ entry, localOnline: false }));
    page.rerender(view(props));
    const update = screen.getByRole('button', { name: '更新 Codrive CLI' });
    expect(update.hasAttribute('disabled')).toBe(false);
    fireEvent.click(update);
    await screen.findByRole('button', { name: '复制更新提示词' });
    expect(api.post).not.toHaveBeenCalled();
});

test('recommended update remains disabled during an observed environment switch job', async () => {
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target, latest_version: '0.6.0' } : { online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target,
        job: { task_id: 'switch', action: 'switch_environment', status: 'running', stage: 'binding', backend_url: target.backend_url },
    } }))));
    render(view({ localStatus: { ...local, latest_version: '0.6.0' }, localOnline: true }));
    await screen.findByText('正在验证并保存当前账号的连接…');
    const update = screen.getByRole('button', { name: '更新 Codrive CLI' });
    expect(update.hasAttribute('disabled')).toBe(true);
    fireEvent.click(update);
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test.each(['menu', 'execution'] as const)('%s unavailable service offers install and commands for every offline state', async entry => {
    for (const snapshot of [{}, { knownInstalled: true }, { gateway: { ...gateway, online: false } }, { gateway }]) {
        render(view({ entry, ...snapshot }));
        expect(screen.getByText('安装 Codrive CLI，让 Codrive 能使用本机的 AI 工具完成任务。您可以使用以下两种方式安装。')).toBeTruthy();
        expect(screen.queryByRole('heading', { name: '尚未安装' })).toBeNull();
        expect(screen.queryByText('已经安装？')).toBeNull();
        const install = await screen.findByRole('button', { name: '复制安装提示词' });
        expect(install.closest('.gateway-command-compact')).toBeTruthy();
        fireEvent.click(install);
        await waitFor(() => expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('<platform-install-command>\ninstall-demo\n</platform-install-command>')));
        expect(screen.queryByText('~/.local/bin/codriver-gateway start')).toBeNull();
        const commands = screen.getByRole('button', { name: '查看常用命令' });
        expect(commands.closest('.gateway-installed-shortcut')).toBeTruthy();
        fireEvent.click(commands);
        expect(screen.getByRole('heading', { name: '常用命令' })).toBeTruthy();
        for (const [command, name] of [['start', '启动'], ['stop', '停止'], ['restart', '重启'], ['status', '查看状态']]) {
            fireEvent.click(screen.getByRole('tab', { name }));
            expect(screen.getByText(`~/.local/bin/codriver-gateway ${command}`)).toBeTruthy();
        }
        const back = screen.getByRole('button', { name: '返回连接配置' });
        expect(back.closest('.gateway-connection-body')).toBeTruthy();
        expect(screen.queryByText('连接本机')).toBeNull();
        fireEvent.click(back);
        expect(screen.getByText('安装 Codrive CLI，让 Codrive 能使用本机的 AI 工具完成任务。您可以使用以下两种方式安装。')).toBeTruthy();
        await screen.findByRole('button', { name: '复制安装提示词' });
        expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
        expect(api.post).not.toHaveBeenCalled();
        cleanup();
    }
});

test.each(['menu', 'execution'] as const)('%s account step keeps its marker while the outer ring runs and retries beside fallback', async entry => {
    vi.useFakeTimers();
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config'
        ? { environment: target } : { online: false } }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target,
    } }))));
    const page = render(view({ entry, localStatus: local, localOnline: true, onRecheck: async () => {} }));
    await act(async () => {});
    const step = screen.getByText('授权连接', { selector: '.gateway-step > span' }).parentElement!;
    const marker = step.querySelector('.gateway-step-marker')!;
    expect(step.getAttribute('data-state')).toBe('current');
    expect(marker.firstChild?.textContent).toBe('2');
    expect(screen.getByRole('status', { name: '正在检测授权连接' }).closest('.gateway-step-marker')).toBe(marker);
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    vi.setSystemTime(Date.now() + 60_000);
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(screen.queryByRole('status', { name: '正在检测授权连接' })).toBeNull();
    expect(step.getAttribute('data-state')).toBe('current');
    expect(marker.textContent).toBe('2');
    const retry = screen.getByRole('button', { name: '重新检测' });
    const row = retry.closest('.gateway-binding-fallback')!;
    expect(row.querySelector('summary')?.textContent).toBe('其他操作');
    expect(retry.closest('details')).toBeNull();
    expect(screen.getAllByRole('button', { name: '重新检测' })).toHaveLength(1);
    fireEvent.click(retry);
    await act(async () => {});
    expect(row.querySelector('details')?.open).toBe(false);
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    expect(screen.getByRole('status', { name: '正在检测授权连接' })).toBeTruthy();
    page.unmount();
    expect(screen.queryByRole('status', { name: '正在检测授权连接' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});


test.each(['menu', 'execution'] as const)('%s service guide hides account caption and offers retry in the footer beside common commands', async entry => {
    vi.useFakeTimers();
    render(view({ entry, knownInstalled: true, onRecheck: async () => {} }));
    await act(async () => {});
    expect(screen.queryByText(/当前账号：|当前账号尚未确认/)).toBeNull();
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
    vi.setSystemTime(Date.now() + 60_000);
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    const retry = screen.getByRole('button', { name: '重新检测' });
    const row = retry.closest('.gateway-installed-shortcut')!;
    expect(row.querySelector('summary')).toBeNull();
    expect(retry.closest('details')).toBeNull();
    fireEvent.click(retry);
    await act(async () => {});
    expect(row.querySelector('details')).toBeNull();
    expect(screen.getByRole('button', { name: '重新检测' })).toBeTruthy();
});


test.each(['menu', 'execution'] as const)('%s installation shows compact commands without connection help', async entry => {
    render(view({ entry }));
    const copy = await screen.findByRole('button', { name: '复制安装提示词' });
    expect(screen.queryByText('连接帮助')).toBeNull();
    expect(screen.queryByRole('checkbox', { name: '我已结束任务并退出旧客户端' })).toBeNull();
    expect(copy.closest('.gateway-command-compact')).toBeTruthy();
    fireEvent.click(copy);
    await waitFor(() => expect(api.copy).toHaveBeenLastCalledWith(expect.stringContaining('<platform-install-command>\ninstall-demo\n</platform-install-command>')));
});


test('platform-offline binding fallback has only one retry after the automatic window', async () => {
    vi.useFakeTimers();
    const recheck = vi.fn(async () => {});
    render(view({ localStatus: local, localOnline: true, gateway: { ...gateway, online: false }, onRecheck: recheck }));
    await act(async () => {});
    expect(screen.getByRole('heading', { name: '本机服务尚未连接平台' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    vi.setSystemTime(Date.now() + 60_000);
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    const retry = screen.getByRole('button', { name: '重新检测' });
    expect(retry.closest('.gateway-binding-fallback')?.querySelector('summary')?.textContent).toBe('其他操作');
    fireEvent.click(retry);
    await act(async () => {});
    expect(recheck).toHaveBeenCalledOnce();
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});
