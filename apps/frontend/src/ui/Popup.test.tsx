import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Popup } from './Popup';

describe('Popup', () => {
    it('opens from Trigger and closes from Close', () => {
        render(
            <Popup>
                <Popup.Trigger>
                    <button type="button">筛选</button>
                </Popup.Trigger>
                <Popup.Content title="条件">
                    <Popup.Body data-testid="popup-body">表单</Popup.Body>
                    <Popup.Close>
                        <button type="button">完成</button>
                    </Popup.Close>
                </Popup.Content>
            </Popup>,
        );

        expect(screen.queryByTestId('gate-popup')).toBeNull();
        fireEvent.click(screen.getByText('筛选'));
        expect(screen.getByTestId('gate-popup')).toBeTruthy();
        expect(screen.getByTestId('gate-popup-title').textContent).toBe('条件');
        expect(screen.getByTestId('popup-body').textContent).toBe('表单');

        fireEvent.click(screen.getByText('完成'));
        expect(screen.queryByTestId('gate-popup')).toBeNull();
    });

    it('Content onClose side effect when mock close clicked', () => {
        const side: string[] = [];
        render(
            <Popup defaultOpen>
                <Popup.Content onClose={() => side.push('x')}>hi</Popup.Content>
            </Popup>,
        );
        fireEvent.click(screen.getByTestId('gate-popup-close'));
        expect(side).toEqual(['x']);
        expect(screen.queryByTestId('gate-popup')).toBeNull();
    });

    it('disabled root blocks open', () => {
        render(
            <Popup disabled>
                <Popup.Trigger>
                    <button type="button">开</button>
                </Popup.Trigger>
                <Popup.Content>x</Popup.Content>
            </Popup>,
        );
        fireEvent.click(screen.getByText('开'));
        expect(screen.queryByTestId('gate-popup')).toBeNull();
    });
});
