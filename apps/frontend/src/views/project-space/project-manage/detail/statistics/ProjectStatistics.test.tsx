import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import ProjectStatistics from './ProjectStatistics';
import { appendCards, autoLayout, compactBoard, readingOrder } from './boardLayout';
import { demoBoard } from './demoCharts';

vi.mock('./BoardGrid', () => ({ BoardGrid: () => null }));
vi.mock('@/ui/RightDrawer', () => ({
    useDrawerDismissLayer: () => {},
    RightDrawer: ({ children }: { children: ReactNode }) => <div role="dialog">{children}</div>,
}));

function mount(canEdit: boolean, boards: Record<string, typeof demoBoard> = {}, order?: string[]) {
    const get = vi.spyOn(request, 'get').mockImplementation(async (url) => ({
        data: url.endsWith('/metrics') ? { today:'2026-11-24',space:'s',requirements:[],tasks:[],bugs:[],handlers:[] } : { canEdit, boards, order },
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
        <MemoryRouter>
            <QueryClientProvider client={client}>
                <ProjectStatistics project="project" leaveGuard={{ current: null }} />
            </QueryClientProvider>
        </MemoryRouter>,
    );
    return { get, client };
}

const button = (name: string) => screen.getByRole('button', { name });
afterEach(() => vi.restoreAllMocks());

it('shows a single skeleton status until the initial board query resolves', async () => {
    mount(true);
    expect(screen.getByRole('status', { name: '正在加载项目统计' }).getAttribute('aria-busy')).toBe('true');
    expect(screen.queryByRole('tab', { name: '概览' })).toBeNull();
    await screen.findByRole('tab', { name: '概览' });
    expect(screen.queryByRole('status', { name: '正在加载项目统计' })).toBeNull();
});

it('lets a viewer search and preview the demo library', async () => {
    const { client } = mount(false);
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(screen.queryByRole('tab', { name: '演示看板' })).toBeNull();
    expect(screen.queryByRole('button', { name: '编辑布局' })).toBeNull();
    fireEvent.click(button('图表库'));
    fireEvent.change(screen.getByRole('textbox', { name: '搜索图表' }), { target: { value: '历时' } });
    expect(button('需求创建至完成历时')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '需求进展' })).toBeNull();
    expect(screen.queryByRole('button', { name: '添加到当前页' })).toBeNull();
});

it('adds a chart to overview through its edit toolbar and saves the draft', async () => {
    mount(true);
    const put = vi.spyOn(request, 'put').mockImplementation(async (_url, body) => ({
        data: { ...(body as typeof demoBoard), revision: 1 },
    }));
    fireEvent.click(await screen.findByRole('button', { name: '概览更多操作' }));
    expect(screen.queryByRole('button', { name: '图表库' })).toBeNull();
    fireEvent.click(button('编辑布局'));
    fireEvent.click(button('图表库'));
    fireEvent.click(screen.getByRole('checkbox', { name: '选择每周交付趋势' }));
    fireEvent.click(button('添加到当前页'));
    fireEvent.click(button('保存布局'));
    await screen.findByRole('button', { name: '概览更多操作' });
    expect(put).toHaveBeenCalledWith('/api/projects/project/statistics/boards',
        expect.objectContaining({ id: 'overview', cards: expect.arrayContaining([expect.objectContaining({ kind: 'weeklyFlow' })]) }),
        expect.anything());
});

