import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { GatewayInstallCommand } from './GatewayInstallCommand';

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), copy: vi.fn(), userID: 'user-1' }));
vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get: mocks.get, post: mocks.post } }));
vi.mock('@/utils/clipboard', () => ({ copyText: mocks.copy }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: Object.assign((selector: (state: unknown) => unknown) => selector({ user: { userId: mocks.userID } }), { getState: () => ({ user: { userId: mocks.userID } }) }) }));
beforeEach(() => { vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('unreachable'))); });
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.useRealTimers(); vi.unstubAllGlobals(); mocks.userID = 'user-1'; });
function mount() {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
    return render(<ThemeProvider><GatewayInstallCommand /></ThemeProvider>);
}

test('shows and copies individual management commands without installing or starting polling', async () => {
    mocks.copy.mockResolvedValue(true);
    mount();
    expect(screen.getByRole('region', { name: '安装后常用命令' })).toBeTruthy();
    expect(screen.getByText(/无需依次执行/)).toBeTruthy();
    expect(screen.getByText(/保留配置和账号绑定/)).toBeTruthy();
    for (const action of ['start', 'stop', 'status', 'restart']) {
        const command = `codriver-gateway ${action}`;
        expect(screen.getByText(command)).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: `复制 ${command}` }));
        await waitFor(() => expect(mocks.copy).toHaveBeenLastCalledWith(command));
    }
    expect(mocks.get).not.toHaveBeenCalled();
    expect(mocks.post).not.toHaveBeenCalled();
    expect(fetch).not.toHaveBeenCalled();
});

test('installation never offers binding and copies a token-free command', async () => {
    mocks.get.mockResolvedValue({ data: { install_command: 'nohup ./install.sh > /tmp/gateway.log 2>&1 &' } });
    mocks.copy.mockResolvedValue(true);
    mount();
    expect(mocks.post).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '重新绑定并覆盖' })).toBeNull();
    expect(screen.getByText(/保留已有配置和账号连接/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '获取安装提示词' }));
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(mocks.get).toHaveBeenCalledWith('/api/gateway/config');
    expect(mocks.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '复制安装提示词' }));
    await waitFor(() => expect(mocks.copy).toHaveBeenCalledWith(expect.stringContaining('<platform-install-command>\nnohup ./install.sh > /tmp/gateway.log 2>&1 &\n</platform-install-command>')));
});
test('configuration read failure can retry without requesting binding credentials', async () => {
    mocks.get.mockRejectedValueOnce(new Error('unavailable')).mockResolvedValueOnce({ data: { install_command: 'retry-command' } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '获取安装提示词' }));
    await screen.findByText(/无法读取安装命令/);
    expect(screen.queryByRole('button', { name: '复制安装提示词' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '获取安装提示词' }));
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(mocks.post).not.toHaveBeenCalled();
});

test('missing configured command reports an error', async () => {
    mocks.get.mockResolvedValue({ data: { install_command: '   ' } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '获取安装提示词' }));
    await screen.findByText(/无法读取安装命令/);
    expect(screen.queryByRole('button', { name: '复制安装提示词' })).toBeNull();
    expect(mocks.post).not.toHaveBeenCalled();
});

test('checks health and target version, not just an already running old gateway', async () => {
    mocks.get.mockResolvedValue({ data: { install_command: 'install', latest_version: '0.4.3' } });
    let version = '0.4.2';
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify({ code: 200, data: url.endsWith('/api/health') ? { status: 'ok' } : { gateway_version: version } }), { status: 200, headers: { 'Content-Type': 'application/json' } })));
    mount();
    fireEvent.click(screen.getByRole('button', { name: '获取安装提示词' }));
    fireEvent.click(await screen.findByRole('button', { name: '检查安装结果' }));
    await screen.findByText(/等待目标版本 0.4.3/);
    expect(screen.queryByText(/已就绪/)).toBeNull();
    version = '0.4.3';
    fireEvent.click(screen.getByRole('button', { name: '检查安装结果' }));
    await screen.findByText(/Gateway 0.4.3 已就绪/);
    expect(mocks.post).not.toHaveBeenCalled();
});

test('browser access failure does not claim installation failed', async () => {
    mocks.get.mockResolvedValue({ data: { install_command: 'install', latest_version: '0.4.3' } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '获取安装提示词' }));
    fireEvent.click(await screen.findByRole('button', { name: '检查安装结果' }));
    await screen.findByText(/不代表安装失败/);
    expect(screen.queryByText(/已就绪/)).toBeNull();
});
