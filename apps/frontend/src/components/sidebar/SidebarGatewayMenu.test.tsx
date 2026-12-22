import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { GatewayStatusData } from '@/api/gatewayApi';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { GatewayProxyCollapsedButton } from '../GatewayProxyPanel';

const gateway = vi.hoisted(() => ({ refetch: vi.fn(), mutateAsync: vi.fn(), state: 'unconfigured', fatal: false, recommended: false, data: null as GatewayStatusData | null }));
afterEach(() => { gateway.fatal = false; gateway.recommended = false; gateway.state = 'unconfigured'; gateway.data = null; vi.clearAllMocks(); });
vi.mock('@/api/gatewayApi', async original => ({
    ...await original<typeof import('@/api/gatewayApi')>(),
    useGatewayConfigQuery: () => ({ data: null }),
    resolveLocalGatewayUrl: () => 'http://gateway.local',
    useGatewayStatusQuery: () => ({ data: gateway.data, isFetched: true, isFetching: false, isError: false, refetch: gateway.refetch }),
    useSetGatewayEnabledMutation: () => ({ isPending: false, mutateAsync: gateway.mutateAsync }),
    getGatewayProxyState: () => gateway.state,
    getGatewayUpgradeNotice: () => gateway.fatal ? '当前 Gateway 版本已不受支持，请更新后使用' : gateway.recommended ? '当前代理版本较低，建议升级' : null,
    isGatewayVersionFatal: () => gateway.fatal,
    LOCAL_GATEWAY_STATUS_REFRESH_EVENT: 'gateway-refresh',
}));
vi.mock('@/ui', () => {
    const Dialog = Object.assign(() => null, { Content: () => null, Header: () => null, Body: () => null });
    return { Dialog, InlineLoading: () => <span>检测中</span> };
});
// Shared flow has its own API-boundary tests; this suite verifies the menu entry and focus.
vi.mock('../gateway-connection/GatewayConnectionDialog', () => ({ GatewayConnectionDialog: ({ open, initialView }: { open: boolean; initialView?: string }) => open ? <div role="dialog" aria-label="本机连接" data-view={initialView} /> : null }));
vi.mock('@gate/gate-ui', () => ({
    Badge: () => <span />,
    Button: ({ children, onClick }: { children: ReactNode; onClick?: () => void }) => <button onClick={onClick}>{children}</button>,
    Divider: () => <hr />,
    Switch: ({ checked, onChange, 'aria-label': label }: { checked: boolean; onChange: () => void; 'aria-label'?: string }) => <input type="checkbox" role="switch" aria-label={label} checked={checked} onChange={onChange} />,
    Tooltip: ({ children }: { children: ReactNode }) => children,
    Modal: ({ opened, title, children, onClose }: { opened: boolean; title: string; children: ReactNode; onClose: () => void }) => opened ? <div role="dialog" aria-label={title}>{children}<button onClick={onClose}>关闭</button></div> : null,
    notifications: { show: vi.fn(), update: vi.fn() },
    showNotification: vi.fn(),
}));

function renderMenu() {
    render(<QueryClientProvider client={new QueryClient()}><GatewayProxyCollapsedButton /></QueryClientProvider>);
}

describe('sidebar gateway menu', () => {
    it('labels unsupported versions as needing updates and offers the upgrade entry', async () => {
        gateway.fatal = true;
        renderMenu();
        await userEvent.setup().click(screen.getByRole('button', { name: '代理配置：需要更新' }));
        expect((await screen.findAllByText('当前 Gateway 版本已不受支持，请更新后使用')).length).toBeGreaterThan(0);
        expect(screen.getByRole('button', { name: '更新 Codrive CLI' })).toBeTruthy();
        expect(gateway.mutateAsync).not.toHaveBeenCalled();
    });
    it('opens by keyboard and restores focus on Escape without changing gateway state', async () => {
        renderMenu();
        const user = userEvent.setup();
        const trigger = screen.getByRole('button', { name: '代理配置：未配置' });
        trigger.focus();
        await user.keyboard('{Enter}');
        const menu = await screen.findByRole('dialog', { name: '代理状态' });
        expect(within(menu).getByText('未配置')).toBeTruthy();
        expect(menu.contains(document.activeElement)).toBe(true);
        await user.keyboard('{Escape}');
        await waitFor(() => expect(document.activeElement).toBe(trigger));
        expect(trigger.getAttribute('aria-expanded')).toBe('false');
        expect(gateway.mutateAsync).not.toHaveBeenCalled();
    });

    it('keeps the existing setup entry available from the status menu', async () => {
        renderMenu();
        const user = userEvent.setup();
        await user.click(screen.getByRole('button', { name: '代理配置：未配置' }));
        const menu = await screen.findByRole('dialog', { name: '代理状态' });
        await user.click(within(menu).getByRole('button', { name: '配置连接' }));
        expect(await screen.findByRole('dialog', { name: '本机连接' })).toBeTruthy();
        expect(gateway.mutateAsync).not.toHaveBeenCalled();
    });
});


it.each([false, true])('preserves GUI/CLI, version, switch and update flow (required=%s)', async required => {
    gateway.state = 'connected';
    gateway.fatal = required;
    gateway.recommended = !required;
    gateway.data = { enabled: true, gateway_version: '0.4.3', latest_version: '0.5.0', platforms: [
        { name: 'cursor', mode: 'gui', status: 'installed' },
        { name: 'cursor-cli', mode: 'cli', status: 'installed' },
        { name: 'claude', mode: 'gui', status: 'installed' },
        { name: 'codex', mode: 'gui', status: 'installed' },
        { name: 'claude', mode: 'cli', status: 'installed' },
    ] };
    renderMenu();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: required ? '代理配置：需要更新' : '代理配置：建议更新' }));
    const menu = await screen.findByRole('dialog', { name: '代理状态' });
    for (const name of ['Cursor GUI', 'Cursor CLI', 'Claude GUI', 'Codex GUI', 'Claude CLI']) expect(within(menu).getByText(name)).toBeTruthy();
    expect(within(menu).getByText('当前版本 0.4.3 · 最新版本 0.5.0')).toBeTruthy();
    expect(within(menu).getByRole('link', { name: '本机服务地址：http://gateway.local' }).getAttribute('href')).toBe('http://gateway.local');
    expect(within(menu).getByRole('switch', { name: '启用本地代理' }).getAttribute('aria-checked') ?? (within(menu).getByRole('switch') as HTMLInputElement).checked).toBe(true);
    await user.click(within(menu).getByRole('button', { name: '更新 Codrive CLI' }));
    expect((await screen.findByRole('dialog', { name: '本机连接' })).getAttribute('data-view')).toBe('update');
    expect(gateway.mutateAsync).not.toHaveBeenCalled();
});