it('saves a new board with two independent instances of the same chart', async () => {
    const { client } = mount(true);
    const name = '项目周会';
    const put = vi.spyOn(request, 'put').mockImplementation(async (_url, body) => ({
        data: { ...(body as typeof demoBoard), revision: 1 },
    }));
    fireEvent.click(await screen.findByRole('button', { name: '新建专题页' }));
    expect(screen.queryByText(/^截至 /)).toBeNull();
    fireEvent.change(screen.getByLabelText('专题页名称'), { target: { value: '' } });
    expect(screen.getByRole('tab', { name: '新专题页' })).toBeTruthy();
    fireEvent.change(screen.getByLabelText('专题页名称'), { target: { value: name } });
    for (let i = 0; i < 2; i++) {
        fireEvent.click(button('图表库'));
        const checkbox = screen.getByRole('checkbox', { name: '选择需求进展' });
        const row = within(checkbox.closest('[role="listitem"]')! as HTMLElement);
        expect(row.getByText('概览')).toBeTruthy();
        expect(row.queryAllByText(name)).toHaveLength(i);
        expect(Boolean(row.queryByText('已添加'))).toBe(i === 1);
        expect(screen.queryAllByText('已添加')).toHaveLength(i);
        expect((checkbox as HTMLInputElement).checked).toBe(false);
        fireEvent.click(checkbox);
        fireEvent.click(button('添加到当前页'));
    }
    fireEvent.click(button('保存布局'));
    await screen.findByRole('button', { name: /更多操作$/ });
    expect(put).toHaveBeenCalledTimes(1);
    const [url, body] = put.mock.calls[0];
    expect(url).toBe('/api/projects/project/statistics/boards');
    const saved = body as typeof demoBoard;
    expect(saved.name).toBe(name);
    expect(screen.getByRole('tab', { name })).toBeTruthy();
    expect(screen.getByText('截至 2026-11-24')).toBeTruthy();
    expect(saved.cards.map((card) => card.kind)).toEqual(['progress', 'progress']);
    expect(saved.cards[0].id).not.toBe(saved.cards[1].id);
    expect(client.getQueryData(['project-statistics-boards', 'project'])).toMatchObject({
        boards: { [saved.id]: { revision: 1, name } },
    });
});

it('shows each containing tab once and identifies unused charts when adding to a new tab', async () => {
    const card = { ...demoBoard.cards[0], kind: 'progress' as const };
    mount(true, {
        overview: { ...demoBoard, id: 'overview', name: '概览', cards: [card] },
        weekly: { ...demoBoard, id: 'weekly', name: '周报', cards: [card, { ...card, id: 'copy' }] },
    });
    fireEvent.click(await screen.findByRole('button', { name: '新建专题页' }));
    fireEvent.click(button('图表库'));
    const choices = screen.getByRole('list', { name: '可选图表' });
    const progress = within(choices).getByRole('button', { name: '需求进展' });
    expect(progress.lastElementChild?.textContent).toBe('概览周报');
    const unused = within(choices).getByRole('button', { name: '任务分配与排期' });
    expect(unused.lastElementChild?.textContent).toBe('尚未添加到任何标签页');
});

it('keeps the draft on conflict and shows the newer board when the user cancels', async () => {
    const { get } = mount(true, {custom:{...demoBoard,id:'custom',name:'已有看板'}});
    const put = vi.spyOn(request, 'put').mockRejectedValue(Object.assign(new Error('布局已更新'), { status: 409 }));
    await screen.findByRole('button', { name: '新建专题页' });
    fireEvent.click(screen.getByRole('tab', { name: '已有看板' }));
    fireEvent.click(button('已有看板更多操作'));
    expect(screen.queryByRole('button', { name: '图表库' })).toBeNull();
    fireEvent.click(button('编辑布局'));
    fireEvent.change(screen.getByLabelText('专题页名称'), { target: { value: '我的草稿' } });
    get.mockResolvedValue({
        data: { canEdit: true, boards: { custom: { ...demoBoard, id:"custom",revision: 1, name: '同事的布局' } } },
    });
    fireEvent.click(button('保存布局'));
    expect((await screen.findByRole('alert')).textContent).toContain('布局已更新');
    expect((screen.getByLabelText('专题页名称') as HTMLInputElement).value).toBe('我的草稿');
    fireEvent.click(button('取消'));
    expect(await screen.findByRole('tab', { name: '同事的布局' })).toBeTruthy();
    expect(put).toHaveBeenCalledTimes(1);
});

