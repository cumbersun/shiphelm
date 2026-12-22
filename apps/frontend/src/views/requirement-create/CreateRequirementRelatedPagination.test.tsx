import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { ThemeProvider } from '@gate/gate-ui';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { request } from '@/utils/request';
import { CreateRequirementPage } from './CreateRequirementPage';

vi.unmock('@gate/gate-ui');
const fixture = vi.hoisted(() => ({
    empty: [], user: { userId: 'user-1', username: '测试用户' },
    templates: { list: [{ id: 'template-1', name: '标准需求' }] },
    users: { list: [{ id: 'user-1', username: '测试用户' }] },
    projects: { list: [{ id: 'project-1', name: '测试项目' }] },
    spaces: { list: [{ id: 'space-a', name: '测试空间' }] },
    tree: { list: [{ id: 'space-a', name: '测试空间', status: 'ACTIVE', businesses: [{ id: 'business-1', name: '测试业务线', status: 'ACTIVE', children: [] }] }] },
}));
vi.mock('@/lib/analytics/AnalyticsRuntime', () => ({ useAnalyticsView: () => undefined }));
vi.mock('@/ui', () => ({ DrawerClose: () => null, FileUpload: () => null }));
vi.mock('@/ui/useUserPickerOrder', () => ({ useUserPickerOrder: () => ({ orderOptions: (options: unknown) => options }) }));
vi.mock('@/components/RichTextEditor', () => ({ RichTextEditor: () => null }));
vi.mock('./CreateRequirementSidebar', () => ({
    CreateRequirementSidebar: ({ relatedRequirementField }: { relatedRequirementField: ReactNode }) => <section aria-label="新建需求关联需求">{relatedRequirementField}</section>,
}));
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: Object.assign((selector: (state: { user: typeof fixture.user }) => unknown) => selector({ user: fixture.user }), { getState: () => ({ user: fixture.user }) }),
}));
vi.mock('@/api/requirementApi', async (importOriginal) => ({
    ...await importOriginal<typeof import('@/api/requirementApi')>(),
    useCreateRequirementMutation: () => ({ isPending: false }),
    useRequirementTemplateOptionsQuery: () => ({ data: fixture.templates, isLoading: false }),
    useUsersQuery: () => ({ data: fixture.users }), useProjectsQuery: () => ({ data: fixture.projects }),
    useRecentRequirementSelectionQuery: () => ({}),
}));
vi.mock('@/api/parentBusinessApi', async (importOriginal) => ({
    ...await importOriginal<typeof import('@/api/parentBusinessApi')>(),
    useBusinessTreeQuery: () => ({ data: fixture.tree }),
}));
vi.mock('@/api/spaceApi', () => ({ useSpacesQuery: () => ({ data: fixture.spaces }) }));
vi.mock('@/api/rolesApi', () => ({ useRolesQuery: () => ({ data: fixture.empty }) }));
vi.mock('@/api/iterationApi', () => ({ useIterationsQuery: () => ({}), formatIterationOptionLabel: () => '' }));

const clients: QueryClient[] = [];
beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});
beforeEach(() => { window.localStorage.clear(); window.sessionStorage.clear(); });
afterEach(async () => {
    cleanup();
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
    clients.splice(0).forEach((client) => client.clear());
    vi.restoreAllMocks();
});

function openForm(failSecondPage = false) {
    let failed = false;
    const get = vi.spyOn(request, 'get').mockImplementation(async (url) => {
        const params = new URL(url, 'http://localhost').searchParams;
        const page = Number(params.get('page'));
        const keyword = params.get('title') || '需求';
        if (failSecondPage && page === 2 && !failed) { failed = true; throw new Error('next page failed'); }
        return { data: {
            list: Array.from({ length: page === 1 ? 20 : 5 }, (_, index) => ({ id: `${keyword}-${(page - 1) * 20 + index + 1}`, title: `${keyword} ${(page - 1) * 20 + index + 1}` })),
            page, pageSize: 20, total: 25, hasMore: page === 1,
            summary: { total: 25, inProgress: 25, completed: 0, terminated: 0 },
        } };
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
    clients.push(client);
    render(<QueryClientProvider client={client}><MemoryRouter><ThemeProvider>
        <CreateRequirementPage embedded spaceId="space-a" initialValues={{ title: '测试需求', templateId: 'template-1', projectId: 'project-1', leadBusinessId: 'business-1', relatedRequirements: [{ id: 'saved', title: '已选需求' }] }} />
    </ThemeProvider></MemoryRouter></QueryClientProvider>);
    return get;
}

function field() { return within(screen.getByRole('region', { name: '新建需求关联需求' })); }
function scrollBottom() {
    const list = screen.getByRole('listbox');
    Object.defineProperties(list, { clientHeight: { configurable: true, value: 249 }, scrollHeight: { configurable: true, value: 640 } });
    fireEvent.scroll(list, { target: { scrollTop: 400 } });
}
function search(keyword: string) {
    fireEvent.change(within(screen.getByRole('listbox').parentElement!).getAllByPlaceholderText('搜索需求标题或编号')[0], { target: { value: keyword } });
}

it('新建需求滚动追加第二页，搜索重置分页，已选项在搜索和清空后保留', async () => {
    const get = openForm();
    await waitFor(() => expect(field().getByRole('combobox').textContent).toContain('已选需求'));
    fireEvent.click(field().getByRole('combobox'));
    await screen.findByRole('option', { name: '需求 20' });
    scrollBottom();
    await screen.findByRole('option', { name: '需求 21' });
    scrollBottom();
    expect(get).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole('option', { name: '需求 21' }));
    await waitFor(() => expect(field().getByRole('combobox').textContent).toContain('需求 21'));
    search('登录');
    await screen.findByRole('option', { name: '登录 1' });
    expect(field().getByRole('combobox').textContent).toContain('已选需求');
    expect(field().getByRole('combobox').textContent).toContain('需求 21');
    scrollBottom();
    await screen.findByRole('option', { name: '登录 21' });
    search('');
    await screen.findByRole('option', { name: '需求 21' });
    expect(get.mock.calls.map(([url]) => {
        const params = new URL(url, 'http://localhost').searchParams;
        return [params.get('title') || '', params.get('page')];
    })).toEqual([['', '1'], ['', '2'], ['登录', '1'], ['登录', '2']]);
});

it('新建需求下一页失败后保留已有选项，并允许重试', async () => {
    const get = openForm(true);
    fireEvent.click(field().getByRole('combobox'));
    await screen.findByRole('option', { name: '需求 20' });
    scrollBottom();
    fireEvent.click(await screen.findByRole('button', { name: '重试加载更多需求' }));
    await screen.findByRole('option', { name: '需求 21' });
    expect(screen.getByRole('option', { name: '需求 20' })).toBeTruthy();
    expect(get.mock.calls.map(([url]) => new URL(url, 'http://localhost').searchParams.get('page'))).toEqual(['1', '2', '2']);
});
