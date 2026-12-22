import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Link, MemoryRouter, Route, Routes } from 'react-router-dom';
import { Layout } from './index';
import { PageHeader } from './PageHeader';
import { SIDEBAR_WIDTH_KEY } from './SidebarResizeHandle';

vi.mock('@/app/session', () => ({ useSession: () => ({ me: {
    user: { name: '测试管理员', accountLabel: 'test' }, role: 'admin', moduleKeys: [],
} }) }));
function mount() { return render(<MemoryRouter><Layout /></MemoryRouter>); }
beforeEach(() => {
    localStorage.clear();
    document.documentElement.dataset.theme = 'light';
    document.documentElement.classList.remove('dark');
});
afterEach(() => vi.unstubAllGlobals());

it('shows one route heading with working actions in the header and replaces them on navigation', async () => {
    const add = vi.fn();
    render(<MemoryRouter initialEntries={['/access']}><Routes>
        <Route element={<Layout />}>
            <Route path="access" element={<>
                <PageHeader title="人员权限" action={<button onClick={add}>添加成员</button>} />
                <Link to="/audit">前往记录</Link>
            </>} />
            <Route path="audit" element={<PageHeader title="操作记录" action={<button>刷新</button>} />} />
        </Route>
    </Routes></MemoryRouter>);
    const header = within(screen.getByRole('banner'));
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(header.getByRole('heading', { name: '人员权限' })).toBeTruthy();
    await userEvent.click(header.getByRole('button', { name: '添加成员' }));
    expect(add).toHaveBeenCalledOnce();
    await userEvent.click(screen.getByRole('link', { name: '前往记录' }));
    expect(header.getByRole('heading', { name: '操作记录' })).toBeTruthy();
    expect(header.getByRole('button', { name: '刷新' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '添加成员' })).toBeNull();
});

it('resizes by pointer, clamps limits, persists width and restores it after collapse and remount', async () => {
    vi.stubGlobal('PointerEvent', MouseEvent);
    const view = mount();
    const handle = screen.getByRole('separator', { name: '调整侧栏宽度' });
    Object.defineProperty(handle, 'setPointerCapture', { value: vi.fn() });
    expect(handle.getAttribute('aria-valuenow')).toBe('208');
    fireEvent.pointerDown(handle, { button: 0, clientX: 208 });
    fireEvent.pointerMove(handle, { clientX: 280 });
    expect(handle.getAttribute('aria-valuenow')).toBe('280');
    fireEvent.pointerMove(handle, { clientX: 900 });
    expect(handle.getAttribute('aria-valuenow')).toBe('320');
    fireEvent.pointerUp(handle);
    fireEvent.pointerMove(handle, { clientX: 250 });
    expect(handle.getAttribute('aria-valuenow')).toBe('320');
    expect(localStorage.getItem(SIDEBAR_WIDTH_KEY)).toBe('320');
    const collapse = screen.getByRole('button', { name: '折叠侧栏' });
    expect(collapse.closest('aside')).toBeTruthy();
    expect(within(screen.getByRole('banner')).queryByRole('button', { name: '折叠侧栏' })).toBeNull();
    await userEvent.click(collapse);
    expect(screen.queryByRole('separator')).toBeNull();
    expect(screen.getByLabelText('账号：测试管理员')).toBeTruthy();
    const expand = screen.getByRole('button', { name: '展开侧栏' });
    expect(expand.closest('aside')).toBeTruthy();
    expect(document.activeElement).toBe(expand);
    await userEvent.keyboard('{Enter}');
    expect(screen.getByRole('separator').getAttribute('aria-valuenow')).toBe('320');
    view.unmount();
    mount();
    expect(screen.getByRole('separator').getAttribute('aria-valuenow')).toBe('320');
});

it('supports keyboard resize, reset and invalid stored preferences', () => {
    localStorage.setItem(SIDEBAR_WIDTH_KEY, 'invalid');
    mount();
    const handle = screen.getByRole('separator');
    expect(handle.getAttribute('aria-valuenow')).toBe('208');
    fireEvent.keyDown(handle, { key: 'ArrowRight' });
    expect(handle.getAttribute('aria-valuenow')).toBe('216');
    fireEvent.keyDown(handle, { key: 'Home' });
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });
    expect(handle.getAttribute('aria-valuenow')).toBe('184');
    fireEvent.keyDown(handle, { key: 'End' });
    expect(handle.getAttribute('aria-valuenow')).toBe('320');
    fireEvent.doubleClick(handle);
    expect(localStorage.getItem(SIDEBAR_WIDTH_KEY)).toBe('208');
});

