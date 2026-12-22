import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { CommandPalette } from './CommandPalette';

const mocks = vi.hoisted(() => ({
    copy: vi.fn(),
    deleteFavorite: vi.fn(),
    favoriteList: [] as Array<Record<string, unknown>>,
    putFavorite: vi.fn(),
    saveSpace: vi.fn(),
    scrollIntoView: vi.fn(),
    searchFetching: false,
    searchError: false,
    searchHasMore: false,
    searchInput: undefined as Record<string, unknown> | undefined,
    searchList: [] as Array<Record<string, unknown>>,
    searchPlaceholder: false,
    users: [] as Array<{ id: string; userId?: string; username: string }>,
}));

vi.mock('@/api/globalNavigationApi', () => ({
    fetchGlobalSearch: vi.fn(),
    touchNavigationFavorite: vi.fn().mockResolvedValue(undefined),
    useDeleteNavigationFavoriteMutation: () => ({ mutateAsync: mocks.deleteFavorite, isPending: false }),
    useGlobalSearchQuery: (input: Record<string, unknown>) => {
        mocks.searchInput = input;
        return {
            data: { list: mocks.searchList, total: mocks.searchList.length, hasMore: mocks.searchHasMore, unavailableSources: [] },
            isFetching: mocks.searchFetching,
            isPlaceholderData: mocks.searchPlaceholder,
            isError: mocks.searchError,
            refetch: vi.fn(),
        };
    },
    useNavigationCapabilitiesQuery: () => ({
        data: { canCreateRequirement: true, canCreateBug: true },
        isPending: false,
        isError: false,
    }),
    useNavigationFavoritesQuery: () => ({ data: mocks.favoriteList, refetch: vi.fn() }),
    usePutNavigationFavoriteMutation: () => ({ mutateAsync: mocks.putFavorite, isPending: false }),
}));

vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: () => ({ data: { list: mocks.users }, isFetching: false }),
}));

vi.mock('@/store/selectedProjectSpaceId', () => ({
    saveSelectedProjectSpaceId: mocks.saveSpace,
}));

vi.mock('@/components/sidebar/SidebarMenuItemIcon', () => ({
    SidebarMenuItemIcon: ({ itemKey }: { itemKey: string }) => <span aria-hidden="true" data-sidebar-menu-icon={itemKey}>page</span>,
}));

function LocationProbe() {
    const location = useLocation();
    return <output aria-label="当前位置">{location.pathname}{location.search}</output>;
}

function renderPalette(initialEntry = '/project-space/requirements-v2?spaceId=space-1') {
    const onOpenChange = vi.fn();
    const onSelectSpace = vi.fn();
    const onSwitchSpace = vi.fn();
    render(
        <MemoryRouter initialEntries={[initialEntry]}>
            <CommandPalette
                open
                onOpenChange={onOpenChange}
                currentSpaceId="space-1"
                currentSpaceName="交易空间"
                userId="user-1"
                pages={[
                    { key: '/', title: '工作台' },
                    { key: '/project-space/requirements-v2', title: '需求管理', spaceAware: true },
                ]}
                spaces={[
                    { id: 'space-1', name: '交易空间' },
                    { id: 'space-2', name: '风控空间' },
                ]}
                onSelectSpace={onSelectSpace}
                onSwitchSpace={onSwitchSpace}
            />
            <Routes><Route path="*" element={<LocationProbe />} /></Routes>
        </MemoryRouter>,
    );
    return { onOpenChange, onSelectSpace, onSwitchSpace };
}

