import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { WorkItem } from '@/types/requirementWorkflow';
import { RequirementTaskGroups } from './RequirementTaskGroups';

const nodes = [
    { id: 'design', title: '方案设计', requirementNodeId: 'node-design' },
    { id: '__requirement_quality_review__', title: '需求质量审查' },
    { id: 'dev', title: '开发', requirementNodeId: 'node-dev' },
];
const task = (id: string, nodeCode: string, status = 'pending'): WorkItem => ({
    id, title: id, nodeCode, requirementNodeId: `node-${nodeCode}`, requirementId: 'req',
    nodeTitle: nodeCode, workItemType: 'requirement', status, assigneeName: '',
});
const items = [task('开发任务', 'dev'), task('设计完成', 'design', 'completed'), task('设计待办', 'design'),
    { ...task('质量审查', 'design', 'completed'), workItemType: 'review', review: { reviewType: 'REQUIREMENT_QUALITY_REVIEW' } } as WorkItem];

describe('全部任务节点分组', () => {
    it('groups in flow order, separates AI reviews, counts completion and retains row actions', () => {
        const open = vi.fn();
        render(<RequirementTaskGroups items={items} nodes={nodes} renderItem={item => <button onClick={() => open(item.id)}>{item.title}</button>} />);
        expect(screen.getAllByRole('button', { expanded: true }).map(button => button.textContent)).toEqual([
            '方案设计1/2', '需求质量审查1/1', '开发0/1',
        ]);
        const design = screen.getByRole('region', { name: '方案设计任务' });
        expect(within(design).getByText('设计待办')).toBeTruthy();
        expect(within(design).queryByText('质量审查')).toBeNull();
        fireEvent.click(screen.getByText('设计待办'));
        expect(open).toHaveBeenCalledWith('设计待办');
    });
    it('collapses independently and preserves collapsed state when completion counts update', () => {
        const props = { nodes, renderItem: (item: WorkItem) => <button>{item.title}</button> };
        const { rerender } = render(<RequirementTaskGroups {...props} items={items} />);
        fireEvent.click(screen.getByRole('button', { name: '方案设计 已完成 1/2' }));
        expect(screen.getByRole('button', { name: '方案设计 已完成 1/2' }).getAttribute('aria-expanded')).toBe('false');
        expect(screen.getByText('开发任务')).toBeTruthy();
        rerender(<RequirementTaskGroups {...props} items={items.map(item => item.id === '设计待办' ? { ...item, status: 'completed' } : item)} />);
        expect(screen.getByRole('button', { name: '方案设计 已完成 2/2' }).getAttribute('aria-expanded')).toBe('false');
        fireEvent.click(screen.getByRole('button', { name: '方案设计 已完成 2/2' }));
        expect(screen.getByText('设计待办')).toBeTruthy();
    });
    it('matches physical node IDs and retains tasks outside the visible flow', () => {
        render(<RequirementTaskGroups nodes={nodes} items={[
            { ...task('仅有节点ID', ''), requirementNodeId: 'node-design' },
            { ...task('旧节点任务', 'legacy'), nodeTitle: '旧节点' },
        ]} renderItem={item => <span>{item.title}</span>} />);
        expect(within(screen.getByRole('region', { name: '方案设计任务' })).getByText('仅有节点ID')).toBeTruthy();
        expect(within(screen.getByRole('region', { name: '旧节点任务' })).getByText('旧节点任务')).toBeTruthy();
    });
    it('does not expose Workflow test controls in grouped or flat task lists', () => {
        const openTask = vi.fn();
        const props = { items, nodes, renderItem: (item: WorkItem) => <button onClick={() => openTask(item.id)}>{item.title}</button> };
        const { rerender } = render(<RequirementTaskGroups {...props} />);
        expect(screen.queryByRole('button', { name: /Workflow/ })).toBeNull();
        expect(screen.getAllByRole('button', { expanded: true }).map(button => button.textContent)).toEqual([
            '方案设计1/2', '需求质量审查1/1', '开发0/1',
        ]);
        rerender(<RequirementTaskGroups {...props} grouped={false} />);
        expect(screen.queryByRole('button', { name: /Workflow/ })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '设计待办' }));
        expect(openTask).toHaveBeenCalledExactlyOnceWith('设计待办');
    });
});
