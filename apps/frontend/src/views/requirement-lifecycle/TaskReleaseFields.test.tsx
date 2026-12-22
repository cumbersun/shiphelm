import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import dayjs from 'dayjs';
import { TaskReleaseFields, isReleaseTaskNode } from './TaskReleaseFields';
const mocks = vi.hoisted(() => ({ patch: vi.fn(), error: vi.fn() }));
vi.mock('@/api/workItemsApi', () => ({ usePatchWorkItemMutation: () => ({ mutateAsync: mocks.patch, isPending: false }) }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: mocks.error }));
vi.mock('@gate/gate-ui', () => ({ Select: (p: any) => <select aria-label={p['aria-label']} value={p.value ?? ''} disabled={p.disabled} onChange={e => p.onChange(e.target.value || null)}><option value="">发布端</option>{p.data.map((d: any) => <option key={d.value} value={d.value}>{d.label}</option>)}</select> }));
vi.mock('antd', () => ({ DatePicker: (p: any) => <input aria-label="截止时间" value={p.value ? dayjs(p.value).format('YYYY-MM-DD') : ''} disabled={p.disabled} onChange={e => p.onChange(e.target.value ? dayjs(e.target.value) : null)} /> }));
afterEach(cleanup);
beforeEach(() => { mocks.patch.mockReset().mockResolvedValue({}); mocks.error.mockReset(); });
const item = { id: 'work-1', nodeTitle: '需求发布', workItemType: 'requirement', releaseTag: 'SERVER', plannedStartAt: '2026-09-20', plannedEndAt: '2026-09-22' } as any;
test('兼容两个发布节点名称，不把普通任务或审查识别为发布', () => {
    expect(isReleaseTaskNode('需求发布')).toBe(true);
    expect(isReleaseTaskNode(' 生产发布 ')).toBe(true);
    expect(isReleaseTaskNode('需求开发')).toBe(false);
});
test('回显发布端，选择后立即按实际接口字段保存', async () => {
    render(<TaskReleaseFields item={item} />);
    expect((screen.getByRole('combobox') as HTMLSelectElement).value).toBe('SERVER');
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'APP' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { release_tag: 'APP' } }));
});
test('发布任务只选一次日期，同一次请求覆盖旧开始日期并保存同日排期，清空时同时清空', async () => {
    render(<TaskReleaseFields item={{ ...item, plannedStartAt: '2026-09-23', plannedEndAt: '2026-10-08' }} />);
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-10-13' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledExactlyOnceWith({ id: 'work-1', patch: { planned_start_at: '2026-10-13T00:00:00+08:00', planned_end_at: '2026-10-13T23:59:59+08:00' } }));
    expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('2026-10-13');
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenLastCalledWith({ id: 'work-1', patch: { planned_start_at: null, planned_end_at: null } }));
    expect(mocks.patch).toHaveBeenCalledTimes(2);
    expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('');
});
test('发布日期早于隐藏的旧开始日期仍提交并回显', async () => {
    render(<TaskReleaseFields item={{ ...item, plannedStartAt: '2026-10-19', plannedEndAt: null }} />);
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-10-12' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { planned_start_at: '2026-10-12T00:00:00+08:00', planned_end_at: '2026-10-12T23:59:59+08:00' } }));
    await waitFor(() => expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('2026-10-12'));
    expect(mocks.error).not.toHaveBeenCalled();
});
test.each(['review', 'default'] as const)('%s 单日期输入不在前端与旧开始日期比较', async mode => {
    render(<TaskReleaseFields item={item} mode={mode} />);
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-09-19' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { planned_end_at: '2026-09-19T23:59:59+08:00' } }));
    expect(mocks.error).not.toHaveBeenCalled();
});
test('保存失败保留原值并提示，允许重试', async () => {
    mocks.patch.mockRejectedValueOnce(new Error('保存失败'));
    render(<TaskReleaseFields item={item} />);
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'FE' } });
    await waitFor(() => expect(mocks.error).toHaveBeenCalled());
    expect((screen.getByRole('combobox') as HTMLSelectElement).value).toBe('SERVER');
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'FE' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledTimes(2));
});
test('发布日期保存失败保留原日期，重试仍同时提交开始和结束日期', async () => {
    mocks.patch.mockRejectedValueOnce(new Error('保存失败'));
    render(<TaskReleaseFields item={item} />);
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-10-13' } });
    await waitFor(() => expect(mocks.error).toHaveBeenCalled());
    expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('2026-09-22');
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-10-13' } });
    await waitFor(() => expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('2026-10-13'));
    expect(mocks.patch).toHaveBeenCalledTimes(2);
    expect(mocks.patch).toHaveBeenLastCalledWith({ id: 'work-1', patch: { planned_start_at: '2026-10-13T00:00:00+08:00', planned_end_at: '2026-10-13T23:59:59+08:00' } });
});
test('只读任务禁用两项编辑', () => {
    render(<TaskReleaseFields item={item} readOnly />);
    expect((screen.getByRole('combobox') as HTMLSelectElement).disabled).toBe(true);
    expect((screen.getByLabelText('截止时间') as HTMLInputElement).disabled).toBe(true);
});

