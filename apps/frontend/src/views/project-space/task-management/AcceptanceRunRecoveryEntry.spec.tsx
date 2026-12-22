import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, expect, test, vi } from 'vitest';
import { getAcceptanceManagementCapabilities, getRecoverableAcceptanceRuns, resumeAcceptanceRun } from '@/api/productAcceptanceReviewApi';
import { AcceptanceTestBenchEntry } from './AcceptanceTestBenchEntry';

vi.mock('@/api/productAcceptanceReviewApi', () => ({
    getAcceptanceManagementCapabilities: vi.fn(),
    getRecoverableAcceptanceRuns: vi.fn(),
    resumeAcceptanceRun: vi.fn(),
}));
vi.mock('./AcceptanceTestBench', () => ({AcceptanceTestBench: () => <div />}));

const run = {
    id: '11111111-1111-4111-8111-111111111111',
    scheduledAt: '2026-11-06T09:00:00Z',
    state: 'generating' as const,
};

function mount() {
    const client = new QueryClient();
    return render(<QueryClientProvider client={client}><AcceptanceTestBenchEntry userId="user" /></QueryClientProvider>);
}

beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(getAcceptanceManagementCapabilities).mockResolvedValue({canManage: true, canRecoverRuns: true, canTest: true});
    vi.mocked(getRecoverableAcceptanceRuns).mockResolvedValue({items: [run]});
});

test('测试台开启时系统管理员可确认并恢复原批次', async () => {
    vi.mocked(resumeAcceptanceRun).mockResolvedValue({runId: run.id, state: 'completed_with_errors', created: 1, failed: 1});
    mount();
    const entry = await screen.findByRole('button', {name: '正式批次恢复'});
    expect(screen.getByRole('button', {name: '验收测试台'})).toBeTruthy();
    expect(getRecoverableAcceptanceRuns).not.toHaveBeenCalled();
    fireEvent.click(entry);
    fireEvent.click(await screen.findByRole('button', {name: '恢复批次'}));
    expect(resumeAcceptanceRun).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', {name: '确认恢复'}));
    expect(await screen.findByText(/本次新建 1 个任务，失败 1 个/)).toBeTruthy();
    expect(resumeAcceptanceRun).toHaveBeenCalledTimes(1);
    expect(vi.mocked(resumeAcceptanceRun).mock.calls[0][0]).toBe(run.id);
    await waitFor(() => expect(getRecoverableAcceptanceRuns).toHaveBeenCalledTimes(2));
});

test.each([
    ['测试台关闭', false],
    ['测试台开启但只有需求管理权限', true],
])('%s时不展示正式恢复入口', async (_, canTest) => {
    vi.mocked(getAcceptanceManagementCapabilities).mockResolvedValue({canManage: true, canTest});
    await act(async () => { mount(); });
    expect(getAcceptanceManagementCapabilities).toHaveBeenCalled();
    expect(screen.queryByRole('button', {name: '正式批次恢复'})).toBeNull();
    expect(getRecoverableAcceptanceRuns).not.toHaveBeenCalled();
});

test('已有处理者时提示等待并允许刷新状态', async () => {
    vi.mocked(resumeAcceptanceRun).mockRejectedValue({status: 409});
    mount();
    fireEvent.click(await screen.findByRole('button', {name: '正式批次恢复'}));
    fireEvent.click(await screen.findByRole('button', {name: '恢复批次'}));
    fireEvent.click(screen.getByRole('button', {name: '确认恢复'}));
    expect((await screen.findByRole('alert')).textContent).toContain('批次正在处理中');
    fireEvent.click(screen.getByRole('button', {name: '刷新'}));
    await waitFor(() => expect(getRecoverableAcceptanceRuns).toHaveBeenCalledTimes(2));
});
