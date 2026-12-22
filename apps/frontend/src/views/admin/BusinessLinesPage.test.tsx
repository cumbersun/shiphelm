import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import type { ParentBusiness } from '@/api/parentBusinessApi';
import { BusinessLinesPage } from './BusinessLinesPage';

const state = vi.hoisted(() => ({
    businesses: [] as ParentBusiness[],
    moduleDeleteCounts: { childrenCount: 0, businessReferencesCount: 0, personnelModuleReferencesCount: 0 },
    moduleDeleteCheckCalls: 0,
}));
vi.mock('@/api/parentBusinessApi', () => ({
    useConfigurableParentBusinessesQuery: () => ({ data: { list: state.businesses, total: 1 } }),
    useCreateParentBusinessMutation: () => ({}),
    usePatchParentBusinessMutation: () => ({}),
    useDeleteParentBusinessMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
    useEnsureBusinessNexusWikiMutation: () => ({}),
    fetchBusinessDeleteConflictCounts: vi.fn().mockResolvedValue({ childrenCount: 0, modulesCount: 0 }),
}));
vi.mock('@/api/businessModuleApi', () => ({
    fetchBusinessModuleDeleteConflictCounts: vi.fn(async () => {
        state.moduleDeleteCheckCalls += 1;
        return state.moduleDeleteCounts;
    }),
    useCreateBusinessModuleMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
    usePatchBusinessModuleMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
    useDeleteBusinessModuleMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
    getBusinessModuleDeleteConflictCounts: () => null,
}));
vi.mock('@/api/spaceApi', () => ({ useSpacesQuery: () => ({ data: { list: [{ id: 'space', name: 'Space' }] } }) }));
vi.mock('./BusinessRepositoryModal', () => ({
    BusinessRepositoryModal: ({ business }: { business?: ParentBusiness }) => business ? <div role="dialog">仓库：{business.name}</div> : null,
}));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/Tag'),
    ...await import('@/ui/Dialog'),
    ...await import('@/ui/DangerConfirmDialog'),
    ...await import('@/ui/ListActionButtons'),
    ...await import('@/ui/data-table'),
    CreateButton: () => null,
    SearchInput: ({ value, onChange }: React.InputHTMLAttributes<HTMLInputElement>) => <input aria-label="搜索业务线" value={value} onChange={onChange} />,
}));
vi.mock('@/ui/EmptyState', () => ({ EmptyState: ({ label }: { label: string }) => <div>{label}</div> }));

beforeEach(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });
    const child = { id: 'child', name: '停用子级', status: 'INACTIVE' as const, spaceId: 'space', spaceName: 'Space', createdAt: 1, updatedAt: 1, repositories: [] };
    state.businesses = [{ ...child, id: 'parent', name: '一级业务线', status: 'ACTIVE', hasChildren: true, children: [child], repositories: [{ id: 'repo', repoName: 'parent-repo', repoUrl: 'https://gitlab.example.com/repo.git', devTags: ['FE'], createdAt: 1, updatedAt: 1 }] }];
    state.moduleDeleteCounts = { childrenCount: 0, businessReferencesCount: 0, personnelModuleReferencesCount: 0 };
    state.moduleDeleteCheckCalls = 0;
});

const renderPage = () => render(<MemoryRouter><BusinessLinesPage repositoryOnly /></MemoryRouter>);

