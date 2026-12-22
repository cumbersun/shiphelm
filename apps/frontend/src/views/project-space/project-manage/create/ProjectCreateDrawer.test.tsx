import { ThemeProvider } from '@gate/gate-ui';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import { ProjectCreateDrawer } from './ProjectCreateDrawer';

// Exercise real Form, personnel selectors, Portal and drawer event propagation.
vi.mock('@gate/gate-ui', async (original) => ({
    ...await original<typeof import('@gate/gate-ui')>(),
    showNotification: vi.fn(),
}));
vi.unmock('@gate/popover');
const api = vi.hoisted(() => ({
    create: vi.fn(),
    users: [{ id: 'one', username: '人员一' }, { id: 'two', username: '人员二' }],
    user: { userId: 'one', username: '人员一' },
    orderOptions: (options: unknown) => options,
    emptyList: [],
}));
vi.mock('@/api/requirementApi', () => ({
    useCreateProjectMutation: () => ({ mutateAsync: api.create, isPending: false }),
    useUsersQuery: () => ({ data: { list: api.users }, isLoading: false, isFetching: false }),
    useProjectsQuery: () => ({ data: { list: api.emptyList } }),
}));
vi.mock('@/api/projectEnumApi', () => ({ useProjectEnumsQuery: () => ({ data: undefined }) }));
vi.mock('@/api/parentBusinessApi', async (original) => ({
    ...await original<typeof import('@/api/parentBusinessApi')>(),
    useBusinessTreeQuery: () => ({ data: { list: api.emptyList }, isLoading: false }),
}));
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (select: (state: { user: typeof api.user }) => unknown) => select({ user: api.user }),
}));
vi.mock('@/ui/useUserPickerOrder', () => ({
    useUserPickerOrder: () => ({ orderOptions: api.orderOptions, rememberPicks: vi.fn() }),
    pickAddedUserIds: () => [],
}));
vi.mock('@/ui', async () => ({
    RightDrawer: (await import('@/ui/RightDrawer')).RightDrawer,
    FileUpload: () => null,
}));
vi.mock('@/components/rich-text-editor', () => ({ RichTextEditor: () => null }));
vi.mock('@/components/WindowTopBar', () => ({ isDesktopClient: () => false }));
vi.mock('./ProjectTagEditor', () => ({ ProjectTagEditor: () => null }));

beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});
beforeEach(() => api.create.mockReset().mockResolvedValue({ id: 'created' }));

async function setup() {
    const close = vi.fn();
    const created = vi.fn();
    render(<ThemeProvider><ProjectCreateDrawer open spaceId="space" onClose={close} onCreated={created} /></ThemeProvider>);
    await act(async () => { await new Promise(requestAnimationFrame); });
    fireEvent.change(screen.getByPlaceholderText('请输入项目名称'), { target: { value: '保留的项目草稿' } });
    return { user: userEvent.setup(), close, created };
}

it.each(['选择 PMO', '选择PDO', '选择TO', '选择QCO'])(
    '%s 搜索框 Esc 只关闭人员下拉，保留标题与人员且不提交', async (label) => {
        const { user, close } = await setup();
        fireEvent.click(await screen.findByRole('button', { name: label }));
        const listbox = await screen.findByRole('listbox');
        // The member menu must escape the scrolling sidebar so it cannot be clipped or move its scroll position.
        expect(listbox.closest('[data-property-sidebar]')).toBeNull();
        const search = listbox.closest('.mantine-Combobox-dropdown')!.querySelector('input')!;
        await user.type(search, '人员');
        await user.keyboard('{Escape}');
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        expect(close).not.toHaveBeenCalled();
        expect(screen.getByPlaceholderText('请输入项目名称')).toHaveProperty('value', '保留的项目草稿');
        expect(api.create).not.toHaveBeenCalled();
        fireEvent.click(await screen.findByRole('button', { name: label }));
        const reopened = await screen.findByRole('listbox');
        expect(reopened.closest('.mantine-Combobox-dropdown')!.querySelector('input')).toHaveProperty('value', '');
        fireEvent.keyDown(reopened, { key: 'Escape' });
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
    },
);

it.each(['选择PDO', '选择TO', '选择QCO'])(
    '%s 选项上 Esc 保留多选草稿；再次选择后只在创建时提交', async (label) => {
        const { user, close, created } = await setup();
        fireEvent.click(await screen.findByRole('button', { name: label }));
        const option = await screen.findByRole('option', { name: /人员二/ });
        await user.click(option);
        fireEvent.keyDown(option, { key: 'Escape' });
        await waitFor(() => expect(screen.queryByRole('option', { name: /人员二/ })).toBeNull());
        expect(close).not.toHaveBeenCalled();
        expect(api.create).not.toHaveBeenCalled();
        expect(screen.getByPlaceholderText('请输入项目名称')).toHaveProperty('value', '保留的项目草稿');
        fireEvent.click(await screen.findByRole('button', { name: label }));
        expect((await screen.findByRole('option', { name: /人员二/ })).getAttribute('aria-selected')).toBe('true');
        await user.click(screen.getByRole('option', { name: /人员一/ }));
        // Outside click closes the menu without dismissing the form.
        await user.click(screen.getByRole('heading', { name: '新建项目' }));
        await waitFor(() => expect(screen.queryByRole('option', { name: /人员二/ })).toBeNull());
        expect(close).not.toHaveBeenCalled();
        expect(api.create).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', { name: '创建' }));
        await waitFor(() => expect(api.create).toHaveBeenCalledOnce());
        expect(api.create.mock.calls[0][0]).toMatchObject({
            name: '保留的项目草稿',
            ownerUserId: ['one'],
            members: [
                { roleKey: 'PMO', memberType: 'OWNER', users: ['one'] },
                { roleKey: label.slice(2), memberType: 'OWNER', users: ['two', 'one'] },
            ],
        });
        expect(created).toHaveBeenCalledOnce();
    },
);

it('PMO 单选后立即关闭；没有下拉时 Esc 仍沿用原有关闭表单规则', async () => {
    const { user, close } = await setup();
    fireEvent.click(await screen.findByRole('button', { name: '选择 PMO' }));
    await user.click(await screen.findByRole('option', { name: /人员二/ }));
    await waitFor(() => expect(screen.queryByRole('option', { name: /人员二/ })).toBeNull());
    expect(close).not.toHaveBeenCalled();
    expect(api.create).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: '选择 PMO' }));
    expect((await screen.findByRole('option', { name: /人员二/ })).getAttribute('aria-selected')).toBe('true');
    await user.click(screen.getByRole('heading', { name: '新建项目' }));
    fireEvent.keyDown(screen.getByPlaceholderText('请输入项目名称'), { key: 'Escape' });
    expect(close).toHaveBeenCalledOnce();
    expect(api.create).not.toHaveBeenCalled();
});