beforeEach(() => {
    mocks.copy.mockReset();
    mocks.deleteFavorite.mockReset();
    mocks.deleteFavorite.mockResolvedValue(undefined);
    mocks.favoriteList.splice(0);
    mocks.putFavorite.mockReset();
    mocks.putFavorite.mockResolvedValue(undefined);
    mocks.saveSpace.mockReset();
    mocks.scrollIntoView.mockReset();
    mocks.searchFetching = false;
    mocks.searchError = false;
    mocks.searchHasMore = false;
    mocks.searchInput = undefined;
    mocks.searchList.splice(0);
    mocks.searchPlaceholder = false;
    mocks.users.splice(0);
    localStorage.removeItem('aicp:command-recents:user-1');
    localStorage.removeItem('aicp:command-search-recents:user-1');
    Object.defineProperty(window.HTMLElement.prototype, 'scrollIntoView', {
        configurable: true,
        value: mocks.scrollIntoView,
    });
    Object.defineProperty(window.navigator, 'clipboard', {
        configurable: true,
        value: { writeText: mocks.copy.mockResolvedValue(undefined) },
    });
});

describe('CommandPalette unified slash menu', () => {
    it('renders above an existing page drawer dialog', () => {
        const drawerDialog = document.createElement('div');
        drawerDialog.setAttribute('role', 'dialog');
        document.body.appendChild(drawerDialog);

        renderPalette();

        const paletteInput = screen.getByLabelText('全局搜索');
        const modalRoot = screen.getByTestId('gate-modal');
        drawerDialog.remove();

        expect(paletteInput.closest('[role="dialog"]')).toBeTruthy();
        expect(modalRoot.getAttribute('data-z-index')).toBe(String(APP_OVERLAY_Z_INDEX.commandPalette));
    });

    it('shows search scopes and commands together when / is entered and Backspace exits the menu', () => {
        renderPalette();
        const input = screen.getByLabelText('全局搜索');

        fireEvent.change(input, { target: { value: '/' } });

        expect(screen.getByLabelText('操作搜索')).toBe(input);
        const operationTag = screen.getByText('操作').parentElement as HTMLElement;
        expect(operationTag.className).toContain('bg-[var(--color-bg-tertiary,var(--app-surface-alt))]');
        expect(operationTag.className).not.toContain('border-solid');
        expect(screen.getByText('搜索范围')).toBeTruthy();
        expect(screen.getByText('需求')).toBeTruthy();
        expect(screen.queryByText('/需求')).toBeNull();
        expect(screen.getByText('创建')).toBeTruthy();
        expect(screen.getByText('新建需求')).toBeTruthy();
        expect(screen.getByText('复制对象链接')).toBeTruthy();
        expect(screen.getByText('我的任务')).toBeTruthy();
        expect(screen.getByText('切换空间')).toBeTruthy();

        fireEvent.keyDown(input, { key: 'Backspace' });
        expect(screen.getByLabelText('全局搜索')).toBe(input);
        expect(screen.queryByText('对象操作')).toBeNull();
    });

    it('does not enter the action menu when > is entered', () => {
        renderPalette();
        const input = screen.getByLabelText('全局搜索');
        fireEvent.change(input, { target: { value: '>复制编号' } });

        expect(screen.getByLabelText('全局搜索')).toBe(input);
        expect(screen.queryByText('搜索范围')).toBeNull();
    });

    it('keeps reserved scope words working during incremental slash input', async () => {
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/' } });
        fireEvent.change(screen.getByLabelText('操作搜索'), { target: { value: '需求 支付' } });

        await waitFor(() => expect(screen.getByLabelText('当前仅搜索需求，点击切换')).toBeTruthy());
        expect((screen.getByLabelText('全局搜索') as HTMLInputElement).value).toBe('支付');
    });

    it('runs the existing create-requirement flow from command mode', async () => {
        const { onOpenChange } = renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/新建需求' } });
        fireEvent.click(screen.getByRole('option', { name: /新建需求/ }));

        await waitFor(() => expect(screen.getByLabelText('当前位置').textContent).toContain('/project-space/requirements-v2?spaceId=space-1&create=1'));
        expect(onOpenChange).toHaveBeenCalledWith(false);
    });

    it('copies the complete current-page link without closing the palette', async () => {
        const { onOpenChange } = renderPalette('/project-space/requirements-v2?spaceId=space-1#detail');
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/复制当前页面链接' } });
        fireEvent.click(screen.getByRole('option', { name: /复制当前页面链接/ }));

        await waitFor(() => expect(mocks.copy).toHaveBeenCalledWith(
            new URL('/project-space/requirements-v2?spaceId=space-1#detail', window.location.origin).toString(),
        ));
        expect(onOpenChange).not.toHaveBeenCalledWith(false);
    });

    it('selects a target and copies its number without closing the palette', async () => {
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        const { onOpenChange } = renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/复制编号' } });
        fireEvent.click(screen.getByRole('option', { name: /^复制编号(?!和标题)/ }));
        fireEvent.change(screen.getByLabelText('操作目标搜索'), { target: { value: '支付' } });
        fireEvent.click(await screen.findByRole('option', { name: /支付链路重构/ }));

        await waitFor(() => expect(mocks.copy).toHaveBeenCalledWith('REQ-1024'));
        expect(screen.getByRole('status', { name: '操作反馈' }).textContent).toContain('已复制 REQ-1024');
        expect(onOpenChange).not.toHaveBeenCalledWith(false);
    });

    it('uses the filled operation-tag style for a selected action', () => {
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/复制编号' } });
        fireEvent.click(screen.getByRole('option', { name: /^复制编号(?!和标题)/ }));

        const closeButton = screen.getByRole('button', { name: '返回操作列表，取消复制编号' });
        const tag = closeButton.parentElement as HTMLElement;
        expect(tag.className).toContain('h-7');
        expect(tag.className).toContain('bg-[var(--color-bg-tertiary,var(--app-surface-alt))]');
        expect(tag.className).not.toContain('border-solid');
    });

    it('filters and switches the current space from the space command step', () => {
        const { onSwitchSpace } = renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/切换空间' } });
        fireEvent.click(screen.getByRole('option', { name: /切换空间/ }));
        fireEvent.change(screen.getByLabelText('空间搜索'), { target: { value: '风控' } });
        fireEvent.click(screen.getByRole('option', { name: /风控空间/ }));

        expect(onSwitchSpace).toHaveBeenCalledWith('space-2');
    });

    it('applies the current-user task preset to the existing scoped search', async () => {
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/我的任务' } });
        fireEvent.click(screen.getByRole('option', { name: /我的任务/ }));

        expect(screen.getByLabelText('当前仅搜索任务，点击切换')).toBeTruthy();
        await waitFor(() => expect(mocks.searchInput).toMatchObject({
            currentSpaceId: 'space-1',
            targetType: 'task',
            statuses: ['pending', 'in_progress'],
            personId: 'user-1',
        }));
    });

    it('favorites the selected object and keeps command feedback visible', async () => {
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/收藏对象' } });
        fireEvent.click(screen.getByRole('option', { name: /收藏或取消收藏/ }));
        fireEvent.change(screen.getByLabelText('操作目标搜索'), { target: { value: '支付' } });
        fireEvent.click(await screen.findByRole('option', { name: /支付链路重构/ }));

        await waitFor(() => expect(mocks.putFavorite).toHaveBeenCalledWith({
            targetType: 'requirement',
            targetId: 'requirement-1',
            pageKey: undefined,
            spaceId: 'space-1',
            title: '支付链路重构',
        }));
        expect(screen.getByRole('status', { name: '操作反馈' }).textContent).toContain('已收藏 支付链路重构');
    });

    it('reports a favorite failure instead of announcing a false success', async () => {
        mocks.putFavorite.mockRejectedValueOnce(new Error('offline'));
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/收藏对象' } });
        fireEvent.click(screen.getByRole('option', { name: /收藏或取消收藏/ }));
        fireEvent.change(screen.getByLabelText('操作目标搜索'), { target: { value: '支付' } });
        fireEvent.click(await screen.findByRole('option', { name: /支付链路重构/ }));

        await waitFor(() => expect(screen.getByRole('status', { name: '操作反馈' }).textContent).toContain('收藏失败'));
        expect(screen.getByRole('status', { name: '操作反馈' }).textContent).not.toContain('已收藏');
    });

    it('runs current-object commands without asking the user to search again', async () => {
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        renderPalette('/project-space/requirements-v2?spaceId=space-1&requirementId=requirement-1');
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/复制当前对象编号' } });
        fireEvent.click(await screen.findByRole('option', { name: /复制当前对象编号/ }));

        await waitFor(() => expect(mocks.copy).toHaveBeenCalledWith('REQ-1024'));
        expect(screen.getByRole('status', { name: '操作反馈' }).textContent).toContain('已复制 REQ-1024');
    });

    it.each([
        ['复制对象链接', new URL('/project-space/requirements/requirement-1?spaceId=space-1', window.location.origin).toString()],
        ['复制标题', '支付链路重构'],
        ['复制编号和标题', 'REQ-1024 支付链路重构'],
    ])('supports %s for the selected object', async (commandTitle, expectedValue) => {
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: `/${commandTitle}` } });
        fireEvent.click(screen.getByRole('option', { name: new RegExp(`^${commandTitle}`) }));
        fireEvent.change(screen.getByLabelText('操作目标搜索'), { target: { value: '支付' } });
        fireEvent.click(await screen.findByRole('option', { name: /支付链路重构/ }));

        await waitFor(() => expect(mocks.copy).toHaveBeenCalledWith(expectedValue));
    });

    it('opens a selected object in a new tab', async () => {
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        const openSpy = vi.spyOn(window, 'open').mockImplementation(() => null);
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/在新标签页打开' } });
        fireEvent.keyDown(screen.getByLabelText('操作搜索'), { key: 'Enter' });
        fireEvent.change(screen.getByLabelText('操作目标搜索'), { target: { value: '支付' } });
        await screen.findByRole('option', { name: /支付链路重构/ });
        fireEvent.keyDown(screen.getByLabelText('操作目标搜索'), { key: 'Enter' });

        await waitFor(() => expect(openSpy).toHaveBeenCalledWith(
            '/project-space/requirements/requirement-1?spaceId=space-1&cd_entry=search',
            '_blank',
            'noopener,noreferrer',
        ));
        openSpy.mockRestore();
    });
});

