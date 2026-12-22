import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { WorkflowHubList, type WorkflowSummary } from './WorkflowHubList';
import { DEFAULT_WORKFLOW_LIST_QUERY } from './workflowListQuery';
import { workflowColumnsStorageKey } from './workflowListColumns';

const workflows: WorkflowSummary[] = [
    {
        id: 'risk-review',
        name: '需求风险评审',
        description: '串联需求分析、风险判断和人工确认',
        scene: '需求设计',
        scopeType: 'PERSONAL',
        owner: '我',
        ownerAvatarUrl: 'https://example.com/avatar.png',
        nodeCount: 5,
        callCount: 12,
        favoriteCount: 4,
        currentVersion: 'v1.1.0',
        binding: '产品需求流程 / 需求测试 / 测试设计',
        status: 'PUBLISHED',
        isOwned: true,
        isFavorited: true,
        updatedAt: '2026-09-20 10:00:00',
    },
    {
        id: 'code-quality',
        name: '代码质量门禁',
        description: '代码审查后进入人工检查',
        scene: '研发效能',
        scopeType: 'ORGANIZATION',
        owner: '研发效能组',
        nodeCount: 4,
        callCount: 30,
        favoriteCount: 2,
        currentVersion: 'v1.0.0',
        binding: '未绑定流程节点',
        status: 'DRAFT',
        isOwned: false,
        isFavorited: false,
        updatedAt: '2026-09-18 10:00:00',
    },
];

