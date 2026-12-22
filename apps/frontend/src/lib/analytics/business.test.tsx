import { createElement, type PropsWithChildren } from 'react';
import { act, renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
vi.mock('@/utils/request', () => ({ request: { post: vi.fn(), patch: vi.fn() } }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
vi.mock('./index', async () => {
    const eventGroups = await import('./events');
    const { analyticsErrorCode } = await import('./client');
    return { ...eventGroups, analyticsErrorCode, analytics: { track: vi.fn() } };
});
import { request } from '@/utils/request';
import { useCreateRequirementMutation, type CreateRequirementInput } from '@/api/requirementApi';
import { usePatchWorkItemMutation } from '@/api/workItemsApi';
import { analytics, MCP_EVENTS, REQUIREMENT_EVENTS, TASK_EVENTS } from './index';
afterEach(() => vi.clearAllMocks());
function setup() {
    const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => createElement(QueryClientProvider, { client }, children);
    return { client, wrapper };
}
it.each([true, false])('需求创建结果与接口保持一致：成功=%s，不上报正文', async (success) => {
    const { client, wrapper } = setup();
    const payload = { title: '私人标题', description: '需求正文', spaceId: 'space-1', projectId: 'project-1' } as CreateRequirementInput;
    if (success) vi.mocked(request.post).mockResolvedValueOnce({ data: { id: 'req-1' } });
    else vi.mocked(request.post).mockRejectedValueOnce(Object.assign(new Error('私人错误内容'), { apiCode: 'NO_PERMISSION' }));
    const hook = renderHook(() => useCreateRequirementMutation(), { wrapper });
    await act(async () => {
        if (success) await hook.result.current.mutateAsync(payload);
        else await expect(hook.result.current.mutateAsync(payload)).rejects.toThrow('私人错误内容');
    });
    expect(request.post).toHaveBeenCalledWith('/api/requirements', payload, undefined);
    expect(analytics.track).toHaveBeenCalledTimes(1);
    expect(analytics.track).toHaveBeenLastCalledWith(REQUIREMENT_EVENTS.CREATE_RESULT,
        expect.objectContaining(success ? { result: 'success', requirement_id: 'req-1' } : { result: 'fail', error_code: 'NO_PERMISSION' }));
    expect(JSON.stringify(vi.mocked(analytics.track).mock.calls)).not.toMatch(/私人|正文/);
    hook.unmount(); client.clear();
});
it('反馈关联创建失败可跨挂载重试，保留幂等键并逐次记录真实结果', async () => {
    sessionStorage.clear();
    const { client, wrapper } = setup();
    const payload = { title: '私人标题', description: '正文', spaceId: 'space-1', projectId: 'project-1', feedbackId: 'feedback-1' } as CreateRequirementInput;
    vi.mocked(request.post).mockRejectedValueOnce(Object.assign(new Error('创建失败'), { apiCode: 'CREATE_FAILED' }));
    let hook = renderHook(() => useCreateRequirementMutation({ skipErrorToast: true }), { wrapper });
    await act(async () => { await expect(hook.result.current.mutateAsync(payload)).rejects.toThrow('创建失败'); });
    const firstOptions = vi.mocked(request.post).mock.calls[0][2];
    expect(firstOptions).toEqual({ skipErrorToast: true, headers: { 'Idempotency-Key': expect.any(String) } });
    expect(analytics.track).toHaveBeenLastCalledWith(REQUIREMENT_EVENTS.CREATE_RESULT,
        { result: 'fail', space_id: 'space-1', project_id: 'project-1', error_code: 'CREATE_FAILED' });
    hook.unmount();
    hook = renderHook(() => useCreateRequirementMutation({ skipErrorToast: true }), { wrapper });
    vi.mocked(request.post).mockResolvedValueOnce({ data: { id: 'req-1' } });
    await act(async () => { await hook.result.current.mutateAsync(payload); });
    expect(vi.mocked(request.post).mock.calls[1][2]).toEqual(firstOptions);
    expect(analytics.track).toHaveBeenLastCalledWith(REQUIREMENT_EVENTS.CREATE_RESULT,
        { result: 'success', requirement_id: 'req-1', space_id: 'space-1', project_id: 'project-1' });
    vi.mocked(request.post).mockResolvedValueOnce({ data: { id: 'req-2' } });
    await act(async () => { await hook.result.current.mutateAsync(payload); });
    expect(vi.mocked(request.post).mock.calls[2][2]?.headers?.['Idempotency-Key'])
        .not.toBe(firstOptions?.headers?.['Idempotency-Key']);
    expect(analytics.track).toHaveBeenCalledTimes(3);
    expect(JSON.stringify(vi.mocked(analytics.track).mock.calls)).not.toMatch(/私人|正文/);
    hook.unmount(); client.clear(); sessionStorage.clear();
});
it.each([true, false])('任务状态结果与接口保持一致：成功=%s', async success => {
    const { client, wrapper } = setup();
    if (success) vi.mocked(request.patch).mockResolvedValueOnce({ data: { id: 'task-1', requirementId: 'req-1' } });
    else vi.mocked(request.patch).mockRejectedValueOnce(new Error('失败'));
    const hook = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await act(async () => {
        const result = hook.result.current.mutateAsync({ id: 'task-1', patch: { status: 'completed' } });
        if (success) await result; else await expect(result).rejects.toThrow('失败');
    });
    expect(analytics.track).toHaveBeenCalledTimes(1);
    expect(analytics.track).toHaveBeenLastCalledWith(TASK_EVENTS.STATUS_RESULT,
        expect.objectContaining({ result: success ? 'success' : 'fail', status: 'completed', work_item_id: 'task-1' }));
    hook.unmount(); client.clear();
});
it('仅编辑任务标题不记录状态事件', async () => {
    const { client, wrapper } = setup();
    vi.mocked(request.patch).mockResolvedValueOnce({ data: { id: 'task-1' } });
    const hook = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await act(async () => { await hook.result.current.mutateAsync({ id: 'task-1', patch: { title: '新标题' } }); });
    expect(analytics.track).not.toHaveBeenCalled(); hook.unmount(); client.clear();
});

vi.mock('@/views/agent-mcp/copyText', () => ({ copyText: vi.fn() }));
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { ClientConfigPanel } from '@/views/agent-mcp/ClientConfigPanel';
import { copyText } from '@/views/agent-mcp/copyText';
import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';
it.each([true, false])('复制 MCP 配置记录真实剪贴板结果=%s，不包含配置和密钥', async ok => {
    vi.mocked(copyText).mockResolvedValueOnce(ok);
    render(<ClientConfigPanel connection={{ endpoint: 'https://example.test/mcp' } as AgentMcpConnection}
        selected="cursor" onSelect={() => {}} secret="private-secret" />);
    fireEvent.click(screen.getByRole('button', { name: '复制配置' }));
    await waitFor(() => expect(analytics.track).toHaveBeenCalledWith(MCP_EVENTS.CONFIG_COPY, { client: 'cursor', result: ok ? 'success' : 'fail' }));
    expect(JSON.stringify(vi.mocked(analytics.track).mock.calls)).not.toMatch(/private-secret|example.test/);
});