describe('business management inactive children', () => {
    it('keeps the business line column fixed on the left with the expand control inside the name cell', () => {
        renderPage();
        const businessLineHeader = screen.getByRole('columnheader', { name: '业务线' });
        expect(businessLineHeader.classList.contains('sticky')).toBe(true);
        const businessCell = screen.getByText('一级业务线').closest('td');
        const expandButton = screen.getByRole('button', { name: '展开 一级业务线 的下级' });
        expect(expandButton.closest('td')).toBe(businessCell);
        expect(businessCell?.classList.contains('sticky')).toBe(true);
        expect(screen.queryByText('停用子级')).toBeNull();
    });

    it('shows inactive child and keeps parent repository entry accessible', () => {
        renderPage();
        fireEvent.click(screen.getByRole('button', { name: '展开 一级业务线 的下级' }));
        expect(screen.getByText('停用子级')).toBeTruthy();
        expect(screen.getByText('停用')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '1 个仓库' }));
        expect(screen.getByRole('dialog').textContent).toBe('仓库：一级业务线');
    });

    it('expands children instead of opening parent repositories when an active child exists', () => {
        state.businesses[0].children.push({ ...state.businesses[0].children[0], id: 'active', name: '启用子级', status: 'ACTIVE' });
        renderPage();
        fireEvent.click(screen.getByRole('button', { name: '添加仓库' }));
        expect(screen.getByText('启用子级')).toBeTruthy();
        expect(screen.getByText('停用子级')).toBeTruthy();
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('does not allow parent binding when search hides an active sibling', () => {
        state.businesses[0].children.push({ ...state.businesses[0].children[0], id: 'active', name: '启用子级', status: 'ACTIVE' });
        renderPage();
        fireEvent.change(screen.getByRole('textbox', { name: '搜索业务线' }), { target: { value: '停用子级' } });
        expect(screen.queryByText('启用子级')).toBeNull();
        fireEvent.click(screen.getAllByRole('button', { name: '添加仓库' })[0]);
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('searches modules and expands their business line ancestors', async () => {
        state.businesses[0].children[0].modules = [
            { id: 'module-1', spaceId: 'space', businessId: 'child', name: '支付网关', status: 'ACTIVE', version: 1 },
        ];
        renderPage();
        fireEvent.change(screen.getByRole('textbox', { name: '搜索业务线' }), { target: { value: '支付网关' } });
        expect(await screen.findByText('支付网关')).toBeTruthy();
    });

    it('keeps parent modules visible when the business line has children', async () => {
        state.businesses[0].modules = [
            { id: 'parent-module', spaceId: 'space', businessId: 'parent', name: '父级模块', status: 'ACTIVE', version: 1 },
        ];
        renderPage();
        fireEvent.click(screen.getByRole('button', { name: '展开 一级业务线 的下级' }));
        expect(await screen.findByText('父级模块')).toBeTruthy();
        expect(screen.getByText('子 1 · 模块 1')).toBeTruthy();
    });

    it('shows the current parent business name when editing a module under a parent with children', async () => {
        state.businesses[0].modules = [
            { id: 'parent-module', spaceId: 'space', businessId: 'parent', name: '父级模块', status: 'ACTIVE', version: 1 },
        ];
        render(<MemoryRouter><BusinessLinesPage /></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '展开 一级业务线 的下级' }));
        const moduleRow = screen.getByRole('row', { name: /父级模块/ });
        fireEvent.click(within(moduleRow).getByRole('button', { name: /编辑/ }));

        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByText('一级业务线')).toBeTruthy();
        expect(within(dialog).queryByText('parent')).toBeNull();
    });

    it('opens the add-module form from a child business line', () => {
        render(<MemoryRouter><BusinessLinesPage /></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '展开 一级业务线 的下级' }));
        fireEvent.click(screen.getByRole('button', { name: /添加模块/ }));
        expect(screen.getByText('增加模块')).toBeTruthy();
        expect(screen.queryByText('状态', { selector: 'label' })).toBeNull();
    });

    it('shows one required message when adding a module without a name', async () => {
        render(<MemoryRouter><BusinessLinesPage /></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '展开 一级业务线 的下级' }));
        fireEvent.click(screen.getByRole('button', { name: /添加模块/ }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByText('增加模块')).toBeTruthy();
        fireEvent.click(within(dialog).getByRole('button', { name: '确认' }));

        await waitFor(() => expect(screen.getAllByText('请填写模块名称')).toHaveLength(1));
    });

    it('blocks module deletion before confirmation when personnel still use it', async () => {
        state.businesses[0].children[0].modules = [
            { id: 'module-1', spaceId: 'space', businessId: 'child', name: '支付网关', status: 'ACTIVE', version: 1 },
        ];
        state.moduleDeleteCounts.personnelModuleReferencesCount = 2;
        render(<MemoryRouter><BusinessLinesPage /></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '展开 一级业务线 的下级' }));
        fireEvent.click(screen.getByRole('button', { name: '展开 停用子级 的下级' }));
        const moduleRow = screen.getByRole('row', { name: /支付网关/ });
        fireEvent.click(within(moduleRow).getByRole('button', { name: /删除/ }));
        await waitFor(() => expect(state.moduleDeleteCheckCalls).toBe(1));
        expect(screen.queryByText('确认删除「支付网关」？删除后不可恢复。')).toBeNull();
    });

    it('allows module deletion when only its business line has references', async () => {
        state.businesses[0].children[0].modules = [
            { id: 'module-1', spaceId: 'space', businessId: 'child', name: '支付网关', status: 'ACTIVE', version: 1 },
        ];
        state.moduleDeleteCounts.businessReferencesCount = 1;
        render(<MemoryRouter><BusinessLinesPage /></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '展开 一级业务线 的下级' }));
        fireEvent.click(screen.getByRole('button', { name: '展开 停用子级 的下级' }));
        const moduleRow = screen.getByRole('row', { name: /支付网关/ });
        fireEvent.click(within(moduleRow).getByRole('button', { name: /删除/ }));

        expect(await screen.findByText('确认删除「支付网关」？删除后不可恢复。')).toBeTruthy();
    });
});
