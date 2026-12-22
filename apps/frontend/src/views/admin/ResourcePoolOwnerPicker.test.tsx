import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import type { ChangeEventHandler } from 'react';
import { ResourcePoolOwnerPicker } from './ResourcePoolOwnerPicker';

vi.mock('@gate/gate-ui', async () => {
    return {
        Switch: ({ checked, disabled, onChange, 'aria-label': ariaLabel }: { checked?: boolean; disabled?: boolean; onChange?: ChangeEventHandler<HTMLInputElement>; 'aria-label'?: string }) => (
            <input type="checkbox" role="switch" aria-label={ariaLabel} checked={checked} disabled={disabled} onChange={onChange} />
        ),
    };
});

const lines = [
    { id: 'trading', name: '交易引擎', isOwner: true },
    { id: 'cex', name: 'CEX', parentId: 'trading', isOwner: true },
];

it('shows yes for an owner of all assigned business lines and saves false', async () => {
    const onChange = vi.fn().mockResolvedValue(true);
    render(<ResourcePoolOwnerPicker ariaLabel="Ada Owner" businesses={lines} isOwner={true} onChange={onChange} />);
    expect(screen.getByText('是')).toBeTruthy();
    fireEvent.click(screen.getByRole('switch', { name: 'Ada Owner' }));
    await waitFor(() => expect(onChange).toHaveBeenCalledWith(false));
});

it('shows yes when only one assigned business line is owned', async () => {
    const onChange = vi.fn().mockResolvedValue(true);
    render(<ResourcePoolOwnerPicker ariaLabel="Ada Owner" businesses={[{ ...lines[0], isOwner: true }, { ...lines[1], isOwner: false }]} isOwner={true} onChange={onChange} />);
    expect(screen.getByText('是')).toBeTruthy();
    expect(screen.getByRole('switch', { name: 'Ada Owner' })).toHaveProperty('checked', true);
    fireEvent.click(screen.getByRole('switch', { name: 'Ada Owner' }));
    await waitFor(() => expect(onChange).toHaveBeenCalledWith(false));
});

it('stays disabled until a business line is selected', () => {
    render(<ResourcePoolOwnerPicker ariaLabel="Ada Owner" businesses={[]} isOwner={false} onChange={vi.fn()} />);
    expect(screen.getByRole('button', { name: '请先选择业务线' })).toHaveProperty('disabled', true);
    expect(screen.queryByRole('switch')).toBeNull();
});

it('shows yes for an ancestor owner even when directly assigned lines are not owned', () => {
    render(<ResourcePoolOwnerPicker ariaLabel="Ada Owner" businesses={[{ ...lines[1], isOwner: false }]} isOwner={true} onChange={vi.fn()} />);
    expect(screen.getByText('是')).toBeTruthy();
    expect(screen.getByRole('switch', { name: 'Ada Owner' })).toHaveProperty('checked', true);
});

it('shows no when there is no owner binding and saves true', async () => {
    const onChange = vi.fn().mockResolvedValue(true);
    render(<ResourcePoolOwnerPicker ariaLabel="Ada Owner" businesses={lines.map((line) => ({ ...line, isOwner: false }))} isOwner={false} onChange={onChange} />);
    expect(screen.getByText('否')).toBeTruthy();
    expect(screen.getByRole('switch', { name: 'Ada Owner' })).toHaveProperty('checked', false);
    fireEvent.click(screen.getByRole('switch', { name: 'Ada Owner' }));
    await waitFor(() => expect(onChange).toHaveBeenCalledWith(true));
});
