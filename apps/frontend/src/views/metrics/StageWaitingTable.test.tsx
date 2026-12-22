import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { StageWaitingTable } from './StageWaitingTable';

const stage = {
    nodeCode: 'development', title: '需求开发', count: 2,
    avgSeconds: 864000, avgWaitingSeconds: 604800, avgExecutionSeconds: 259200,
};

it('shows execution alongside cycle, waiting and waiting share and preserves drilldown', () => {
    const onSelect = vi.fn();
    render(<StageWaitingTable stages={[stage]} formula="统计口径" onSelect={onSelect} />);
    expect(screen.queryByRole('tab')).toBeNull();
    const table = screen.getByRole('table', { name: '各阶段周期与等待' });
    expect(within(table).getAllByRole('columnheader').map(cell => cell.textContent)).toEqual(['阶段', '平均周期', '等待时长', '执行时长', '等待占比', '']);
    expect(within(table).getAllByRole('cell').slice(1, 5).map(cell => cell.textContent)).toEqual(['10.00', '7.00', '3.00', '70%']);
    expect(within(table).getByRole('img', { name: /需求开发平均周期/ }).getAttribute('aria-label')).toContain('等待 7.00 天，执行 3.00 天');
    fireEvent.click(within(table).getByRole('button', { name: '需求开发' }));
    expect(onSelect).toHaveBeenCalledWith(expect.objectContaining(stage));

    expect(screen.getByRole('table', { name: '各阶段周期与等待' }).textContent).toContain('70%');
});

it('updates totals with new data and shows missing values without inventing a breakdown', () => {
    const { rerender } = render(<StageWaitingTable stages={[stage]} formula="" onSelect={vi.fn()} />);
    rerender(<StageWaitingTable stages={[
        { ...stage, avgSeconds: 432000, avgWaitingSeconds: 86400, avgExecutionSeconds: 345600 },
        { ...stage, nodeCode: 'missing', title: '无分解阶段', avgWaitingSeconds: undefined },
        { ...stage, nodeCode: 'empty', title: '无样本阶段', count: 0 },
    ]} formula="" onSelect={vi.fn()} />);
    const rows = within(screen.getByRole('table', { name: '各阶段周期与等待' })).getAllByRole('row').slice(1);
    expect(within(rows[0]).getAllByRole('cell').slice(1, 5).map(cell => cell.textContent)).toEqual(['5.00', '1.00', '4.00', '20%']);
    expect(within(rows[1]).getAllByRole('cell').slice(1, 5).map(cell => cell.textContent)).toEqual(['10.00', '—', '—', '—']);
    expect(within(rows[1]).queryByRole('img')).toBeNull();
    expect(within(rows[2]).getAllByRole('cell').slice(1, 5).map(cell => cell.textContent)).toEqual(['—', '—', '—', '—']);
    expect((within(rows[2]).getByRole('button') as HTMLButtonElement).disabled).toBe(true);
});

it('preserves the shared empty state', () => {
    render(<StageWaitingTable stages={[]} formula="" onSelect={vi.fn()} />);
    expect(screen.getByText('暂无数据')).toBeTruthy();
    expect(screen.queryByRole('table')).toBeNull();
});


it('explains the product cohort, zero-duration missing stages and additive totals', () => {
    render(<StageWaitingTable stages={[stage]} formula="阶段周期按统一交付区间切分" onSelect={vi.fn()} />);
    expect(screen.getByText(/仅统计产品需求。阶段周期按同一批产品需求切分端到端交付区间/)).toBeTruthy();
    expect(screen.getByText(/阶段平均周期合计应与产品需求平均交付周期基本一致/)).toBeTruthy();
    expect(screen.getByText(/各阶段使用同一批有效交付需求；缺少阶段节点时该阶段按 0 天计入/)).toBeTruthy();
    expect(screen.getByText('阶段周期按统一交付区间切分')).toBeTruthy();
});
