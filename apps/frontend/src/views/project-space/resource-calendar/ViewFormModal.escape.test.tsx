import { useState } from 'react';
import { ThemeProvider } from '@gate/gate-ui';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it, vi } from 'vitest';
import { ScheduleViewFormModal } from './ViewFormModal';
import type { CreateViewFormState, PeopleGroupOption } from './types';

vi.unmock('@gate/gate-ui');
vi.unmock('@gate/popover');
const data = vi.hoisted(() => ({ users: [{ id: 'one', username: '成员甲' }], groups: [], orderOptions: (items: unknown) => items }));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: data.users }, isFetching: false }) }));
vi.mock('@/api/userGroupApi', () => ({ useUserGroupsQuery: () => ({ data: { list: data.groups }, isFetching: false }) }));
vi.mock('@/ui/useUserPickerOrder', () => ({ useUserPickerOrder: () => ({ orderOptions: data.orderOptions, recentOptions: data.groups, rememberPicks: vi.fn() }) }));
const options: PeopleGroupOption[] = [{ value: 'user:one', label: '成员甲', kind: 'user' }];
beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({ matches: false,
        addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});

async function setup() {
    const cancel = vi.fn();
    const save = vi.fn();
    function Form() {
        const [form, setForm] = useState<CreateViewFormState>({ name: '', collaboratorIds: [], visibility: 'members', visibleMemberIds: [], peopleRangeIds: [], dateRange: null });
        return <ThemeProvider><ScheduleViewFormModal open mode="create" spaceId="space" formState={form}
            onFormStateChange={setForm} initialSelectOptions={options} canSave saving={false}
            onCancel={cancel} onSave={() => save(form)} /></ThemeProvider>;
    }
    render(<Form />);
    await act(async () => { await new Promise(requestAnimationFrame); });
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称，如 PD (B端) 排期-PAY'), { target: { value: '保留草稿' } });
    return { user: userEvent.setup(), cancel, save };
}

it.each([
    ['搜索并选择协作者', 'collaboratorIds'],
    ['搜索并选择可见成员或群组', 'visibleMemberIds'],
    ['搜索并选择人员范围', 'peopleRangeIds'],
])('%s: Esc 只关闭菜单，保留选择和名称，仍需点击创建', async (label, field) => {
    const { user, cancel, save } = await setup();
    const trigger = screen.getByRole('button', { name: label });
    await user.click(trigger);
    await user.click(await screen.findByRole('button', { name: /成员甲/ }));
    fireEvent.keyDown(screen.getByPlaceholderText('搜索成员或群组'), { key: 'Escape', isComposing: true });
    expect(trigger.getAttribute('aria-expanded')).toBe('true');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('false'));
    expect(document.activeElement).toBe(trigger);
    expect(cancel).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
    expect(screen.getByPlaceholderText('请输入视图名称，如 PD (B端) 排期-PAY')).toHaveProperty('value', '保留草稿');
    await user.click(trigger);
    expect(trigger.textContent).toContain('成员甲');
    expect(screen.getByPlaceholderText('搜索成员或群组')).toHaveProperty('value', '');
    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(cancel).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '创建' }));
    expect(save).toHaveBeenCalledWith(expect.objectContaining({ name: '保留草稿', [field]: ['user:one'] }));
});

it('日期 Esc 保留已选日期和表单，关闭后再次 Esc 遵循原表单关闭规则', async () => {
    const { user, cancel, save } = await setup();
    const start = screen.getByPlaceholderText('开始日期 - 结束日期');
    await user.click(start);
    await user.click((await screen.findAllByRole('gridcell', { name: '15' }))[0]);
    await user.click((await screen.findAllByRole('gridcell', { name: '20' }))[0]);
    await waitFor(() => expect(screen.queryByRole('grid')).toBeNull());
    const draft = (start as HTMLInputElement).value;
    expect(draft).not.toBe('');
    await user.click(start);
    fireEvent.keyDown(document.body, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('grid')).toBeNull());
    expect(cancel).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
    expect(start).toHaveProperty('value', draft);
    await user.click(start);
    expect(start).toHaveProperty('value', draft);
    fireEvent.keyDown(document.body, { key: 'Escape' });
    await user.click(screen.getByRole('button', { name: '创建' }));
    expect(save.mock.calls[0][0].dateRange).toHaveLength(2);
    await user.click(screen.getByPlaceholderText('请输入视图名称，如 PD (B端) 排期-PAY'));
    await user.keyboard('{Escape}');
    expect(cancel).toHaveBeenCalledTimes(1);
});
