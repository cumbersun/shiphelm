import { useState } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ThemeProvider } from '@gate/gate-ui';
import type { NotificationFilters } from '@/api/notificationsApi';
import { NotificationFilter, NotificationFilterSummary, type NotificationFilterEditing } from './NotificationFilter';

vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
vi.unmock('@gate/popover');
const applied = vi.fn();
function Harness() {
    const [value, setValue] = useState<NotificationFilters>({ category: 'all', scope: 'inbox', unread: false, q: '', projectId: '', includeArchived: false });
    const [editing, onEdit] = useState<NotificationFilterEditing>();
    const props = { value, editing, onEdit, projects: { one: '项目一', two: '项目二' }, authors: { first: '测试同学', abee: 'Abee' }, onApply: (change: Partial<NotificationFilters>) => { applied(change); setValue(old => ({ ...old, ...change })); } };
    return <ThemeProvider><NotificationFilter {...props} /><NotificationFilterSummary {...props} /></ThemeProvider>;
}
beforeEach(() => {
    applied.mockClear();
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => vi.unstubAllGlobals());

it('dismisses both menu levels on one outside click without clearing applied filters', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '筛选消息' }));
    await user.click(screen.getByRole('button', { name: '项目' }));
    await user.click(await screen.findByRole('checkbox', { name: '项目一' }));
    await user.click(document.body);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByRole('group', { name: '已应用筛选条件' }).textContent).toContain('项目一');
});

it('searches and multi-selects projects in a portalled submenu, updates summary immediately and removes a condition', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '筛选消息' }));
    await user.click(screen.getByRole('button', { name: '项目' }));
    const menu = await screen.findByRole('dialog', { name: '筛选项目' });
    expect(screen.getByRole('dialog', { name: '筛选消息' }).contains(menu)).toBe(false);
    await user.type(within(menu).getByRole('textbox', { name: '搜索项目' }), '项目二');
    expect(within(menu).queryByRole('checkbox', { name: '项目一' })).toBeNull();
    await user.click(within(menu).getByRole('checkbox', { name: '项目二' }));
    expect(applied).toHaveBeenLastCalledWith({ projectId: '', projectIds: ['two'] });
    await user.clear(within(menu).getByRole('textbox', { name: '搜索项目' }));
    await user.click(within(menu).getByRole('checkbox', { name: '项目一' }));
    expect(applied).toHaveBeenLastCalledWith({ projectId: '', projectIds: ['two', 'one'] });
    expect(screen.getByRole('group', { name: '已应用筛选条件' }).textContent).toContain('项目二');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '筛选项目' })).toBeNull());
    expect(screen.getByRole('dialog', { name: '筛选消息' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '移除项目筛选' }));
    expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
});

it('combines sender, type and local-calendar dates, closes only the calendar on Escape and clears all conditions', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '筛选消息' }));
    await user.click(screen.getByRole('button', { name: '发送人' }));
    await user.click(await screen.findByRole('checkbox', { name: '测试同学' }));
    await user.click(screen.getByRole('button', { name: '事项类型' }));
    await user.click(await screen.findByRole('checkbox', { name: 'Bug' }));
    await user.click(screen.getByRole('button', { name: '时间范围' }));
    await user.click(await screen.findByRole('button', { name: '今天' }));
    const today = new Date();
    expect(applied).toHaveBeenLastCalledWith({ startAt: new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime(), endAt: new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1).getTime() });
    await user.click(screen.getByPlaceholderText('开始日期'));
    await screen.findByRole('button', { name: 'Previous year' });
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Previous year' })).toBeNull());
    expect(screen.getByRole('dialog', { name: '筛选时间范围' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '筛选时间范围' })).toBeNull());
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const summary = screen.getByRole('group', { name: '已应用筛选条件' });
    expect(summary.textContent).toContain('测试同学'); expect(summary.textContent).toContain('Bug');
    await user.click(screen.getByRole('button', { name: '清空筛选条件' }));
    expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
});
