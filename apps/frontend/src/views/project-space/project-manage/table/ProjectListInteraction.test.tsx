import { useEffect } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ProjectSpaceProjectsPage } from './ProjectSpaceProjectsPage';
import { PROJECT_LIST_REFRESH_EVENT } from '@/api/requirementApi';

const api = vi.hoisted(() => ({ rows: vi.fn(), groups: vi.fn(), grouped: false, single: false }));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/antdTableSkeleton'),
    ...await import('@/ui/ListToolbarActions'),
    ...await import('@/ui/PageHeader'),
    ...await import('@/ui/SearchInput'),
    ...await import('@/ui/Tag'),
    DataTablePagination: () => null,
}));
vi.mock('../../legacyEntityQueryAdapter', async (original) => ({
    ...await original<object>(), queryEntityRows: api.rows, queryEntityGroups: api.groups,
}));
vi.mock('@/api/projectEnumApi', () => ({ useProjectEnumsQuery: () => ({ data: undefined }) }));
vi.mock('../create/ProjectCreateDrawer', () => ({ ProjectCreateDrawer: () => null }));
vi.mock('../detail/ProjectDetailDrawer', () => ({
    ProjectDetailDrawer: ({ open, onClose, onProjectIdChange }: any) => open ? <div role="dialog">
        <button onClick={() => onProjectIdChange('two')}>下一项目</button>
        <button onClick={onClose}>关闭详情</button>
    </div> : null,
}));
vi.mock('@/components/advanced-entity/ColumnConfigPopover', () => ({ ColumnConfigPopover: () => null }));
vi.mock('@/components/advanced-entity/LegacyEntityViewToolbar', () => ({
    LegacyEntityViewToolbar: ({ onChange, leadingActions }: any) => {
        useEffect(() => {
            const keys = api.single ? ['name'] : ['name', 'status', 'PMO', 'projectType'];
            const config = { columns: { visible: keys, order: keys, widths: {} }, groupBy: api.grouped ? ['status'] : [] };
            onChange({
                view: { id: 'project_system_all', name: '全部', config }, config,
                fields: [{ key: 'status', label: '状态', type: 'enum', groupable: true }],
                columns: keys.map(key => ({ key, label: key, jsonPath: key })),
            });
        }, [onChange]);
        return leadingActions;
    },
}));

const projects = [
    { id: 'one', name: '项目甲', status: 'executing', projectType: 'BUSINESS', members: [{ memberType: 'OWNER', roleKey: 'PMO', users: [{ userId: 'u1', username: '成员甲' }, { userId: 'u2', username: '成员乙' }] }] },
    { id: 'two', name: '项目乙', status: 'closed', projectType: 'TECH' },
];
const groups = { groups: [{ key: 'status', value: 'executing', count: 1 }, { key: 'status', value: 'closed', count: 1 }] };
const page = (items: typeof projects) => ({ items, pagination: { total: items.length, pageSize: 20, hasMore: false } });
function mount() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(<QueryClientProvider client={client}><MemoryRouter initialEntries={['/project-space/projects?spaceId=test']}>
        <Routes><Route path="/project-space/projects/:id?" element={<ProjectSpaceProjectsPage />} /></Routes>
    </MemoryRouter></QueryClientProvider>);
}
const row = (name: string) => screen.getByText(name).closest('tr')!;

beforeEach(() => {
    localStorage.clear();
    api.grouped = false;
    api.single = false;
    api.groups.mockReset().mockResolvedValue(groups);
    api.rows.mockReset().mockImplementation(async ({ groupPath }: any) => page(groupPath?.length
        ? projects.filter(item => item.status === groupPath[0].value) : projects));
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });
});