it('preserves selections across searches and saves all library chart types in one draft', async () => {
    mount(true, {custom:{...demoBoard,id:'custom',name:'已有看板'}});
    const put = vi.spyOn(request, 'put').mockImplementation(async (_url, body) => ({
        data: { ...(body as typeof demoBoard), revision: 1 },
    }));
    fireEvent.click(await screen.findByRole('button', { name: '新建专题页' }));
    fireEvent.click(button('图表库'));
    const add = button('添加到当前页') as HTMLButtonElement;
    expect(add.disabled).toBe(true);
    expect(
        add.compareDocumentPosition(screen.getByRole('textbox', { name: '搜索图表' })) &
            Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    fireEvent.click(button('需求创建至完成历时'));
    expect(screen.queryAllByRole('checkbox', { checked: true })).toHaveLength(0);
    fireEvent.click(button('全选'));
    const search = screen.getByRole('textbox', { name: '搜索图表' });
    fireEvent.change(search, { target: { value: '历时' } });
    fireEvent.click(button('取消全选当前结果'));
    expect(screen.getByRole('status').textContent).toBe('已选 19 项');
    fireEvent.click(button('全选当前结果'));
    fireEvent.change(search, { target: { value: '无匹配' } });
    fireEvent.click(button('添加到当前页'));
    expect(put).not.toHaveBeenCalled();
    fireEvent.click(button('保存布局'));
    await screen.findByRole('button', { name: /更多操作$/ });
    expect((put.mock.calls[0][1] as typeof demoBoard).cards.slice(0,8)).toMatchObject([
        { kind: 'progress', x: 0, y: 0 }, { kind: 'releasePlan', x: 6, y: 0 },
        { kind: 'assignment', x: 0, y: 7 }, { kind: 'backlog', x: 6, y: 7 },
        { kind: 'bugOwners', x: 0, y: 14 }, { kind: 'bugRequirements', x: 6, y: 14 },
        { kind: 'cycle', x: 0, y: 21 }, { kind: 'discovery', x: 6, y: 21 },
    ]);
});

it('toggles the selected-only filter while preserving search and selection', async () => {
    mount(true);
    fireEvent.click(await screen.findByRole('button', { name: '新建专题页' }));
    fireEvent.click(button('图表库'));
    const search = () => screen.getByRole<HTMLInputElement>('textbox', { name: '搜索图表' });
    fireEvent.change(search(), { target: { value: '每周完成任务数' } });
    fireEvent.click(screen.getByRole('checkbox', { name: '选择每周交付趋势' }));
    fireEvent.change(search(), { target: { value: '需求优先级占比' } });
    fireEvent.click(screen.getByRole('checkbox', { name: '选择需求构成' }));
    fireEvent.change(search(), { target: { value: '无匹配' } });
    expect(screen.getByText('未找到匹配的图表')).toBeTruthy();

    fireEvent.click(screen.getByRole<HTMLInputElement>('checkbox', { name: '只看已选' }));
    expect(screen.getByRole<HTMLInputElement>('checkbox', { name: '只看已选' }).checked).toBe(true);
    expect(screen.getAllByRole('checkbox', { name: /^选择/, checked: true })).toHaveLength(2);
    fireEvent.click(button('每周交付趋势'));
    expect(screen.getByRole('tab', { name: '任务完成', selected: true })).toBeTruthy();
    fireEvent.click(screen.getByRole('checkbox', { name: '选择需求构成' }));
    expect(screen.queryByRole('checkbox', { name: '选择需求构成' })).toBeNull();
    expect(screen.queryByText('清除已选')).toBeNull();
    fireEvent.click(screen.getByRole('checkbox', { name: '只看已选' }));
    expect(screen.getByRole('status').textContent).toBe('已选 1 项');
    expect(search().value).toBe('无匹配');
});

it('sizes charts for the visible data while preserving dragged reading order and card identities', () => {
    const reversed = demoBoard.cards.map((card) => ({ ...card, x: 6 - card.x }));
    const [status, trend] = autoLayout(reversed, 14, 960);
    expect([status.id, trend.id]).toEqual(reversed.map((card) => card.id));
    expect(trend.x).toBe(0);
    expect(trend.w).toBeGreaterThan(status.w);
    expect(status.x + status.w).toBe(12);
    expect(autoLayout(reversed, 7, 960)[1].w).toBeLessThan(trend.w);
    expect(autoLayout([status, trend], 14, 960)).toEqual([status, trend]);
    const narrow = autoLayout(reversed, 14, 390);
    expect(narrow.map((card) => card.w)).toEqual([12, 12]);
    expect(readingOrder(narrow, compactBoard(narrow)).map((card) => card.id)).toEqual(['trend', 'status']);
});

it('auto-layout is a draft operation that saves only on confirmation', async () => {
    mount(true, {custom:{...demoBoard,id:'custom',name:'已有看板'}});
    const put = vi.spyOn(request, 'put').mockImplementation(async (_url, body) => ({
        data: { ...(body as typeof demoBoard), revision: 1 },
    }));
    await screen.findByRole('button', { name: '新建专题页' });
    fireEvent.click(screen.getByRole('tab', { name: '已有看板' }));
    fireEvent.click(button('已有看板更多操作'));
    fireEvent.click(button('编辑布局'));
    Object.defineProperty(document.querySelector('.stat-canvas')!, 'clientWidth', { value: 960 });
    fireEvent.click(button('自动布局'));
    expect(put).not.toHaveBeenCalled();
    fireEvent.click(button('保存布局'));
    await screen.findByRole('button', { name: '已有看板更多操作' });
    expect((put.mock.calls[0][1] as typeof demoBoard).cards).toMatchObject([
        { id: 'status', x: 0, w: 4 },
        { id: 'trend', x: 4, w: 8 },
    ]);
});

it('deletes only a confirmed custom page, with its displayed revision and the nearest surviving left tab', async () => {
    const left = { ...demoBoard, id: 'left', name: '交付复盘', revision: 2 };
    const target = { ...demoBoard, id: 'right', name: '每周进展', revision: 3 };
    mount(true, { left, right: target });
    const remove = vi.spyOn(request, 'delete').mockResolvedValue({ data: { canEdit: true, boards: { left } } });
    fireEvent.click(await screen.findByRole('tab', { name: target.name }));
    const open = () => {
        fireEvent.click(button(target.name + '更多操作'));
        fireEvent.click(button('删除专题页'));
        const dialog = within(screen.getByRole('dialog'));
        expect(dialog.getByText('删除专题页「每周进展」？')).toBeTruthy();
        return dialog;
    };
    fireEvent.click(open().getByRole('button', { name: '取消' }));
    expect(remove).not.toHaveBeenCalled();
    const dialog = open();
    expect(dialog.getByText(/2 张图表/)).toBeTruthy();
    fireEvent.click(dialog.getByRole('button', { name: '删除专题页' }));
    await waitFor(() => expect(screen.getByRole('tab', { name: left.name }).getAttribute('aria-selected')).toBe('true'));
    expect(remove).toHaveBeenCalledWith('/api/projects/project/statistics/boards/right', expect.objectContaining({ params: { revision: 3 } }));
    expect(screen.queryByRole('tab', { name: target.name })).toBeNull();
});

it('keeps a failed deletion retryable and asks for a fresh confirmation after a revision conflict', async () => {
    const target = { ...demoBoard, id: 'custom', name: '周会', revision: 1 };
    const { get } = mount(true, { custom: target });
    const remove = vi.spyOn(request, 'delete')
        .mockRejectedValueOnce(new Error('网络异常'))
        .mockRejectedValueOnce(Object.assign(new Error('版本冲突'), { status: 409 }));
    fireEvent.click(await screen.findByRole('tab', { name: '周会' }));
    fireEvent.click(button('周会更多操作'));
    fireEvent.click(button('删除专题页'));
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.click(dialog.getByRole('button', { name: '删除专题页' }));
    expect((await dialog.findByRole('alert')).textContent).toBe('网络异常');
    get.mockResolvedValue({ data: { canEdit: true, boards: { custom: { ...target, name: '最新周会', revision: 2 } } } });
    fireEvent.click(dialog.getByRole('button', { name: '删除专题页' }));
    await screen.findByRole('tab', { name: '最新周会' });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByRole('alert').textContent).toContain('请查看最新内容后再删除');
    expect(remove).toHaveBeenCalledTimes(2);
});

