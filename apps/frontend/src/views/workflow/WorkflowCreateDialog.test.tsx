import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { WorkflowCreateDialog } from './WorkflowCreateDialog';
import type { WorkflowDraft } from './workflowTypes';

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: { username: '发布人 Alice', user_key: 'alice', roles: ['SYSTEM_ADMIN'], is_super_admin: true } }),
}));

const copySource: WorkflowDraft = {
    id: 'source-1', name: '已有流程', description: 'Agent 生成初稿 → 人工检查', scopeType: 'PERSONAL', scene: '质量测试',
    status: 'PUBLISHED', owner: '我', nodeCount: 2, currentVersion: 'v1.2.0', callCount: 0, favoriteCount: 0, isOwned: true, isFavorited: false,
    graph: { nodes: [{ id: 'condition-1', type: 'condition', name: '条件判断', description: '判断', position: { x: 80, y: 80 } }], edges: [] },
    createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
};

describe('Workflow create dialog', () => {
    it('shows a visible error for an empty copy source and guides creation of a blank workflow', () => {
        const onCreate = vi.fn();
        render(<WorkflowCreateDialog open onOpenChange={vi.fn()} workflows={[]} onCreate={onCreate} />);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '首个流程' } });
        fireEvent.click(screen.getByRole('radio', { name: '复制现有' }));
        fireEvent.click(screen.getByRole('button', { name: '开始创建' }));
        expect(onCreate).not.toHaveBeenCalled();
        const error = screen.getByRole('alert');
        expect(error.textContent).toBe('暂无可复制的流程，请选择空白流程');
        expect(error.parentElement).toBe(screen.getByRole('button', { name: '开始创建' }).parentElement);
        fireEvent.click(screen.getByRole('button', { name: '创建空白流程' }));
        expect(screen.queryByRole('alert')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '开始创建' }));
        expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ name: '首个流程', creationMethod: 'BLANK', graph: { nodes: [], edges: [] } }));
    });

    it('requires a valid copy source even when a previously selected source disappears', () => {
        const onCreate = vi.fn();
        const { rerender } = render(<WorkflowCreateDialog open onOpenChange={vi.fn()} workflows={[copySource]} onCreate={onCreate} />);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '复制流程' } });
        fireEvent.click(screen.getByRole('radio', { name: '复制现有' }));
        fireEvent.click(screen.getByRole('button', { name: '开始创建' }));
        expect(screen.getByRole('alert').textContent).toBe('请选择要复制的流程');
        expect(onCreate).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('radio', { name: '已有流程' }));
        rerender(<WorkflowCreateDialog open onOpenChange={vi.fn()} workflows={[]} onCreate={onCreate} />);
        fireEvent.click(screen.getByRole('button', { name: '开始创建' }));
        expect(onCreate).not.toHaveBeenCalled();
        expect(screen.getByRole('alert').textContent).toBe('暂无可复制的流程，请选择空白流程');
    });

    it('only allows personal scope during creation', () => {
        render(<WorkflowCreateDialog open onOpenChange={vi.fn()} workflows={[]} onCreate={vi.fn()} />);
        const scopeSelect = screen.getByLabelText('级别') as HTMLSelectElement;
        expect(scopeSelect.closest('label')).toBeNull();
        expect(scopeSelect.disabled).toBe(true);
        expect(Array.from(scopeSelect.options).map((option) => option.value)).toEqual(expect.arrayContaining(['PERSONAL']));
        expect(Array.from(scopeSelect.options).map((option) => option.value)).not.toEqual(expect.arrayContaining(['BUSINESS_LINE', 'ORGANIZATION']));
        fireEvent.change(scopeSelect, { target: { value: 'ORGANIZATION' } });
        expect(scopeSelect.value).toBe('PERSONAL');
    });

    it('uses the full creation form and lets users search then select a Workflow to copy', () => {
        const onCreate = vi.fn();
        render(<WorkflowCreateDialog open onOpenChange={vi.fn()} workflows={[copySource]} onCreate={onCreate} />);

        expect(screen.getByRole('dialog')).toBeTruthy();
        expect(screen.getByLabelText('名称')).toBeTruthy();
        expect(screen.getByLabelText('描述')).toBeTruthy();
        expect(screen.getByText('个人级')).toBeTruthy();
        expect(screen.getByLabelText('如需升级组织级请联系管理员')).toBeTruthy();
        expect(screen.getByText('发布人 Alice')).toBeTruthy();
        expect(screen.getByLabelText('使用场景')).toBeTruthy();
        expect(screen.getByRole('radio', { name: '空白流程' })).toBeTruthy();
        expect(screen.getByRole('radio', { name: '使用模板' })).toBeTruthy();
        expect(screen.getByRole('radio', { name: '复制现有' })).toBeTruthy();

        const createButton = screen.getByRole('button', { name: '开始创建' }) as HTMLButtonElement;
        expect(createButton.disabled).toBe(true);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '一'.repeat(31) } });
        expect(createButton.disabled).toBe(true);

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '需求评审 Workflow' } });
        expect(createButton.disabled).toBe(false);
        expect(onCreate).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole('radio', { name: '复制现有' }));
        fireEvent.change(screen.getByLabelText('搜索要复制的流程'), { target: { value: '已有流程' } });
        expect(screen.getByRole('radiogroup', { name: '选择要复制的流程' })).toBeTruthy();
        const sourceRadio = screen.getByRole('radio', { name: '已有流程' });
        const sourceRow = sourceRadio.closest('label')!;
        expect(within(sourceRow).getByText('Agent 生成初稿 → 人工检查')).toBeTruthy();
        expect(within(sourceRow).getByText('质量测试')).toBeTruthy();
        expect(within(sourceRow).getByText('2 个节点 · v1.2.0')).toBeTruthy();
        expect(within(sourceRow).queryByText(/个人级|调用 0|草稿未绑定/)).toBeNull();
        fireEvent.click(sourceRadio);
        fireEvent.click(screen.getByRole('button', { name: '开始创建' }));

        expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({
            name: '需求评审 Workflow',
            creationMethod: 'COPY',
            graph: copySource.graph,
        }));
    });

    it('shows a draft label when a copied Workflow has no published version', () => {
        render(<WorkflowCreateDialog open onOpenChange={vi.fn()} workflows={[{ ...copySource, status: 'DRAFT', currentVersion: undefined, description: '' }]} onCreate={vi.fn()} />);
        fireEvent.click(screen.getByRole('radio', { name: '复制现有' }));
        const sourceRow = screen.getByRole('radio', { name: '已有流程' }).closest('label')!;
        expect(within(sourceRow).getByText('暂无说明')).toBeTruthy();
        expect(within(sourceRow).getByText('2 个节点 · 草稿')).toBeTruthy();
    });
});

it('creates an independent Abee five-step template with nested field and output configuration', () => {
    const onCreate = vi.fn();
    render(<WorkflowCreateDialog open onOpenChange={vi.fn()} workflows={[]} onCreate={onCreate} />);
    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '需求方案设计' } });
    fireEvent.click(screen.getByRole('radio', { name: '使用模板' }));
    fireEvent.click(screen.getByRole('button', { name: '开始创建' }));
    const seed = onCreate.mock.calls[0][0];
    expect(seed.creationMethod).toBe('TEMPLATE');
    expect(seed.graph.nodes).toHaveLength(5);
    seed.graph.nodes[0].outputSchema.fields[0].label = '副本修改';
    fireEvent.click(screen.getByRole('button', { name: '开始创建' }));
    expect(onCreate.mock.calls[1][0].graph.nodes[0].outputSchema.fields[0].label).toBe('需求名称');
});
