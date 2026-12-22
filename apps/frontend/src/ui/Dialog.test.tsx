import { describe, expect, it } from 'vitest';
import { useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { Dialog } from './Dialog';

describe('Dialog', () => {
    it('opens from Trigger and closes from Close', () => {
        render(
            <Dialog>
                <Dialog.Trigger>
                    <button type="button">打开</button>
                </Dialog.Trigger>
                <Dialog.Content title="确认">
                    <p>内容</p>
                    <Dialog.Close>
                        <button type="button">取消</button>
                    </Dialog.Close>
                </Dialog.Content>
            </Dialog>,
        );

        expect(screen.queryByTestId('gate-modal')).toBeNull();
        fireEvent.click(screen.getByText('打开'));
        expect(screen.getByTestId('gate-modal')).toBeTruthy();
        expect(screen.getByTestId('gate-modal-title').textContent).toBe('确认');
        expect(screen.getByText('内容').textContent).toBe('内容');

        fireEvent.click(screen.getByText('取消'));
        expect(screen.queryByTestId('gate-modal')).toBeNull();
    });

    it('controlled mode wires open state and Content onClose side effect', () => {
        const opens: boolean[] = [];
        const sideEffects: string[] = [];

        function Controlled() {
            const [open, setOpen] = useState(false);
            return (
                <Dialog
                    open={open}
                    onOpenChange={(next) => {
                        opens.push(next);
                        setOpen(next);
                    }}
                >
                    <Dialog.Trigger>
                        <button type="button">开</button>
                    </Dialog.Trigger>
                    <Dialog.Content
                        onClose={() => {
                            sideEffects.push('content-close');
                        }}
                    >
                        body
                    </Dialog.Content>
                </Dialog>
            );
        }

        render(<Controlled />);
        fireEvent.click(screen.getByText('开'));
        expect(screen.getByTestId('gate-modal')).toBeTruthy();
        expect(opens).toEqual([true]);

        fireEvent.click(screen.getByTestId('gate-modal-close'));
        expect(screen.queryByTestId('gate-modal')).toBeNull();
        expect(opens).toContain(false);
        expect(sideEffects).toEqual(['content-close']);
    });

    it('root disabled blocks open', () => {
        render(
            <Dialog disabled>
                <Dialog.Trigger>
                    <button type="button">打开</button>
                </Dialog.Trigger>
                <Dialog.Content>x</Dialog.Content>
            </Dialog>,
        );
        fireEvent.click(screen.getByText('打开'));
        expect(screen.queryByTestId('gate-modal')).toBeNull();
    });

    it('Dialog.Body renders children', () => {
        render(
            <Dialog defaultOpen>
                <Dialog.Content>
                    <Dialog.Body data-testid="body">正文</Dialog.Body>
                </Dialog.Content>
            </Dialog>,
        );
        expect(screen.getByTestId('body').textContent).toBe('正文');
    });
});
