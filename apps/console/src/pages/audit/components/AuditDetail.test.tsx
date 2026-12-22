import { expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { AuditChanges } from './AuditDetail';
it('marks only changed fields and preserves unknown module names and zero versions', async () => {
    render(<AuditChanges before={{ role: 'member', status: 'active', moduleKeys: ['help'], version: 0 }} after={{ role: 'member', status: 'active', moduleKeys: ['help', 'future-module'], version: 1 }} />);
    expect(screen.getAllByText('已变更')).toHaveLength(1);
    expect(screen.getByText('future-module')).toBeTruthy();
    expect(screen.getAllByText('帮助中心')).toHaveLength(2);
    await userEvent.click(screen.getByRole('button', { name: '记录版本' }));
    expect(screen.getByText('变更前：0；变更后：1')).toBeTruthy();
});
