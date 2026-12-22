import { useState } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { FEEDBACK_BRANCH_SITES } from './feedbackAttributeChoices';
import { FeedbackSiteFields } from './FeedbackSiteFields';

vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));

function Draft({ initial = [] }: { initial?: string[] }) {
    const [value, setValue] = useState(initial);
    return <><FeedbackSiteFields value={value} disabled={false} onChange={setValue} /><output>{JSON.stringify(value)}</output></>;
}

describe('feedback site hierarchy', () => {
    it('replaces the selected main site on branch select-all and clears only the branch sites', () => {
        render(<Draft />);
        fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '主站CEX' }));
        fireEvent.click(screen.getByRole('button', { name: '分站' }));
        expect(screen.queryByRole('checkbox', { name: '全局' })).toBeNull();
        expect(screen.getByRole('status').textContent).toBe('["主站CEX"]');

        const group = screen.getByRole<HTMLInputElement>('checkbox', { name: '全选分站' });
        fireEvent.click(group);
        expect(group.checked).toBe(true);
        expect(JSON.parse(screen.getByRole('status').textContent!)).toEqual(FEEDBACK_BRANCH_SITES);

        fireEvent.click(screen.getByRole('checkbox', { name: '日本站' }));
        expect(group.getAttribute('aria-checked')).toBe('mixed');
        fireEvent.click(group);
        expect(group.checked).toBe(true);
        fireEvent.click(group);
        expect(screen.getByRole('status').textContent).toBe('[]');
    });
    it('closes the new feedback picker with Escape and keeps the in-form selection', () => {
        render(<Draft initial={['全局']} />);
        fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
        fireEvent.click(screen.getByRole('button', { name: '主站CEX' }));
        fireEvent.keyDown(screen.getByRole('button', { name: '收起所属站点选择' }), { key: 'Escape' });
        expect(screen.queryByPlaceholderText('搜索站点')).toBeNull();
        expect(screen.getByRole('button', { name: '选择所属站点' }).textContent).toContain('主站CEX');
        expect(screen.getByRole('status').textContent).toBe('["主站CEX"]');
    });
    it('summarizes the live selection in the open picker and exposes all names on hover', () => {
        render(<Draft initial={FEEDBACK_BRANCH_SITES} />);
        fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
        const trigger = within(screen.getByRole('button', { name: '收起所属站点选择' }));
        expect(trigger.getByText(FEEDBACK_BRANCH_SITES[0])).toBeTruthy();
        fireEvent.mouseEnter(trigger.getByText('+9'));
        expect(screen.getByRole('tooltip').textContent).toBe(FEEDBACK_BRANCH_SITES.join('、'));
        fireEvent.mouseLeave(trigger.getByText('+9'));
        fireEvent.click(screen.getByRole('checkbox', { name: '日本站' }));
        expect(trigger.getByText('+8')).toBeTruthy();
    });
    it('cannot open when editing is disabled', () => {
        render(<FeedbackSiteFields value={['全局']} disabled onChange={vi.fn()} />);
        fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
        expect(screen.queryByRole('button', { name: '分站' })).toBeNull();
    });
});
