import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { ThemeProvider } from '@gate/gate-ui';
import { afterEach, beforeAll, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { RelatedRequirementsSidebarField } from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';
import { notifyRequirementDetailEditStart } from '@/views/requirement-lifecycle/requirementDetailEditSession';

vi.unmock('@gate/gate-ui');
vi.mock('@/ui', () => ({ InlineLoading: () => <span>加载中</span> }));

const clients: QueryClient[] = [];
beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});
afterEach(() => { cleanup(); clients.splice(0).forEach((client) => client.clear()); vi.restoreAllMocks(); });

function mockPages(failSecondPage = false) {
    let failed = false;
    return vi.spyOn(request, 'get').mockImplementation(async (url) => {
        const params = new URL(url, 'http://localhost').searchParams;
        const page = Number(params.get('page'));
        const keyword = params.get('title') || '需求';
        if (failSecondPage && page === 2 && !failed) { failed = true; throw new Error('page two failed'); }
        return { data: {
            list: Array.from({ length: page === 1 ? 20 : 5 }, (_, index) => ({
                id: `${keyword}-${(page - 1) * 20 + index + 1}`,
                title: `${keyword} ${(page - 1) * 20 + index + 1}`,
            })),
            page, pageSize: 20, total: 25, hasMore: page === 1,
            summary: { total: 25, inProgress: 25, completed: 0, terminated: 0 },
        } };
    });
}

function openField(multiple: boolean, spaceId?: string) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
    clients.push(client);
    const onChange = vi.fn().mockResolvedValue(undefined);
    render(<QueryClientProvider client={client}><MemoryRouter><ThemeProvider>
        <RelatedRequirementsSidebarField selectedRequirements={[{ id: 'saved', title: '已选需求' }]} multiple={multiple} spaceId={spaceId} excludeId={multiple ? '需求-1' : undefined} onChange={onChange} />
    </ThemeProvider></MemoryRouter></QueryClientProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑关联需求' }));
    return onChange;
}

function scrollBottom() {
    const list = screen.getByRole('listbox');
    Object.defineProperties(list, { clientHeight: { configurable: true, value: 260 }, scrollHeight: { configurable: true, value: 640 } });
    fireEvent.scroll(list, { target: { scrollTop: 400 } });
}

function search(keyword: string) {
    // Gate mounts Web and H5 inputs together; jsdom does not apply their media styles.
    const input = within(screen.getByRole('listbox').parentElement!).getAllByPlaceholderText('搜索需求标题或编号')[0];
    fireEvent.change(input, { target: { value: keyword } });
}

it.each([
    ['需求详情', true, undefined],
    ['Bug 详情', false, undefined],
    ['新建 Bug', false, 'space-a'],
] as const)('%s滚动后追加下一页，并保存后续页的选择', async (_entry, multiple, spaceId) => {
    const get = mockPages();
    const onChange = openField(multiple, spaceId);
    await screen.findByRole('option', { name: '需求 20' });
    if (multiple) expect(screen.queryByRole('option', { name: '需求 1' })).toBeNull();
    scrollBottom();
    await screen.findByRole('option', { name: '需求 21' });
    expect(screen.getByRole('option', { name: '需求 2' })).toBeTruthy();
    scrollBottom();
    expect(get).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole('option', { name: '需求 21' }));
    if (multiple) act(() => notifyRequirementDetailEditStart());
    await waitFor(() => expect(onChange).toHaveBeenCalledExactlyOnceWith(multiple ? ['saved', '需求-21'] : ['需求-21']));
    expect(get.mock.calls.every(([url]) => new URL(url, 'http://localhost').searchParams.get('scope') === 'all')).toBe(true);
    if (spaceId) expect(get.mock.calls.every(([url]) => new URL(url, 'http://localhost').searchParams.get('spaceId') === spaceId)).toBe(true);
});

it.each([true, false])('搜索切换从第一页开始，清空后保留已选需求及原分页结果 (multiple=%s)', async (multiple) => {
    const get = mockPages();
    openField(multiple);
    await screen.findByRole('option', { name: '需求 20' });
    scrollBottom();
    await screen.findByRole('option', { name: '需求 21' });
    search('登录');
    await screen.findByRole('option', { name: '登录 1' });
    expect(screen.queryByRole('option', { name: '需求 21' })).toBeNull();
    expect(screen.getByRole('button', { name: '编辑关联需求' }).textContent).toContain('已选需求');
    scrollBottom();
    await screen.findByRole('option', { name: '登录 21' });
    search('');
    await screen.findByRole('option', { name: '需求 21' });
    expect(get.mock.calls.map(([url]) => {
        const params = new URL(url, 'http://localhost').searchParams;
        return [params.get('title') || '', params.get('page')];
    })).toEqual([['', '1'], ['', '2'], ['登录', '1'], ['登录', '2']]);
});

it('关闭后重新打开仍能对缓存的第一页继续加载', async () => {
    const get = mockPages();
    openField(false);
    await screen.findByRole('option', { name: '需求 20' });
    act(() => notifyRequirementDetailEditStart());
    fireEvent.click(screen.getByRole('button', { name: '编辑关联需求' }));
    await screen.findByRole('option', { name: '需求 20' });
    scrollBottom();
    await screen.findByRole('option', { name: '需求 21' });
    expect(get).toHaveBeenCalledTimes(2);
});

it('下一页失败保留已有选项，点击重试仍请求第二页', async () => {
    const get = mockPages(true);
    openField(false);
    await screen.findByRole('option', { name: '需求 20' });
    scrollBottom();
    fireEvent.click(await screen.findByRole('button', { name: '重试加载更多需求' }));
    await screen.findByRole('option', { name: '需求 21' });
    expect(screen.getByRole('option', { name: '需求 20' })).toBeTruthy();
    expect(get.mock.calls.map(([url]) => new URL(url, 'http://localhost').searchParams.get('page'))).toEqual(['1', '2', '2']);
});