it('keeps theme switching inside the account menu, persists it and returns focus', async () => {
    mount();
    const account = screen.getByLabelText('账号：测试管理员');
    expect(account.closest('aside')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /切换到.*模式/ })).toBeNull();
    await userEvent.click(account);
    const theme = within(screen.getByRole('menu')).getByRole('menuitem', { name: '切换到深色模式' });
    theme.focus();
    await userEvent.keyboard('{Enter}');
    expect(document.documentElement.dataset.theme).toBe('dark');
    expect(localStorage.getItem('aicp-theme-mode')).toBe('dark');
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(account);
    await userEvent.click(account);
    expect(screen.getByRole('menuitem', { name: '切换到浅色模式' })).toBeTruthy();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(account);
});

it('keeps mobile and desktop theme controls in sync after closing navigation', async () => {
    document.documentElement.dataset.theme = 'light';
    mount();
    await userEvent.click(screen.getByRole('button', { name: '打开导航' }));
    await userEvent.click(within(screen.getByRole('dialog', { name: '后台导航' })).getByLabelText('账号：测试管理员'));
    await userEvent.click(screen.getByRole('menuitem', { name: '切换到深色模式' }));
    await userEvent.click(screen.getByRole('button', { name: '关闭' }));
    await userEvent.click(screen.getByLabelText('账号：测试管理员'));
    await userEvent.click(screen.getByRole('menuitem', { name: '切换到浅色模式' }));
    expect(document.documentElement.dataset.theme).toBe('light');
});

it('syncs theme changes from other tabs while the account menu is closed', async () => {
    mount();
    fireEvent(window, new StorageEvent('storage', { key: 'aicp-theme-mode', newValue: 'dark' }));
    expect(document.documentElement.dataset.theme).toBe('dark');
    await userEvent.click(screen.getByLabelText('账号：测试管理员'));
    expect(screen.getByRole('menuitem', { name: '切换到浅色模式' })).toBeTruthy();
});

it('shows the full account and reports clipboard success or failure without closing the menu', async () => {
    const user = userEvent.setup();
    const write = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue();
    mount();
    await user.click(screen.getByLabelText('账号：测试管理员'));
    const menu = within(screen.getByRole('menu'));
    expect(menu.getByText('测试管理员')).toBeTruthy();
    expect(menu.getByText('test')).toBeTruthy();
    await user.click(menu.getByRole('menuitem', { name: '复制账号' }));
    expect(write).toHaveBeenCalledWith('test');
    expect(await screen.findByRole('status')).toHaveProperty('textContent', '账号已复制');
    write.mockRejectedValueOnce(new Error('denied'));
    await user.click(menu.getByRole('menuitem', { name: '复制账号' }));
    expect(await screen.findByText('复制失败，请手动选择账号复制')).toBeTruthy();
    await user.keyboard('{Escape}');
    expect(document.activeElement).toBe(screen.getByLabelText('账号：测试管理员'));
    write.mockRestore();
});


it('follows the Codrive preference on focus and does not echo received changes back to storage', () => {
    localStorage.setItem('aicp-theme-mode', 'dark');
    localStorage.setItem('codrive-console-theme', 'light');
    mount();
    expect(document.documentElement.dataset.theme).toBe('dark');
    const persist = vi.spyOn(Storage.prototype, 'setItem');
    fireEvent(window, new StorageEvent('storage', {key: 'aicp-theme-mode', newValue: 'light'}));
    expect(document.documentElement.dataset.theme).toBe('light');
    expect(persist).not.toHaveBeenCalled();
    fireEvent(window, new Event('focus'));
    expect(document.documentElement.dataset.theme).toBe('dark');
    expect(document.documentElement.style.colorScheme).toBe('dark');
    expect(localStorage.getItem('codrive-console-theme')).toBe('light');
});
