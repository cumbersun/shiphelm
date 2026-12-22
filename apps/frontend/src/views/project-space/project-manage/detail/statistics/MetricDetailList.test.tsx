import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import { MetricDetailList } from './MetricDetailList';
import type { DetailRow } from './metricData';

vi.mock('@/views/requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({
    RequirementDetailPreviewDrawer: ({ requirementId, initialWorkItemId }: { requirementId: string; initialWorkItemId?: string }) =>
        <div role="dialog">{requirementId}/{initialWorkItemId}</div>,
}));
vi.mock('@/views/project-space/bugs/BugDetailPreviewDrawer', () => ({
    BugDetailPreviewDrawer: ({ bugId }: { bugId: string }) => <div role="dialog">{bugId}</div>,
}));

function renderList(row: DetailRow) {
    const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
    client.setQueryData(['bug-enums'], { severity: [{ key: 'minor', cnValue: '次要 P3', enValue: 'Minor P3' }] });
    return render(<QueryClientProvider client={client}><MetricDetailList rows={[row]} space="s" /></QueryClientProvider>);
}

it.each([
    ['requirement', 'r/', '优先级'], ['task', 'parent/r', '截止日期'], ['bug', 'r', '严重度'],
] as const)('opens the %s business detail from a list title', (type, target, field) => {
    const row: DetailRow = { type, id: 'r', requirement: 'parent', title: '示例标题', code: '001', href: '/record/r',
        state: '进行中', status: 'in_progress', members: [{ userId: 'u', label: '张三' }] };
    renderList(row);
    expect(screen.getByRole('columnheader', { name: field })).toBeTruthy();
    if (type === 'task') expect(screen.getByRole('cell', { name: '进行中' })).toBeTruthy();
    if (type !== 'requirement') expect(screen.getByText('张三')).toBeTruthy();
    fireEvent.click(screen.getByRole('link', { name: '示例标题' }));
    expect(screen.getByRole('dialog').textContent).toBe(target);
});

it('shows the configured Bug severity label instead of the stored enum key', () => {
    renderList({ id: 'bug', code: 'BUG-1', title: '缺陷', state: '已关闭', type: 'bug', status: 'closed', severity: 'minor' });
    expect(screen.getByRole('cell', { name: '次要 P3' })).toBeTruthy();
    expect(screen.queryByRole('cell', { name: 'minor' })).toBeNull();
});
