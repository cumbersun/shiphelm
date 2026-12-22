import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { AvatarStack } from './AvatarStack';

describe('AvatarStack', () => {
    it('shows overflow count and expands all members on click', async () => {
        const user = userEvent.setup();
        render(
            <AvatarStack
                items={[
                    { id: '1', name: 'Abee-QC-RDJ' },
                    { id: '2', name: 'Snow-BE-WEB3' },
                    { id: '3', name: 'Sally_Z-GROWTH-QC-RDJ' },
                ]}
            />,
        );

        expect(screen.getByText('+2')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: '查看成员列表' }));

        expect(screen.getAllByText('Abee-QC-RDJ')).toHaveLength(2);
        expect(screen.getByText('Snow-BE-WEB3')).toBeTruthy();
        expect(screen.getByText('Sally_Z-GROWTH-QC-RDJ')).toBeTruthy();
        const popupItem = screen.getByText('Snow-BE-WEB3').closest('[data-avatar-stack-popup-item]');
        expect(popupItem?.className).toContain('border-[color:var(--color-line-border-subtle,var(--app-border))]');
    });

    it('renders empty text when no members are provided', () => {
        render(<AvatarStack items={[]} emptyText="暂无成员" />);
        expect(screen.getByText('暂无成员')).toBeTruthy();
    });

    it('uses overlapping Gate avatars and keeps remaining members in the overflow count', () => {
        render(
            <AvatarStack
                items={[
                    { id: '1', name: 'Abee-QC-RDJ' },
                    { id: '2', name: 'Snow-BE-WEB3' },
                    { id: '3', name: 'Sally_Z-GROWTH-QC-RDJ' },
                    { id: '4', name: 'Mikin-UI' },
                ]}
                maxVisible={3}
                size={20}
                overlap
            />,
        );

        expect(document.querySelector('[data-avatar-stack-overlap]')?.children).toHaveLength(3);
        expect(screen.getByText('+1')).toBeTruthy();
        expect(screen.getByTitle('Abee-QC-RDJ、Snow-BE-WEB3、Sally_Z-GROWTH-QC-RDJ、Mikin-UI')).toBeTruthy();
    });

    it('can expand multiple visible members without an overflow count', async () => {
        const user = userEvent.setup();
        render(
            <AvatarStack
                items={[
                    { id: '1', name: 'Sally_Z-GROWTH-QC-RDJ' },
                    { id: '2', name: 'Sara-GateCodrive/GateAI-PMO' },
                ]}
                maxVisible={3}
                overlap
                expandOnMultiple
                triggerName="Sara-GateCodrive/GateAI-PMO"
                ariaLabel="查看节点负责人"
            />,
        );

        expect(screen.queryByText('+1')).toBeNull();
        expect(screen.getByTitle('Sally_Z-GROWTH-QC-RDJ、Sara-GateCodrive/GateAI-PMO').textContent).toBe('Sara-GateCodrive/GateAI-PMO');

        await user.click(screen.getByRole('button', { name: '查看节点负责人' }));

        const memberList = screen.getByRole('list', { name: '查看节点负责人' });
        expect(within(memberList).getByText('Sally_Z-GROWTH-QC-RDJ')).toBeTruthy();
        expect(within(memberList).getByText('Sara-GateCodrive/GateAI-PMO')).toBeTruthy();
    });

    it('keeps long trigger names inside the cell without opening the parent row', async () => {
        const user = userEvent.setup();
        const onRowClick = vi.fn();
        render(
            <div onClick={onRowClick}>
                <AvatarStack
                    items={[
                        { id: '1', name: 'Totoro-GateAI/Codriver-WBE(龙猫)' },
                        { id: '2', name: 'Sally_Z-GROWTH-QC-RDJ' },
                        { id: '3', name: 'Rica-GROWTH-QC-RDJ (瑞卡)' },
                    ]}
                    triggerNameMaxWidth={0}
                />
            </div>,
        );

        const triggerName = screen.getByTitle('Totoro-GateAI/Codriver-WBE(龙猫)');
        expect(triggerName.className).toContain('truncate');
        expect(triggerName.style.maxWidth).toBe('');
        expect(screen.getByRole('button', { name: '查看成员列表' }).className).toContain('max-w-full');
        expect(screen.getByRole('button', { name: '查看成员列表' }).className).toContain('overflow-hidden');

        await user.click(screen.getByRole('button', { name: '查看成员列表' }));

        expect(onRowClick).not.toHaveBeenCalled();
        expect(screen.getByRole('list', { name: '查看成员列表' })).toBeTruthy();
        expect(screen.getByText('Sally_Z-GROWTH-QC-RDJ')).toBeTruthy();
        expect(screen.getByText('Rica-GROWTH-QC-RDJ (瑞卡)')).toBeTruthy();

        await user.click(screen.getByText('Sally_Z-GROWTH-QC-RDJ'));
        expect(onRowClick).not.toHaveBeenCalled();
    });
});


it('Escape dismisses the owner layer and keeps focus without escaping to the parent', async () => {
    const user = userEvent.setup();
    const parentKey = vi.fn();
    render(<div onKeyDown={parentKey}><AvatarStack items={[{ id: 'a', name: 'A' }, { id: 'b', name: 'B' }]} /></div>);
    await user.tab(); await user.keyboard('{Enter}');
    parentKey.mockClear();
    const trigger = screen.getByRole('button', { name: '查看成员列表' });
    await user.keyboard('{Escape}');
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(trigger);
    expect(parentKey).not.toHaveBeenCalled();
});
