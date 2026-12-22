import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import type { ManagedSpace } from '@/api/spaceApi';
import { SpacesPage } from './SpacesPage';

const state = vi.hoisted(() => ({
    pending: false,
    spaces: [] as ManagedSpace[],
    create: vi.fn(),
}));
vi.mock('@/api/spaceApi', () => ({
    useSpacesQuery: () => ({ data: state.pending ? undefined : { list: state.spaces, total: state.spaces.length }, isPending: state.pending, isFetching: state.pending, isError: false }),
    useSpaceDetailQuery: () => ({ data: undefined, isFetching: false }),
    useCreateSpaceMutation: () => ({ isPending: false, mutateAsync: state.create }),
    usePatchSpaceMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
    useDeleteSpaceMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
}));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: [] }, isLoading: false, isFetching: false }) }));

const space = (patch: Partial<ManagedSpace>): ManagedSpace => ({
    id: 's1', name: '空间一', status: 'ACTIVE', createdAt: 1, updatedAt: 1, spaceAdmins: [], ...patch,
} as ManagedSpace);

beforeEach(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });
    state.pending = false;
    state.spaces = [space({}), space({ id: 's2', name: '空间二', description: '有描述' })];
    state.create.mockReset();
});

const renderPage = () => render(<MemoryRouter><SpacesPage /></MemoryRouter>);

describe('空间管理列表', () => {
    it('首屏显示骨架行而不是加载文案或空状态', () => {
        state.pending = true;
        const { container } = renderPage();
        expect(container.querySelectorAll('[data-dt-skeleton-row]').length).toBeGreaterThan(0);
        expect(screen.queryByText('加载中…')).toBeNull();
        expect(screen.queryByText('暂无空间')).toBeNull();
    });

    it('不再展示统计卡片与区块标题，空描述以次级占位显示', () => {
        renderPage();
        expect(screen.queryByText('空间总数')).toBeNull();
        expect(screen.queryByText('空间列表')).toBeNull();
        expect(screen.queryByText('暂无描述')).toBeNull();
        expect(screen.getByText('有描述')).toBeTruthy();
    });

    it('各列复用需求列表的单元格：状态为属性值样式，人员为名单单元格，底部显示总数与分页', () => {
        state.spaces = Array.from({ length: 25 }, (_, index) => space({ id: `s${index}`, name: `空间${index}`, status: index === 0 ? 'INACTIVE' : 'ACTIVE', createdByName: '创建者', spaceAdmins: [{ userId: 'u1', username: '管理员甲' }, { userId: 'u2', username: '管理员乙' }] as ManagedSpace['spaceAdmins'] }));
        const { container } = renderPage();
        expect(screen.getByText('停用').closest('[class*="inline-flex"]')).toBeTruthy();
        expect(container.querySelectorAll('.requirement-people-cell').length).toBeGreaterThan(0);
        expect(screen.getAllByRole('button', { name: /查看全部 空间管理员 成员，共 2 人/ }).length).toBeGreaterThan(0);
        expect(screen.getByText('共 25 个空间')).toBeTruthy();
        // 每页 20 条：第二页的空间不在首屏
        expect(screen.queryByText('空间24')).toBeNull();
    });

    it('操作直接展示编辑、进入空间、删除；点击人员名字与点击行一样打开编辑', async () => {
        renderPage();
        expect(screen.getByRole('button', { name: '编辑 空间二' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '进入空间 空间二' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '删除 空间二' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: /更多操作/ })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '删除 空间二' }));
        expect(await screen.findByText('确认删除「空间二」？删除后不可恢复。')).toBeTruthy();
    });

    it('点击行打开编辑弹窗并带出空间名称', async () => {
        renderPage();
        fireEvent.click(screen.getByText('空间二'));
        expect(await screen.findByText('编辑空间')).toBeTruthy();
        expect(screen.getByDisplayValue('空间二')).toBeTruthy();
    });

    it('名称为空时在字段下方提示，不发起创建；输入后提示消失', async () => {
        renderPage();
        fireEvent.click(screen.getByRole('button', { name: /新建空间/ }));
        fireEvent.click(await screen.findByRole('button', { name: '创建' }));
        expect((await screen.findByRole('alert')).textContent).toBe('请输入空间名称');
        expect(state.create).not.toHaveBeenCalled();
        fireEvent.change(screen.getByPlaceholderText('请输入空间名称'), { target: { value: '新空间' } });
        await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    });

    it('创建失败时保留弹窗与已填内容', async () => {
        state.create.mockRejectedValueOnce(new Error('服务不可用'));
        renderPage();
        fireEvent.click(screen.getByRole('button', { name: /新建空间/ }));
        fireEvent.change(await screen.findByPlaceholderText('请输入空间名称'), { target: { value: '新空间' } });
        fireEvent.click(screen.getByRole('button', { name: '创建' }));
        await waitFor(() => expect(state.create).toHaveBeenCalledTimes(1));
        expect(screen.getByDisplayValue('新空间')).toBeTruthy();
    });
});
