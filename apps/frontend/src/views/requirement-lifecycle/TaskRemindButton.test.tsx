import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { TaskRemindButton } from './TaskRemindButton';

describe('TaskRemindButton', () => {
    it('shakes the bell after a successful urge', async () => {
        const onUrge = vi.fn().mockResolvedValue(undefined);
        const view = render(<TaskRemindButton onUrge={onUrge} />);
        fireEvent.click(screen.getByRole('button', { name: '催一下' }));
        expect(onUrge).toHaveBeenCalledOnce();
        await waitFor(() => expect(view.container.querySelector('.task-remind-btn')?.className).toContain('is-shaking'));
        expect(screen.getByRole('button', { name: '催一下' }).hasAttribute('disabled')).toBe(false);
    });

    it('uses the ringing bell', () => {
        const view = render(<TaskRemindButton reminded onUrge={vi.fn()} />);
        const button = screen.getByRole('button', { name: '已催办，再催一下' });
        expect(button.className).toContain('requirement-task-remind');
        expect(view.container.querySelector('.tabler-icon-bell-ringing')).toBeTruthy();
        expect(view.container.querySelector('.tabler-icon-bell-filled')).toBeNull();
    });

    it('keeps the reminded style for urged tasks', () => {
        const { rerender } = render(<TaskRemindButton onUrge={vi.fn()} />);
        expect(screen.getByRole('button', { name: '催一下' }).className).not.toContain('is-reminded');
        rerender(<TaskRemindButton reminded onUrge={vi.fn()} />);
        expect(screen.getByRole('button', { name: '已催办，再催一下' }).className).toContain('is-reminded');
    });

    it('ignores a second click until the first urge settles', () => {
        const onUrge = vi.fn(() => new Promise<void>(() => undefined));
        render(<TaskRemindButton onUrge={onUrge} />);
        const button = screen.getByRole('button', { name: '催一下' });
        fireEvent.click(button);
        fireEvent.click(button);
        expect(onUrge).toHaveBeenCalledOnce();
        expect(button.hasAttribute('disabled')).toBe(false);
    });
});