describe('项目列表与需求列表交互一致性', () => {
    it('固定名称、末列对齐，成员可读且历史类型保留原语义', async () => {
        mount();
        await screen.findByText('项目甲');
        const cells = within(row('项目甲')).getAllByRole('cell');
        expect(cells[0].classList.contains('ant-table-cell-fix-start')).toBe(true);
        expect(cells[0].querySelector('svg')).not.toBeNull();
        expect(cells[cells.length - 1].style.textAlign).toBe('right');
        expect(screen.getByRole('columnheader', { name: /项目类型/ }).style.textAlign).toBe('right');
        expect(screen.getByText('成员甲')).toBeTruthy();
        expect(screen.queryByText('成员乙')).toBeNull();
        expect(screen.getByText('业务立项项目')).toBeTruthy();
        expect(screen.getByText('技术立项项目')).toBeTruthy();
        expect(screen.getByPlaceholderText('搜索项目标题')).toBeTruthy();
    });
    it('中文输入期间不查询，Enter 提交和清空使用当前关键词', async () => {
        mount();
        await screen.findByText('项目甲');
        const input = screen.getByRole('searchbox', { name: '搜索项目标题' });
        const initialCalls = api.rows.mock.calls.length;
        fireEvent.compositionStart(input);
        fireEvent.change(input, { target: { value: '项目中文' } });
        fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 });
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 350)); });
        expect(api.rows).toHaveBeenCalledTimes(initialCalls);
        fireEvent.compositionEnd(input, { data: '文' });
        fireEvent.keyDown(input, { key: 'Enter' });
        await waitFor(() => expect(api.rows.mock.calls[api.rows.mock.calls.length - 1]?.[0].config.keyword).toBe('项目中文'));
        fireEvent.click(screen.getByRole('button', { name: '清空搜索' }));
        await waitFor(() => expect((input as HTMLInputElement).value).toBe(''));
        expect(input).toBe(document.activeElement);
    });
    it('详情打开、切换和关闭同步当前行', async () => {
        mount();
        fireEvent.click(await screen.findByText('项目甲'));
        expect(row('项目甲').getAttribute('aria-selected')).toBe('true');
        fireEvent.click(screen.getByRole('button', { name: '下一项目' }));
        expect(row('项目甲').getAttribute('aria-selected')).toBe('false');
        expect(row('项目乙').getAttribute('aria-selected')).toBe('true');
        fireEvent.click(screen.getByRole('button', { name: '关闭详情' }));
        expect(row('项目乙').getAttribute('aria-selected')).toBe('false');
    });
    it('只有名称列时保持左对齐', async () => {
        api.single = true;
        mount();
        await screen.findByText('项目甲');
        expect(within(row('项目甲')).getAllByRole('cell')[0].style.textAlign).not.toBe('right');
    });
    it('分组刷新与关闭详情保留已折叠分组及可见记录', async () => {
        api.grouped = true;
        mount();
        await screen.findByText('项目甲');
        await screen.findByText('项目乙');
        const closedGroup = screen.getByRole('button', { name: /closed/ });
        fireEvent.click(closedGroup);
        expect(closedGroup.getAttribute('aria-expanded')).toBe('false');
        let finishRefresh!: (value: typeof groups) => void;
        api.groups.mockImplementationOnce(() => new Promise(resolve => { finishRefresh = resolve; }));
        act(() => { window.dispatchEvent(new Event(PROJECT_LIST_REFRESH_EVENT)); });
        await waitFor(() => expect(api.groups).toHaveBeenCalledTimes(2));
        expect(screen.getByText('项目甲')).toBeTruthy();
        expect(screen.queryByText('项目乙')).toBeNull();
        await act(async () => { finishRefresh(groups); });
        expect(screen.getByRole('button', { name: /closed/ }).getAttribute('aria-expanded')).toBe('false');
        fireEvent.click(screen.getByText('项目甲'));
        fireEvent.click(screen.getByRole('button', { name: '关闭详情' }));
        await waitFor(() => expect(api.groups).toHaveBeenCalledTimes(3));
        expect(screen.queryByText('项目乙')).toBeNull();
    });
});