it('moves a custom tab without changing selection and deletes using the persisted left neighbor', async () => {
    const boards = Object.fromEntries(['a','b','c'].map((id) => [id, { ...demoBoard, id, name: id, revision: 1 }]));
    mount(true, boards, ['b','a','c']);
    const patch = vi.spyOn(request, 'patch').mockResolvedValue({ data: { canEdit: true, boards, order: ['b','c','a'] } });
    vi.spyOn(request, 'delete').mockResolvedValue({ data: { canEdit: true, boards: { b: boards.b, c: boards.c }, order: ['b','c'] } });
    const a = await screen.findByRole('tab', { name: 'a' });
    fireEvent.click(a);
    expect(screen.getByRole('tab',{name:'概览'}).draggable).toBe(false);
    expect(screen.queryByRole('tab',{name:'演示看板'})).toBeNull();
    fireEvent.keyDown(a, { key: 'ArrowRight', altKey: true });
    await waitFor(() => expect(button('a更多操作').hasAttribute('disabled')).toBe(false));
    expect(patch).toHaveBeenCalledWith('/api/projects/project/statistics/boards',
        { previousOrder: ['b','a','c'], order: ['b','c','a'] }, expect.anything());
    expect(screen.getAllByRole('tab').map((el) => el.textContent)).toEqual(['概览','b','c','a']);
    expect(a.getAttribute('aria-selected')).toBe('true');
    fireEvent.click(button('a更多操作'));
    fireEvent.click(button('删除专题页'));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button',{name:'删除专题页'}));
    await waitFor(() => expect(screen.getByRole('tab', { name: 'c' }).getAttribute('aria-selected')).toBe('true'));
});