describe('WorkflowHub list', () => {
    beforeEach(() => localStorage.clear());
    it('uses the shared list table with a fixed header outside the scroll area', () => {
        const { container } = render(<WorkflowHubList workflows={workflows} onOpen={vi.fn()} onCreate={vi.fn()} />);

        expect(container.querySelector('[data-dt-fixed-header]')).toBeTruthy();
        expect(screen.getByText('共 2 个 Workflow')).toBeTruthy();
    });

    it('uses Hub information hierarchy and creation-only metadata', () => {
        const onOpen = vi.fn();
        const onCreate = vi.fn();
        const onToggleFavorite = vi.fn();
        render(<WorkflowHubList workflows={workflows} onOpen={onOpen} onCreate={onCreate} onToggleFavorite={onToggleFavorite} />);

        expect(screen.getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual([
            '名称', '描述', '使用场景', '级别', '使用位置', '节点数', '所有者', '版本', '调用次数', '收藏人数', '最近更新时间', '状态', '操作',
        ]);
        const row = screen.getByRole('button', { name: '查看 需求风险评审' }).closest('tr')!;
        expect(Array.from(row.children).slice(2, 10).map((cell) => cell.querySelector('.requirement-people-name')?.textContent ?? cell.textContent)).toEqual([
            '需求设计', '个人级', '产品需求流程 / 需求测试 / 测试设计', '5', '我', 'v1.1.0', '12', '4',
        ]);
        expect(row.children[0].textContent).toBe(workflows[0].name);
        expect(row.children[1].textContent).toBe(workflows[0].description);
        expect(within(row).getByText('5')).toBeTruthy();
        expect(within(row).getByText('v1.1.0')).toBeTruthy();
        expect(within(row).getByText('产品需求流程 / 需求测试 / 测试设计')).toBeTruthy();
        expect(within(row).getByText('12')).toBeTruthy();
        expect(within(row).getByRole('button', { name: '查看详情 需求风险评审' })).toBeTruthy();
        const favoriteButton = within(row).getByRole('button', { name: '取消收藏 需求风险评审' });
        expect(favoriteButton.closest('td')).toBe(row.children[9]);
        expect(within(favoriteButton).getByText('4')).toBeTruthy();
        expect(favoriteButton.querySelector('[aria-hidden="true"]')).toBeTruthy();
        fireEvent.click(favoriteButton);
        expect(onToggleFavorite).toHaveBeenCalledWith('risk-review', false);
        expect(onOpen).not.toHaveBeenCalled();
        expect(screen.queryByText('运行状态')).toBeNull();

        fireEvent.click(screen.getByRole('button', { name: '查看 需求风险评审' }));
        expect(onOpen).toHaveBeenCalledWith('risk-review');
        fireEvent.click(screen.getByRole('button', { name: '新建 Workflow' }));
        expect(onCreate).toHaveBeenCalledOnce();
    });

    it('exposes continue editing for draft workflows', () => {
        const onOpen = vi.fn();
        render(<WorkflowHubList workflows={workflows} onOpen={onOpen} onCreate={vi.fn()} />);

        const edit = screen.getByRole('button', { name: '继续编辑 代码质量门禁' });
        const view = screen.getByRole('button', { name: '查看详情 需求风险评审' });
        expect(edit.textContent).toBe('继续编辑');
        expect(view.textContent).toBe('查看详情');
        fireEvent.click(edit);
        expect(onOpen).toHaveBeenCalledExactlyOnceWith('code-quality');
        onOpen.mockClear();
        fireEvent.click(view);
        expect(onOpen).toHaveBeenCalledExactlyOnceWith('risk-review');
    });

    it('shows the shared empty placeholder when a Workflow has no description', () => {
        render(<WorkflowHubList workflows={[{ ...workflows[0], description: '   ' }]} onOpen={vi.fn()} onCreate={vi.fn()} />);

        const row = screen.getByRole('button', { name: '查看 需求风险评审' }).closest('tr')!;
        expect(row.children[1].textContent).toBe('-');
    });

    it('sorts the three columns in both directions and restores the latest-update default', () => {
        render(<WorkflowHubList workflows={workflows} onOpen={vi.fn()} onCreate={vi.fn()} onToggleFavorite={vi.fn()} />);
        const names = () => screen.getAllByRole('row').slice(1).map((row) => within(row).getByRole('button', { name: /^查看 / }).getAttribute('aria-label'));
        expect(names()).toEqual(['查看 需求风险评审', '查看 代码质量门禁']);

        const calls = screen.getByRole('button', { name: /^调用次数/ });
        fireEvent.click(calls);
        expect(names()).toEqual(['查看 代码质量门禁', '查看 需求风险评审']);
        expect(calls.getAttribute('aria-sort')).toBe('descending');
        fireEvent.click(calls);
        expect(names()).toEqual(['查看 需求风险评审', '查看 代码质量门禁']);
        expect(calls.getAttribute('aria-sort')).toBe('ascending');
        fireEvent.click(calls);
        expect(names()).toEqual(['查看 需求风险评审', '查看 代码质量门禁']);
        expect(calls.getAttribute('aria-sort')).toBeNull();

        const favorites = screen.getByRole('button', { name: /^收藏人数/ });
        fireEvent.click(favorites);
        expect(names()).toEqual(['查看 需求风险评审', '查看 代码质量门禁']);
        fireEvent.click(favorites);
        expect(names()).toEqual(['查看 代码质量门禁', '查看 需求风险评审']);

        const updated = screen.getByRole('button', { name: /^最近更新时间/ });
        fireEvent.click(updated);
        expect(names()).toEqual(['查看 需求风险评审', '查看 代码质量门禁']);
        fireEvent.click(updated);
        expect(names()).toEqual(['查看 代码质量门禁', '查看 需求风险评审']);
        expect(updated.getAttribute('aria-sort')).toBe('ascending');
        fireEvent.click(updated);
        expect(names()).toEqual(['查看 需求风险评审', '查看 代码质量门禁']);
    });

    it('omits the sort dropdown and preserves column sorting after filtering', () => {
        render(<WorkflowHubList workflows={workflows} onOpen={vi.fn()} onCreate={vi.fn()} onToggleFavorite={vi.fn()} />);

        expect(screen.queryByRole('combobox', { name: '排序方式' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /^调用次数/ }));
        let rows = screen.getAllByRole('row').slice(1);
        expect(within(rows[0]).getByText('代码质量门禁')).toBeTruthy();
        expect(screen.getByRole('button', { name: /^调用次数/ }).getAttribute('aria-sort')).toBe('descending');

        fireEvent.click(screen.getByRole('tab', { name: '我创建的' }));
        expect(screen.getAllByRole('row')).toHaveLength(2);
        fireEvent.click(screen.getByRole('tab', { name: '全部' }));
        expect(within(screen.getAllByRole('row')[1]).getByText('代码质量门禁')).toBeTruthy();

        fireEvent.click(screen.getByRole('button', { name: /^收藏人数/ }));
        rows = screen.getAllByRole('row').slice(1);
        expect(within(rows[0]).getByText('需求风险评审')).toBeTruthy();
        expect(screen.getByRole('button', { name: /^收藏人数/ }).getAttribute('aria-sort')).toBe('descending');

        fireEvent.click(screen.getByRole('button', { name: /^最近更新时间/ }));
        rows = screen.getAllByRole('row').slice(1);
        expect(within(rows[0]).getByText('需求风险评审')).toBeTruthy();
        expect(screen.getByRole('button', { name: /^最近更新时间/ }).getAttribute('aria-sort')).toBe('descending');
    });

    it('filters by ownership, favorites, scene, scope and search', () => {
        render(<WorkflowHubList workflows={workflows} onOpen={vi.fn()} onCreate={vi.fn()} />);

        fireEvent.click(screen.getByRole('tab', { name: '我创建的' }));
        expect(screen.getByText('需求风险评审')).toBeTruthy();
        expect(screen.queryByText('代码质量门禁')).toBeNull();

        fireEvent.click(screen.getByRole('tab', { name: '全部' }));
        fireEvent.change(screen.getByRole('combobox', { name: '使用场景' }), { target: { value: '研发效能' } });
        expect(screen.getByText('代码质量门禁')).toBeTruthy();

        fireEvent.change(screen.getByRole('combobox', { name: '使用场景' }), { target: { value: 'all' } });
        expect(Array.from((screen.getByRole('combobox', { name: '级别' }) as HTMLSelectElement).options).map((option) => option.value)).toEqual(['', 'all', 'PERSONAL', 'ORGANIZATION']);
        fireEvent.change(screen.getByRole('combobox', { name: '级别' }), { target: { value: 'PERSONAL' } });
        expect(screen.getByText('需求风险评审')).toBeTruthy();

        fireEvent.change(screen.getByRole('combobox', { name: '级别' }), { target: { value: 'all' } });
        fireEvent.change(screen.getByPlaceholderText('搜索Workflow'), { target: { value: '人工检查' } });
        expect(screen.getByText('代码质量门禁')).toBeTruthy();

        fireEvent.change(screen.getByPlaceholderText('搜索Workflow'), { target: { value: '' } });
        fireEvent.click(screen.getByRole('tab', { name: '我收藏的' }));
        expect(screen.getByText('需求风险评审')).toBeTruthy();
        expect(screen.queryByText('代码质量门禁')).toBeNull();
    });

    it('toggles columns, restores preferences after remount, and isolates users', async () => {
        const props = { workflows, onOpen: vi.fn(), onCreate: vi.fn(), preferenceKey: 'alice' };
        const first = render(<WorkflowHubList {...props} />);
        fireEvent.click(screen.getByRole('button', { name: '列配置' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '描述' }));
        fireEvent.click(screen.getByRole('button', { name: '应用' }));
        expect(screen.queryByRole('columnheader', { name: '描述' })).toBeNull();
        expect(screen.queryByText(workflows[0].description)).toBeNull();
        first.unmount();
        const second = render(<WorkflowHubList {...props} />);
        expect(screen.queryByRole('columnheader', { name: '描述' })).toBeNull();
        second.unmount();
        render(<WorkflowHubList {...props} preferenceKey="bob" />);
        expect(screen.getByRole('columnheader', { name: '描述' })).toBeTruthy();
    });

    it('keeps headers and cells aligned after reordering columns', async () => {
        vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
        render(<WorkflowHubList workflows={workflows} onOpen={vi.fn()} onCreate={vi.fn()} />);
        fireEvent.click(screen.getByRole('button', { name: '列配置' }));
        fireEvent.click(await screen.findByRole('button', { name: '上移描述' }));
        fireEvent.click(screen.getByRole('button', { name: '应用' }));
        expect(screen.getAllByRole('columnheader').slice(0, 2).map(cell => cell.textContent)).toEqual(['描述', '名称']);
        const row = screen.getByRole('button', { name: '查看 需求风险评审' }).closest('tr')!;
        expect(row.children[0].textContent).toBe(workflows[0].description);
        expect(row.children[1].textContent).toBe(workflows[0].name);
        expect(JSON.parse(localStorage.getItem(workflowColumnsStorageKey('anonymous'))!).order[0]).toBe('description');
        vi.unstubAllGlobals();
    });

    it('offers recovery when all columns are hidden', () => {
        localStorage.setItem(workflowColumnsStorageKey('anonymous'), JSON.stringify({ visible: [], order: [] }));
        render(<WorkflowHubList workflows={workflows} onOpen={vi.fn()} onCreate={vi.fn()} />);
        expect(screen.getByText('请选择要显示的列')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '恢复默认列' }));
        expect(screen.getAllByRole('columnheader')).toHaveLength(13);
    });

    it('uses Shanghai list timestamps and explicit favorite states', () => {
        render(<WorkflowHubList workflows={[{ ...workflows[0], updatedAt: '2026-10-23T02:05:06Z' }]} onOpen={vi.fn()} onCreate={vi.fn()} />);
        expect(screen.getByText(/^2026-10-23/)).toBeTruthy();
        expect(screen.getByRole('button', { name: '取消收藏 需求风险评审' })).toBeTruthy();
    });

    it('paginates rows and resets to the first page when filters or page size change', () => {
        const many = Array.from({ length: 25 }, (_, index) => ({ ...workflows[0], id: String(index).padStart(2, '0'), name: `流程${index}` }));
        render(<WorkflowHubList workflows={many} onOpen={vi.fn()} onCreate={vi.fn()} />);
        expect(screen.getAllByRole('row')).toHaveLength(21);
        expect(screen.getByText('共 25 个 Workflow')).toBeTruthy();
        fireEvent.click(screen.getByTestId('gate-pagination-next'));
        expect(screen.getAllByRole('row')).toHaveLength(6);
        expect(screen.getByTestId('gate-pagination-label').textContent).toBe('2/2');
        fireEvent.change(screen.getByDisplayValue('20 条/页'), { target: { value: '10' } });
        expect(screen.getByTestId('gate-pagination-label').textContent).toBe('1/3');
        fireEvent.click(screen.getByTestId('gate-pagination-next'));
        fireEvent.change(screen.getByPlaceholderText('搜索Workflow'), { target: { value: '流程24' } });
        expect(screen.getAllByRole('row')).toHaveLength(2);
        expect(screen.getByTestId('gate-pagination-label').textContent).toBe('1/1');
    });

    it('passes server paging and resets all query-changing actions', () => {
        const onQueryChange = vi.fn();
        const query = { ...DEFAULT_WORKFLOW_LIST_QUERY, page: 2 };
        render(<WorkflowHubList workflows={workflows} query={query} total={45} onQueryChange={onQueryChange} onOpen={vi.fn()} onCreate={vi.fn()} />);
        // Already paginated rows must not be sliced again on page 2.
        expect(screen.getAllByRole('row')).toHaveLength(3);
        fireEvent.click(screen.getByTestId('gate-pagination-next'));
        expect(onQueryChange).toHaveBeenLastCalledWith({ ...query, page: 3 });
        fireEvent.click(screen.getByRole('button', { name: /^调用次数/ }));
        expect(onQueryChange).toHaveBeenLastCalledWith({ ...query, page: 1, sort: { field: 'callCount', direction: 'desc' } });
        fireEvent.click(screen.getByRole('tab', { name: '我收藏的' }));
        expect(onQueryChange).toHaveBeenLastCalledWith({ ...query, page: 1, view: 'favorites' });
        fireEvent.change(screen.getByRole('combobox', { name: '级别' }), { target: { value: 'PERSONAL' } });
        expect(onQueryChange).toHaveBeenLastCalledWith({ ...query, page: 1, scope: 'PERSONAL' });
    });

    it('keeps loading, failure and initial empty states actionable', () => {
        const onCreate = vi.fn();
        const onRetry = vi.fn();
        const { rerender } = render(<WorkflowHubList workflows={[]} loading onOpen={vi.fn()} onCreate={onCreate} />);
        expect(screen.getAllByTestId('gate-skeleton').length).toBeGreaterThan(0);

        rerender(<WorkflowHubList workflows={[]} error onRetry={onRetry} onOpen={vi.fn()} onCreate={onCreate} />);
        fireEvent.click(screen.getByRole('button', { name: '重试' }));
        expect(onRetry).toHaveBeenCalledOnce();

        rerender(<WorkflowHubList workflows={[]} onOpen={vi.fn()} onCreate={onCreate} />);
        expect(screen.getByText('还没有 Workflow')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '立即创建' }));
        expect(onCreate).toHaveBeenCalledOnce();
    });
});
