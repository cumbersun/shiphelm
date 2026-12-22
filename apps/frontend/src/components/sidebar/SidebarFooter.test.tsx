import { useState, type ReactNode } from 'react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { render as renderUI, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { SidebarFooter } from './SidebarFooter';

vi.mock('@/components/GatewayProxyPanel', () => ({ GatewayProxyCollapsedButton: () => <button>代理配置</button> }));
vi.mock('@gate/gate-ui', () => ({
    Avatar: ({ name }: { name?: string }) => <span>{name?.slice(0, 1)}</span>,
    Switch: (props: React.InputHTMLAttributes<HTMLInputElement>) => <input {...props} type="checkbox" role="switch" />,
}));
const currentUser = { userId: 'test', user_key: 'test', username: '很长的测试用户名与团队名称', department: '部门 / 二级团队 / 三级团队', roles: [], is_super_admin: false };
const defaults = { collapsed: false, currentUser, agentVisible: true, agentEntryEnabled: true, themeMode: 'light' as const, onToggleAgentEntry: vi.fn(), onThemeModeChange: vi.fn(), onDesktopAction: vi.fn(), onLogout: vi.fn() };

function StatefulFooter({ onToggle = vi.fn() }: { onToggle?: (value: boolean) => void }) {
    const [enabled, setEnabled] = useState(true);
    const [theme, setTheme] = useState<'light' | 'dark'>('light');
    return <SidebarFooter {...defaults} agentEntryEnabled={enabled} themeMode={theme} onThemeModeChange={setTheme} onToggleAgentEntry={(next) => { onToggle(next); setEnabled(next); }} />;
}

function LocationProbe() {
    return <output data-testid="location">{useLocation().pathname}</output>;
}

function render(children: ReactNode) {
    return renderUI(<MemoryRouter>{children}<LocationProbe /></MemoryRouter>);
}

async function openMenu() {
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: '个人菜单' }));
    return user;
}

describe('avatar menu', () => {
    it.each([true, false, undefined])('keeps the internal ISH entry hidden when ishAdmin is %s', async (ishAdmin) => {
        render(<SidebarFooter {...defaults} currentUser={{ ...currentUser, features: { ishAdmin } }} />);
        await openMenu();
        expect(screen.queryByRole('button', { name: 'ISH 专家平台' })).toBeNull();
        expect(screen.getByRole('button', { name: 'Webhook' }).nextElementSibling)
            .toBe(screen.getByRole('button', { name: '切换为深色' }));
    });

    it('keeps the Webhook entry and closes the renewed menu after navigation', async () => {
        render(<SidebarFooter {...defaults} />);
        const user = await openMenu();
        await user.click(screen.getByRole('button', { name: 'Webhook' }));
        expect(screen.getByTestId('location').textContent).toBe('/webhooks');
        expect(screen.getByRole('button', { name: '个人菜单' }).getAttribute('aria-expanded')).toBe('false');
    });

    it('opens by keyboard, moves focus inside, and restores it on Escape', async () => {
        render(<SidebarFooter {...defaults} collapsed />);
        const user = userEvent.setup();
        const trigger = screen.getByRole('button', { name: '个人菜单' });
        trigger.focus();
        await user.keyboard('{Enter}');
        const popup = await screen.findByRole('dialog', { name: '个人菜单' });
        expect(popup.contains(document.activeElement)).toBe(true);
        expect(trigger.getAttribute('aria-expanded')).toBe('true');
        await user.keyboard('{Escape}');
        await waitFor(() => expect(document.activeElement).toBe(trigger));
        expect(trigger.getAttribute('aria-expanded')).toBe('false');
    });

    it('toggles Abee exactly once from the text, switch, or keyboard and stays open', async () => {
        const onToggle = vi.fn();
        render(<StatefulFooter onToggle={onToggle} />);
        const user = await openMenu();
        await user.click(screen.getByText('显示 Abee 助手'));
        const toggle = screen.getByRole('switch', { name: '显示 Abee 助手' });
        expect((toggle as HTMLInputElement).checked).toBe(false);
        expect(onToggle.mock.calls).toEqual([[false]]);
        await user.click(toggle);
        expect(onToggle.mock.calls).toEqual([[false], [true]]);
        toggle.focus();
        await user.keyboard(' ');
        expect(onToggle.mock.calls).toEqual([[false], [true], [false]]);
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('executes theme changes with Enter and Space while showing the next action', async () => {
        render(<StatefulFooter />);
        const user = await openMenu();
        screen.getByRole('button', { name: '切换为深色' }).focus();
        await user.keyboard('{Enter}');
        expect(screen.getByRole('button', { name: '切换为浅色' })).toBe(document.activeElement);
        await user.keyboard(' ');
        expect(screen.getByRole('button', { name: '切换为深色' })).toBe(document.activeElement);
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('supports keyboard actions without invoking real download or logout services', async () => {
        const onDesktopAction = vi.fn();
        const onLogout = vi.fn();
        render(<SidebarFooter {...defaults} onDesktopAction={onDesktopAction} onLogout={onLogout} />);
        const user = await openMenu();
        screen.getByRole('button', { name: '下载客户端' }).focus();
        await user.keyboard('{Enter}');
        expect(onDesktopAction).toHaveBeenCalledTimes(1);
        await openMenu();
        screen.getByRole('button', { name: '退出登录' }).focus();
        await user.keyboard(' ');
        expect(onLogout).toHaveBeenCalledTimes(1);
    });

    it('exposes complete account details and hides unavailable Abee controls', async () => {
        render(<SidebarFooter {...defaults} agentVisible={false} />);
        await openMenu();
        const popup = within(screen.getByRole('dialog'));
        expect(popup.getByText(currentUser.username).getAttribute('title')).toBe(currentUser.username);
        expect(popup.getByText(currentUser.department).getAttribute('title')).toBe(currentUser.department);
        expect(popup.queryByRole('switch')).toBeNull();
    });
});