it('restores the latest order after a rejected reorder', async () => {
    const boards = Object.fromEntries(['a','b'].map((id) => [id, { ...demoBoard, id, name: id }]));
    mount(true, boards, ['a','b']);
    vi.spyOn(request, 'patch').mockRejectedValue(Object.assign(new Error('冲突'),{status:409}));
    fireEvent.keyDown(await screen.findByRole('tab',{name:'a'}),{key:'ArrowRight', altKey:true});
    await screen.findByRole('alert');
    expect(screen.getAllByRole('tab').map((el) => el.textContent)).toEqual(['概览','a','b']);
});

it('adds the matching view when searching the library by an original indicator name', async () => {
    mount(true);
    const put = vi.spyOn(request, 'put').mockImplementation(async (_url, body) => ({
        data: { ...(body as typeof demoBoard), revision: 1 },
    }));
    fireEvent.click(await screen.findByRole('button', { name: '新建专题页' }));
    fireEvent.click(button('图表库'));
    fireEvent.change(screen.getByRole('textbox', { name: '搜索图表' }), { target: { value: '需求类型占比' } });
    fireEvent.click(screen.getByRole('checkbox', {name: '选择需求构成'}));
    fireEvent.change(screen.getByRole('textbox', { name: '搜索图表' }), { target: { value: '' } });
    fireEvent.click(button('添加到当前页'));
    fireEvent.click(button('保存布局'));
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
    expect((put.mock.calls[0][1] as typeof demoBoard).cards).toMatchObject([{kind:'composition',view:1}]);
});

it('fills a gap before appending a batch below existing charts', () => {
    const [left, next] = demoBoard.cards;
    const original = { ...left, x: 0, y: 0, w: 6, h: 7 };
    const cards = appendCards([original], [next, { ...next, id: 'another' }]);
    expect(cards.map(({ x, y }) => [x, y])).toEqual([[0, 0], [6, 0], [0, 7]]);
    expect(cards[0]).toBe(original);
});