describe('CommandPalette result list', () => {
    it('shows an error state instead of an empty-result state when scoped search fails', async () => {
        mocks.searchError = true;
        renderPalette();

        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/需求 支付' } });

        await waitFor(() => expect(screen.getByText('需求搜索暂不可用')).toBeTruthy());
        expect(screen.queryByText('暂无相关结果')).toBeNull();
        expect(screen.getByRole('button', { name: '重试' })).toBeTruthy();
    });

    it('includes home favorites in arrow-key navigation and executes the active favorite', async () => {
        mocks.favoriteList.push({
            id: 'favorite-1', targetType: 'requirement', targetId: 'requirement-1', title: '支付链路重构',
            spaceId: 'space-1', createdAt: '2026-08-29', updatedAt: '2026-08-29', lastUsedAt: '2026-08-29',
        });
        const { onOpenChange } = renderPalette();
        const input = screen.getByLabelText('全局搜索');

        expect(input.getAttribute('aria-activedescendant')).toBe('command-home-favorite-option-0');
        fireEvent.keyDown(input, { key: 'Enter' });

        await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
        expect(screen.getByLabelText('当前位置').textContent).toContain('/project-space/requirements/requirement-1');
    });

    it('supports arrow and Enter selection in the scope switcher', async () => {
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/需求' } });

        const scopeTrigger = await screen.findByRole('button', { name: '当前仅搜索需求，点击切换' });
        scopeTrigger.focus();
        fireEvent.keyDown(scopeTrigger, { key: 'ArrowDown' });
        const taskOption = await screen.findByRole('option', { name: '/任务' });
        await waitFor(() => expect(document.activeElement).toBe(taskOption));
        fireEvent.keyDown(taskOption, { key: 'Enter' });

        await waitFor(() => expect(screen.getByRole('button', { name: '当前仅搜索任务，点击切换' })).toBeTruthy());
        await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('全局搜索')));
    });

    it('supports arrow and Enter selection in the person filter', async () => {
        mocks.users.push({ id: 'user-2', username: '王小明' });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/需求' } });

        fireEvent.click(await screen.findByRole('button', { name: '参与人' }));
        const personSearch = await screen.findByLabelText('搜索当前空间成员');
        fireEvent.keyDown(personSearch, { key: 'ArrowDown' });
        const currentUserOption = await screen.findByRole('option', { name: '我' });
        await waitFor(() => expect(document.activeElement).toBe(currentUserOption));
        fireEvent.keyDown(currentUserOption, { key: 'ArrowDown' });
        const teammateOption = await screen.findByRole('option', { name: '王小明' });
        await waitFor(() => expect(document.activeElement).toBe(teammateOption));
        fireEvent.keyDown(teammateOption, { key: 'Enter' });

        await waitFor(() => expect(screen.getByRole('button', { name: /王小明/ })).toBeTruthy());
        await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('全局搜索')));
    });

    it('shows at most five recently visited items on the home screen', async () => {
        localStorage.setItem('aicp:command-recents:user-1', JSON.stringify(Array.from({ length: 6 }, (_, index) => ({
            key: `task:recent-${index + 1}:space-1`,
            kind: 'target',
            type: 'task',
            title: `最近任务 ${index + 1}`,
            targetId: `recent-${index + 1}`,
            spaceId: 'space-1',
            score: 0,
        }))));

        renderPalette();

        await waitFor(() => expect(screen.getByText('最近任务 1')).toBeTruthy());
        expect(screen.getByText('最近任务 5')).toBeTruthy();
        expect(screen.queryByText('最近任务 6')).toBeNull();
    });

    it('shows a compact hint when mixed search results are truncated', async () => {
        mocks.searchHasMore = true;
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '支付' } });

        expect(await screen.findByText('还有更多相关结果，继续输入可缩小范围')).toBeTruthy();
    });

    it('does not expose placeholder results from the previous scoped query', async () => {
        mocks.searchFetching = true;
        mocks.searchPlaceholder = true;
        mocks.searchList.push({
            type: 'task', targetId: 'old-task', title: '旧的登录任务', requirementId: 'req-1', cardId: 'DEV',
            spaceId: 'space-1', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/任务 支付' } });

        await waitFor(() => expect(screen.queryByRole('option', { name: /旧的登录任务/ })).toBeNull());
        expect(document.querySelectorAll('[data-command-result-skeleton]')).toHaveLength(5);
    });

    it('uses Escape only for the top command palette', () => {
        const underlyingEscape = vi.fn();
        document.addEventListener('keydown', underlyingEscape);
        const { onOpenChange } = renderPalette();

        fireEvent.keyDown(screen.getByLabelText('全局搜索'), { key: 'Escape' });

        document.removeEventListener('keydown', underlyingEscape);
        expect(onOpenChange).toHaveBeenCalledWith(false);
        expect(underlyingEscape).not.toHaveBeenCalled();
    });

    it('restores focus to the launcher after Escape closes the palette', async () => {
        function FocusRestoreFixture() {
            const [open, setOpen] = useState(false);
            return (
                <MemoryRouter initialEntries={['/project-space/requirements-v2?spaceId=space-1']}>
                    <button type="button" onClick={() => setOpen(true)}>打开搜索</button>
                    <CommandPalette
                        open={open}
                        onOpenChange={setOpen}
                        currentSpaceId="space-1"
                        currentSpaceName="交易空间"
                        userId="user-1"
                        pages={[]}
                        onSelectSpace={vi.fn()}
                    />
                </MemoryRouter>
            );
        }
        render(<FocusRestoreFixture />);
        const launcher = screen.getByRole('button', { name: '打开搜索' });
        launcher.focus();
        fireEvent.click(launcher);
        const input = await screen.findByLabelText('全局搜索');
        await waitFor(() => expect(document.activeElement).toBe(input));

        fireEvent.keyDown(input, { key: 'Escape' });

        await waitFor(() => expect(document.activeElement).toBe(launcher));
    });

    it('reuses the requirement menu icon for requirement search results', async () => {
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '支付' } });

        const option = await screen.findByRole('option', { name: /支付链路重构/ });
        expect(option.querySelector('[data-sidebar-menu-icon="/project-space/requirements-v2"]')).toBeTruthy();
    });

    it('uses the sidebar-logo gradient on the hovered result icon without a square background', async () => {
        mocks.searchList.push({
            type: 'requirement', targetId: 'requirement-1', title: '支付链路重构', number: 'REQ-1024',
            spaceId: 'space-1', spaceName: '交易空间', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '支付' } });
        const option = await screen.findByRole('option', { name: /支付链路重构/ });

        fireEvent.mouseEnter(option);

        const icon = option.querySelector('[data-command-result-icon]') as HTMLElement;
        expect(icon.className).toContain('bg-transparent');
        expect(icon.querySelectorAll('[data-command-result-icon-gradient-layer]')).toHaveLength(2);
    });

    it('keeps favorite tags borderless and only reveals the aligned remove action on interaction', () => {
        mocks.favoriteList.push({
            id: 'favorite-1', targetType: 'requirement', targetId: 'requirement-1', title: '支付链路重构',
            spaceId: 'space-1', createdAt: '2026-08-29', updatedAt: '2026-08-29', lastUsedAt: '2026-08-29',
        });
        renderPalette();

        const tagBody = document.querySelector('[data-command-favorite-tag]') as HTMLElement;
        const tag = tagBody.parentElement?.parentElement as HTMLElement;
        const content = tagBody.querySelector('[data-command-favorite-content]') as HTMLElement;
        const remove = tagBody.querySelector('[data-command-favorite-remove]') as HTMLElement;
        const section = screen.getByRole('region', { name: '收藏' });
        expect(tag.className).toContain('!border-0');
        expect(section.className).toContain('py-3');
        expect(content.className).toContain('items-center');
        expect(remove.className).toContain('opacity-0');
        expect(remove.className).toContain('group-hover/favorite:opacity-100');
    });

    it('does not show persisted recent searches below favorites', () => {
        mocks.favoriteList.push({
            id: 'favorite-1', targetType: 'requirement', targetId: 'requirement-1', title: '支付链路重构',
            spaceId: 'space-1', createdAt: '2026-08-29', updatedAt: '2026-08-29', lastUsedAt: '2026-08-29',
        });
        localStorage.setItem('aicp:command-search-recents:user-1', JSON.stringify([{
            scope: 'task', keyword: '支付', statuses: [], priorities: [],
        }]));
        renderPalette();

        const favoriteSection = screen.getByRole('region', { name: '收藏' });
        expect(screen.queryByText('最近搜索')).toBeNull();
        expect(screen.queryByText('/任务支付')).toBeNull();
        expect(favoriteSection.className).toContain('py-3');
    });

    it('keeps a stable responsive default height when result counts change', () => {
        renderPalette();

        const panel = document.querySelector('[data-command-palette-panel]') as HTMLElement;
        expect(panel.className).toContain('h-[min(620px,80vh)]');
        expect(panel.className).toContain('min-h-[min(400px,80vh)]');
    });

    it('explains slash actions in the default input and footer guidance', () => {
        renderPalette();

        expect((screen.getByLabelText('全局搜索') as HTMLInputElement).placeholder)
            .toBe('快速搜索，并支持 / 唤起快捷操作');
        const footer = document.querySelector('[data-command-palette-footer]') as HTMLElement;
        expect(footer.textContent).toContain('/ 快捷操作');
        expect(footer.textContent).toContain('⌘K 唤起');
    });

    it('renders a structured two-line result with shared status colors and highlighted context', async () => {
        mocks.searchList.push({
            type: 'task', targetId: 'task-1', title: '支付回调联调', number: 'TASK-1024',
            requirementId: 'requirement-1', requirementName: '支付链路重构', cardId: 'DEVELOPMENT',
            status: 'in_progress', statusLabel: '处理中', priority: 'P1', priorityLabel: 'P1',
            spaceId: 'space-1', spaceName: '不应显示的空间', score: 900,
        });
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '支付' } });

        const option = await screen.findByRole('option', { name: /支付回调联调/ });
        expect(option.getAttribute('data-command-result-row')).toBe('true');
        expect(option.className).toContain('h-[52px]');
        expect(option.textContent).toContain('任务·支付链路重构');
        expect(option.textContent).toContain('P1');
        expect(option.textContent).toContain('处理中');
        expect(option.textContent).not.toContain('不应显示的空间');
        expect(option.querySelectorAll('mark')).toHaveLength(2);
        expect(screen.getByText('P1').parentElement?.className).toContain('bg-tag-priority-p1-bg');
        expect(screen.getByText('处理中').parentElement?.className).toContain('bg-tag-status-success-bg');
    });

    it('renders requirement priority and bug severity through the shared result tag area', async () => {
        mocks.searchList.push(
            {
                type: 'requirement', targetId: 'requirement-1', title: '支付需求', number: 'REQ-1',
                status: 'in_progress', priority: 'P2', spaceId: 'space-1', score: 900,
            },
            {
                type: 'bug', targetId: 'bug-1', title: '支付异常', number: 'BUG-1',
                status: 'handling', priority: 'critical', spaceId: 'space-1', score: 800,
            },
        );
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '支付' } });

        const requirement = await screen.findByRole('option', { name: /支付需求/ });
        const requirementTags = requirement.querySelector('[data-command-result-tags]');
        expect(requirementTags?.textContent).toContain('P2');
        expect(requirementTags?.textContent).toContain('进行中');
        expect(requirementTags?.className).toContain('[&>span]:!h-5');
        expect(requirementTags?.className).toContain('[&>span]:!px-1.5');
        expect(requirementTags?.className).toContain('[&>span]:!text-[10px]');

        const bug = screen.getByRole('option', { name: /支付异常/ });
        const bugTags = bug.querySelector('[data-command-result-tags]');
        expect(bugTags?.textContent).toContain('P1');
        expect(bugTags?.textContent).toContain('处理中');
    });

    it('scrolls the keyboard-selected result into view', async () => {
        mocks.searchList.push(
            {
                type: 'requirement', targetId: 'requirement-1', title: '支付链路一', number: 'REQ-1',
                status: 'in_progress', priority: 'P1', spaceId: 'space-1', score: 900,
            },
            {
                type: 'requirement', targetId: 'requirement-2', title: '支付链路二', number: 'REQ-2',
                status: 'completed', priority: 'P2', spaceId: 'space-1', score: 800,
            },
        );
        renderPalette();
        const input = screen.getByLabelText('全局搜索');
        fireEvent.change(input, { target: { value: '支付' } });
        await screen.findAllByRole('option');
        mocks.scrollIntoView.mockClear();

        fireEvent.keyDown(input, { key: 'ArrowDown' });

        await waitFor(() => expect(mocks.scrollIntoView).toHaveBeenCalledWith({ block: 'nearest' }));
    });

    it('uses result-row skeletons for an empty scoped search initial load', async () => {
        mocks.searchFetching = true;
        renderPalette();
        fireEvent.change(screen.getByLabelText('全局搜索'), { target: { value: '/任务 ' } });

        await waitFor(() => expect(document.querySelectorAll('[data-command-result-skeleton]')).toHaveLength(5));
    });
});
