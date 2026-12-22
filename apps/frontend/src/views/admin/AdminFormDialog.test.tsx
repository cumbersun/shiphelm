import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render } from '@testing-library/react';
import { AdminFormDialog } from './AdminFormDialog';

vi.mock('@/ui', async () => ({ ...await import('@/ui/Dialog') }));

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

function renderDialog({ listboxOpen = false, submitting = false } = {}) {
    const onClose = vi.fn();
    const view = render(
        <AdminFormDialog open title="新增业务线" width={720} submitText="确认" submitting={submitting} onClose={onClose} onSubmit={vi.fn()}>
            <input aria-label="业务线名称" />
            <div role="listbox" data-open={listboxOpen ? 'true' : 'false'} />
        </AdminFormDialog>,
    );
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        const height = this.getAttribute('role') === 'listbox' && this.dataset.open === 'true' ? 120 : 0;
        return { x: 0, y: 0, top: 0, left: 0, right: 0, bottom: height, width: 0, height, toJSON: () => ({}) } as DOMRect;
    });
    return { ...view, onClose };
}

describe('AdminFormDialog Escape', () => {
    it('closes the dialog when no dropdown is open', () => {
        const { getByLabelText, onClose } = renderDialog();
        fireEvent.keyDown(getByLabelText('业务线名称'), { key: 'Escape' });
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    it('leaves the dialog open while a dropdown is expanded so only the dropdown closes', () => {
        const { getByLabelText, onClose } = renderDialog({ listboxOpen: true });
        fireEvent.keyDown(getByLabelText('业务线名称'), { key: 'Escape' });
        expect(onClose).not.toHaveBeenCalled();
    });

    it('ignores Escape while submitting', () => {
        const { getByLabelText, onClose } = renderDialog({ submitting: true });
        fireEvent.keyDown(getByLabelText('业务线名称'), { key: 'Escape' });
        expect(onClose).not.toHaveBeenCalled();
    });
});