test('Work Item 显式类型优先于节点名，历史数据仍兼容发布节点', async () => {
    const { getWorkItemInteractionType } = await import('./workItemInteractionType');
    expect(getWorkItemInteractionType({ taskKind: 'operation', taskSubType: 'release', nodeTitle: '其他节点' })).toBe('release');
    expect(getWorkItemInteractionType({ taskKind: 'operation', taskSubType: 'review', nodeTitle: '需求发布' })).toBe('review');
    expect(getWorkItemInteractionType({ taskKind: 'delivery', nodeTitle: '需求发布' })).toBe('delivery');
    expect(getWorkItemInteractionType({ taskKind: 'operation', taskSubType: 'default', nodeTitle: '需求发布' })).toBe('default');
    expect(getWorkItemInteractionType({ taskKind: 'operation', taskSubType: null, nodeTitle: '开发' })).toBe('delivery');
    expect(getWorkItemInteractionType({ nodeTitle: '需求发布' })).toBe('release');
});

test('评审任务显示结果和截止时间，选择不通过写入 review_result', async () => {
    render(<TaskReleaseFields item={{ ...item, reviewResult: 'passed' }} mode="review" />);
    expect(screen.queryByLabelText('发布端')).toBeNull();
    expect((screen.getByLabelText('评审结果') as HTMLSelectElement).value).toBe('passed');
    fireEvent.change(screen.getByLabelText('评审结果'), { target: { value: 'failed' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { review_result: 'failed' } }));
    expect(screen.getByLabelText('截止时间')).toBeTruthy();
});

test('评审结果保存失败保留原值，重试通过并回显', async () => {
    mocks.patch.mockRejectedValueOnce(new Error('保存失败'));
    render(<TaskReleaseFields item={{ ...item, reviewResult: 'failed' }} mode="review" />);
    fireEvent.change(screen.getByLabelText('评审结果'), { target: { value: 'passed' } });
    await waitFor(() => expect(mocks.error).toHaveBeenCalled());
    expect((screen.getByLabelText('评审结果') as HTMLSelectElement).value).toBe('failed');
    fireEvent.change(screen.getByLabelText('评审结果'), { target: { value: 'passed' } });
    await waitFor(() => expect((screen.getByLabelText('评审结果') as HTMLSelectElement).value).toBe('passed'));
});

test('只读评审任务不能修改结果或截止时间', () => {
    render(<TaskReleaseFields item={{ ...item, reviewResult: null }} mode="review" readOnly />);
    expect((screen.getByLabelText('评审结果') as HTMLSelectElement).disabled).toBe(true);
    expect((screen.getByLabelText('截止时间') as HTMLInputElement).disabled).toBe(true);
});

 test('default 操作任务仅展示截止时间并保存', async () => {
    render(<TaskReleaseFields item={item} mode="default" />);
    expect(screen.queryByLabelText('发布端')).toBeNull();
    expect(screen.queryByLabelText('评审结果')).toBeNull();
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-09-25' } });
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { planned_end_at: '2026-09-25T23:59:59+08:00' } }));
});

test.each(['release', 'review', 'default'] as const)('%s 保存后的东八区日末仍回显原选择日期', mode => {
    render(<TaskReleaseFields item={{ ...item, plannedStartAt: '2026-10-12T16:00:00Z', plannedEndAt: '2026-10-13T15:59:59Z' }} mode={mode} />);
    expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('2026-10-13');
    expect(mocks.patch).not.toHaveBeenCalled();
});
