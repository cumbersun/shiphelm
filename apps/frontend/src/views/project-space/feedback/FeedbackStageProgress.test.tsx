import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { FeedbackStageProgress } from './FeedbackStageProgress';

describe('feedback stage completion labels', () => {
    it.each([
        ['pending_acceptance', ['待受理', '受理中', '确认中', '审核中', '已关闭'], 0],
        ['processing', ['已受理', '受理中', '确认中', '审核中', '已关闭'], 1],
        ['pending_confirmation', ['已受理', '已处理', '确认中', '审核中', '已关闭'], 2],
        ['pending_review', ['已受理', '已处理', '已确认', '审核中', '已关闭'], 3],
        ['closed', ['已受理', '已处理', '已确认', '已审核', '已关闭'], 4],
    ] as const)('marks prior stages complete when current stage is %s', (stage, labels, completedCount) => {
        render(<FeedbackStageProgress currentStage={stage} isSuspended={false} />);
        const progress = screen.getByRole('region', { name: '反馈处理阶段' });
        const items = within(progress).getAllByRole('listitem');
        expect(items.map((item) => item.textContent)).toEqual(labels);
        expect(progress.querySelectorAll('[data-completed="true"]')).toHaveLength(completedCount);
        expect(progress.querySelectorAll('svg')).toHaveLength(completedCount);
        expect(progress.querySelector('[aria-current="step"]')?.textContent).toBe(labels[completedCount]);
        expect(within(progress).getAllByRole('button')).toHaveLength(5);
    });
    it('selects a future stage without changing the workflow stage', () => {
        const selected: string[] = [];
        render(<FeedbackStageProgress currentStage="processing" isSuspended={false} onSelect={(stage) => selected.push(stage)} />);
        fireEvent.click(screen.getByRole('button', { name: '审核中' }));
        expect(selected).toEqual(['pending_review']);
        expect(screen.getByRole('button', { name: '受理中' }).getAttribute('aria-current')).toBe('step');
    });
    it('restores processing labels after a return instead of retaining closed completion labels', () => {
        const view = render(<FeedbackStageProgress currentStage="closed" isSuspended={false} />);
        view.rerender(<FeedbackStageProgress currentStage="processing" isSuspended={false} />);
        expect(screen.queryByText('已处理')).toBeNull();
        expect(screen.queryByText('已确认')).toBeNull();
        expect(screen.queryByText('已审核')).toBeNull();
        expect(screen.getByText('受理中').getAttribute('aria-current')).toBe('step');
    });
    it('retains the suspended current stage and only marks earlier stages complete', () => {
        render(<FeedbackStageProgress currentStage="pending_confirmation" isSuspended />);
        expect(screen.getByText('已处理')).toBeTruthy();
        expect(screen.getByText('确认中').title).toContain('已挂起');
        expect(screen.queryByText('已确认')).toBeNull();
        expect(screen.getByText('审核中')).toBeTruthy();
    });
});
