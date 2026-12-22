import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ResourcePoolGroupingControls, ResourcePoolSyncAction } from './ResourcePoolPageControls';

describe('ResourcePoolGroupingControls', () => {
    it('uses the shared toolbar grouping entry and shows the applied grouping count', () => {
        render(<ResourcePoolGroupingControls groupBy={['business', 'role']} onChange={vi.fn()} />);
        expect(screen.getByRole('button', { name: /分组/ }).textContent).toContain('2');
    });
});

describe('ResourcePoolSyncAction', () => {
    it('shows the last sync time and changes the sync label while syncing', () => {
        const onSync = vi.fn();
        const { rerender } = render(<ResourcePoolSyncAction lastSyncAt="2026-10-10T04:05:00.000Z" syncing={false} onSync={onSync} />);
        expect(screen.getByText(/上次同步：2026-10-10 12:05/)).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: /同步通讯录/ }));
        expect(onSync).toHaveBeenCalledTimes(1);

        rerender(<ResourcePoolSyncAction lastSyncAt="2026-10-10T04:05:00.000Z" syncing onSync={onSync} />);
        expect(screen.getByRole('button', { name: /同步中…/ })).toBeTruthy();
    });
});
