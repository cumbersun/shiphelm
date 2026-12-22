import { describe, expect, it } from 'vitest';
import { useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { ActionSheet } from './ActionSheet';

describe('ActionSheet', () => {
    it('opens, fires onAction, and closes by default', () => {
        const actions: string[] = [];
        render(
            <ActionSheet>
                <ActionSheet.Trigger>
                    <button type="button">更多</button>
                </ActionSheet.Trigger>
                <ActionSheet.Content
                    title="操作"
                    actions={[
                        { key: 'edit', label: '编辑' },
                        { key: 'del', label: '删除' },
                    ]}
                    onAction={(action) => actions.push(String(action.key))}
                />
            </ActionSheet>,
        );

        fireEvent.click(screen.getByText('更多'));
        expect(screen.getByTestId('gate-actionsheet')).toBeTruthy();
        fireEvent.click(screen.getByTestId('gate-actionsheet-action-edit'));
        expect(actions).toEqual(['edit']);
        expect(screen.queryByTestId('gate-actionsheet')).toBeNull();
    });

    it('closeOnAction=false keeps sheet open after action', () => {
        render(
            <ActionSheet defaultOpen>
                <ActionSheet.Content
                    closeOnAction={false}
                    actions={[{ key: 'keep', label: '保持' }]}
                />
            </ActionSheet>,
        );
        fireEvent.click(screen.getByTestId('gate-actionsheet-action-keep'));
        expect(screen.getByTestId('gate-actionsheet')).toBeTruthy();
    });

    it('does not close when action is disabled', () => {
        const actions: string[] = [];
        render(
            <ActionSheet defaultOpen>
                <ActionSheet.Content
                    actions={[{ key: 'nope', label: '禁用', disabled: true }]}
                    onAction={(action) => actions.push(String(action.key))}
                />
            </ActionSheet>,
        );
        fireEvent.click(screen.getByTestId('gate-actionsheet-action-nope'));
        expect(actions).toEqual([]);
        expect(screen.getByTestId('gate-actionsheet')).toBeTruthy();
    });

    it('Close closes the sheet via context', () => {
        render(
            <ActionSheet defaultOpen>
                <ActionSheet.Content actions={[{ key: 'a', label: 'A' }]}>
                    <ActionSheet.Close>
                        <button type="button">关闭</button>
                    </ActionSheet.Close>
                </ActionSheet.Content>
            </ActionSheet>,
        );
        fireEvent.click(screen.getByText('关闭'));
        expect(screen.queryByTestId('gate-actionsheet')).toBeNull();
    });

    it('Content onClose runs when host sheet closes', () => {
        const side: string[] = [];
        render(
            <ActionSheet defaultOpen>
                <ActionSheet.Content
                    onClose={() => side.push('close')}
                    actions={[{ key: 'a', label: 'A' }]}
                />
            </ActionSheet>,
        );
        fireEvent.click(screen.getByTestId('gate-actionsheet-close'));
        expect(side).toEqual(['close']);
        expect(screen.queryByTestId('gate-actionsheet')).toBeNull();
    });

    it('supports controlled mode', () => {
        function Controlled() {
            const [open, setOpen] = useState(false);
            return (
                <ActionSheet open={open} onOpenChange={setOpen}>
                    <ActionSheet.Trigger>
                        <button type="button">开</button>
                    </ActionSheet.Trigger>
                    <ActionSheet.Content actions={[{ key: 'x', label: 'X' }]} />
                </ActionSheet>
            );
        }
        render(<Controlled />);
        fireEvent.click(screen.getByText('开'));
        expect(screen.getByTestId('gate-actionsheet')).toBeTruthy();
    });
});
