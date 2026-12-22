import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { Sidebar } from './sidebar';

vi.mock('./SidebarFooter', () => ({ SidebarFooter: () => null }));
vi.mock('./SidebarSpaceSelect', () => ({ SidebarSpaceSelect: () => null }));
vi.mock('@/api/notificationsApi', () => ({ useNotificationUnreadIndicator: () => ({ data: { hasUnread: true } }) }));

const defaults = {
    width: '200px', collapsed: false,
    items: [{ key: '/', label: '工作台', icon: <svg /> }, { key: '/projects', label: '项目管理', icon: <svg /> }],
    selectedKey: '/', currentPath: '/', collapsedGroups: new Set<string>(), spaces: [], spacesLoading: false,
    selectedSpaceId: '', currentUser: null, agentVisible: false, agentEntryEnabled: false, themeMode: 'light' as const,
    onCollapsedChange: vi.fn(), onToggleGroup: vi.fn(), onSelectMenu: vi.fn(), onSelectSpace: vi.fn(),
    onToggleAgentEntry: vi.fn(), onThemeModeChange: vi.fn(), onDesktopAction: vi.fn(), onLogout: vi.fn(), onOpenCommandPalette: vi.fn(),
};

describe('sidebar quick actions', () => {
    it('groups a single workbench entry, icon search and inbox in order and preserves actions and hrefs', async () => {
        const onSelectMenu = vi.fn();
        const onOpenCommandPalette = vi.fn();
        const view = render(<MemoryRouter><Sidebar {...defaults} getMenuHref={key => `${key}?spaceId=s1`} onSelectMenu={onSelectMenu} onOpenCommandPalette={onOpenCommandPalette} /></MemoryRouter>);
        const workbench = screen.getByRole('link', { name: '工作台' });
        const search = screen.getByRole('button', { name: '搜索' });
        const inbox = screen.getByRole('link', { name: '消息中心，有未读消息' });
        expect([...view.container.querySelectorAll('.sidebar-quick-actions a, .sidebar-quick-actions button')]).toEqual([workbench, search, inbox]);
        expect(screen.getAllByRole('link', { name: '工作台' })).toHaveLength(1);
        expect(workbench.getAttribute('href')).toBe('/?spaceId=s1');
        expect(workbench.getAttribute('aria-current')).toBe('page');
        expect(search.textContent).toBe('');
        expect(search.querySelector('svg')).not.toBeNull();
        fireEvent.click(workbench, { metaKey: true });
        expect(onSelectMenu).not.toHaveBeenCalled();
        await userEvent.click(workbench);
        expect(onSelectMenu).toHaveBeenCalledExactlyOnceWith('/');
        search.focus();
        await userEvent.keyboard('{Enter}');
        expect(onOpenCommandPalette).toHaveBeenCalledTimes(1);
        expect(inbox.getAttribute('href')).toBe('/notifications');
    });

    it('orders collapsed actions as search, inbox and workbench, retaining navigation labels and keyboard order', async () => {
        const view = render(<MemoryRouter><Sidebar {...defaults} collapsed width="60px" /></MemoryRouter>);
        const search = screen.getByRole('button', { name: '搜索' });
        const inbox = screen.getByRole('link', { name: '消息中心，有未读消息' });
        const workbench = screen.getByRole('link', { name: '工作台' });
        expect([...view.container.querySelectorAll('.sidebar-quick-actions a, .sidebar-quick-actions button')]).toEqual([search, inbox, workbench]);
        search.focus();
        await userEvent.tab();
        expect(document.activeElement).toBe(inbox);
        await userEvent.tab();
        expect(document.activeElement).toBe(workbench);
        expect(workbench.textContent).toBe('工作台');
        expect(screen.getByRole('link', { name: '项目管理' }).textContent).toBe('项目管理');
        expect(screen.getByRole('button', { name: '搜索' }).textContent).toBe('');
        expect(screen.getByRole('link', { name: '消息中心，有未读消息' }).textContent).toBe('');
    });
});
