import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { PreviewModal } from './PreviewModal';

vi.mock('framer-motion', () => ({ useReducedMotion: () => false }));

it('Escape is consumed by the global preview even when an outer drawer reclaimed focus', () => {
    const outerEscape = vi.fn();
    const { unmount } = render(<div onKeyDown={outerEscape}>
        <button>Outer drawer action</button>
        <PreviewModal open onOpenChange={vi.fn()} title="Document">Content</PreviewModal>
    </div>);
    const outer = screen.getByRole('button', { name: 'Outer drawer action' });
    outer.focus();
    fireEvent.keyDown(outer, { key: 'Escape' });
    expect(outerEscape).not.toHaveBeenCalled();
    unmount();
    const event = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
    document.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(false);
});
