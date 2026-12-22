import type { ReactNode } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import type { Requirement } from '@/types/requirementWorkflow';
import type { BoardPageProps } from '@/views/requirement-lifecycle/BoardPageV5';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';

// 验证真实抽屉的节点透传与关联需求隔离，正文及浮层作为组件依赖替身。
vi.mock('@/ui', () => ({ RightDrawer: ({ children, open }: { children: ReactNode; open: boolean }) => open ? children : null }));
vi.mock('@/components/WindowTopBar', () => ({ WINDOW_TOP_BAR_HEIGHT: 0, isDesktopClient: () => false }));
vi.mock('@/views/requirement-lifecycle/BoardPageV5', () => ({
    BoardPageV5: ({ requirementId, initialSelectedCardId, initialWorkItemId, onOpenRequirementPreview, onClosePreview, onCopiedRequirementCreated }: BoardPageProps) => (
        <section aria-label="需求正文" data-requirement={requirementId} data-node={initialSelectedCardId} data-task={initialWorkItemId}>
            <button onClick={() => onOpenRequirementPreview?.('req-linked', 'test_1')}>打开关联需求</button>
            <button onClick={onClosePreview}>返回</button>
            <button onClick={() => onCopiedRequirementCreated?.({ id: 'req-copy' } as Requirement)}>打开复制需求</button>
        </section>
    ),
}));

describe('工作台需求节点预览', () => {
    const preview = (initialSelectedCardId?: string, initialWorkItemId?: string) => (
        <MemoryRouter>
            <RequirementDetailPreviewDrawer open requirementId="req-1" onOpenChange={vi.fn()}
                initialSelectedCardId={initialSelectedCardId} initialWorkItemId={initialWorkItemId} />
        </MemoryRouter>
    );

    it('透传节点定位且不打开任务详情，支持同需求切换节点', () => {
        const { rerender } = render(preview('release_1'));
        expect(screen.getByRole('region', { name: '需求正文' }).getAttribute('data-node')).toBe('release_1');
        expect(screen.getByRole('region', { name: '需求正文' }).hasAttribute('data-task')).toBe(false);
        rerender(preview('test_1'));
        expect(screen.getByRole('region', { name: '需求正文' }).getAttribute('data-node')).toBe('test_1');
    });

    it('未传节点时保留其他入口的任务详情行为', () => {
        render(preview(undefined, 'task-1'));
        expect(screen.getByRole('region', { name: '需求正文' }).hasAttribute('data-node')).toBe(false);
        expect(screen.getByRole('region', { name: '需求正文' }).getAttribute('data-task')).toBe('task-1');
    });

    it('关联需求不继承宿主节点，返回时优先恢复离开时的节点', () => {
        render(preview('release_1'));
        fireEvent.click(screen.getByRole('button', { name: '打开关联需求' }));
        expect(screen.getByRole('region', { name: '需求正文' }).getAttribute('data-requirement')).toBe('req-linked');
        expect(screen.getByRole('region', { name: '需求正文' }).hasAttribute('data-node')).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '返回' }));
        expect(screen.getByRole('region', { name: '需求正文' }).getAttribute('data-requirement')).toBe('req-1');
        expect(screen.getByRole('region', { name: '需求正文' }).getAttribute('data-node')).toBe('test_1');
    });

    it('复制需求不继承源需求节点', () => {
        render(preview('release_1'));
        fireEvent.click(screen.getByRole('button', { name: '打开复制需求' }));
        expect(screen.getByRole('region', { name: '需求正文' }).getAttribute('data-requirement')).toBe('req-copy');
        expect(screen.getByRole('region', { name: '需求正文' }).hasAttribute('data-node')).toBe(false);
    });
});
