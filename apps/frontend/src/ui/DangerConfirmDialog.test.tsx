import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { DangerConfirmDialog } from './DangerConfirmDialog';

describe('DangerConfirmDialog', () => {
    it('preserves confirmation and loading protection with the compact layout', () => {
        const changed: boolean[] = [];
        let confirmed = 0;
        const { rerender } = render(<DangerConfirmDialog compact open title="删除视图" description="删除后不可恢复"
            onOpenChange={(open) => changed.push(open)} onConfirm={() => { confirmed += 1; }} />);
        fireEvent.click(screen.getByText('删除'));
        expect(confirmed).toBe(1);
        rerender(<DangerConfirmDialog compact open loading title="删除视图" description="删除后不可恢复"
            onOpenChange={(open) => changed.push(open)} onConfirm={() => { confirmed += 1; }} />);
        fireEvent.click(screen.getByText('取消'));
        fireEvent.click(screen.getByTestId('gate-modal-close'));
        expect(changed).toEqual([]);
    });

    it('renders copy and calls confirm', () => {
        let confirmed = 0;
        render(
            <DangerConfirmDialog
                open
                onOpenChange={() => undefined}
                title="删除空间"
                description="确认删除测试空间？"
                onConfirm={() => {
                    confirmed += 1;
                }}
            />,
        );

        expect(screen.getByTestId('gate-modal-title').textContent).toBe('删除空间');
        expect(screen.getByTestId('gate-modal').getAttribute('data-command-palette-blocking')).toBe('true');
        expect(screen.getByText('确认删除测试空间？')).toBeTruthy();
        fireEvent.click(screen.getByText('删除'));
        expect(confirmed).toBe(1);
    });

    it('closes from cancel unless loading', () => {
        const opens: boolean[] = [];
        const { rerender } = render(
            <DangerConfirmDialog
                open
                onOpenChange={(open) => opens.push(open)}
                title="删除空间"
                description="确认删除测试空间？"
                onConfirm={() => undefined}
            />,
        );

        fireEvent.click(screen.getByText('取消'));
        expect(opens).toEqual([false]);

        rerender(
            <DangerConfirmDialog
                open
                loading
                onOpenChange={(open) => opens.push(open)}
                title="删除空间"
                description="确认删除测试空间？"
                onConfirm={() => undefined}
            />,
        );

        fireEvent.click(screen.getByText('取消'));
        expect(opens).toEqual([false]);
    });
});
