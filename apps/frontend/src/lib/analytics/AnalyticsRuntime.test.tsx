import { setAnalyticsSpaceId } from './spaceContext';
import { StrictMode } from 'react';
import { act, render, renderHook } from '@testing-library/react';
import { MemoryRouter, useNavigate } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
const state = vi.hoisted(() => ({ user: { userId: 'user-1', user_key: 'wick-fe' } as { userId: string; user_key?: string } | null, loading: false }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (selector: (s: typeof state) => unknown) => selector(state) }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ i18n: { resolvedLanguage: 'zh-CN', language: 'zh-CN' } }) }));
vi.mock('./index', async () => ({ ...await import('./events'), analytics: { track: vi.fn(), setContext: vi.fn() },
    initializeAnalytics: vi.fn(),
}));
import { analytics } from './index';
import { AnalyticsRuntime, getAnalyticsPage, useAnalyticsView } from './AnalyticsRuntime';
beforeEach(() => { vi.clearAllMocks(); setAnalyticsSpaceId('space-1'); state.user = { userId: 'user-1', user_key: 'wick-fe' }; state.loading = false; delete window.__CODRIVE_AGENT_ANALYTICS__; });
it('严格模式页面访问只发一次，切页再发，查询参数不会出现在上下文', async () => {
    let navigate: ReturnType<typeof useNavigate>;
    function Nav() { navigate = useNavigate(); return <AnalyticsRuntime />; }
    render(<StrictMode><MemoryRouter initialEntries={['/requirements/create?token=private&spaceId=space-1']}><Nav /></MemoryRouter></StrictMode>);
    expect(analytics.track).toHaveBeenCalledTimes(1);
    expect(analytics.setContext).toHaveBeenLastCalledWith(expect.objectContaining({ page_path: '/requirements/create', space_id: 'space-1', user_id: 'user-1', user_key: 'wick-fe' }));
    await act(async () => navigate('/requirements/create?token=changed&spaceId=space-1'));
    expect(analytics.track).toHaveBeenCalledTimes(1);
    await act(async () => navigate('/skills?secret=private'));
    expect(analytics.track).toHaveBeenCalledTimes(2);
    expect(analytics.setContext).toHaveBeenLastCalledWith(expect.objectContaining({ page_path: '/skills', space_id: 'space-1' }));
});
it('身份更新不重复页面访问，退出后清空身份', () => {
    const tree = <MemoryRouter><AnalyticsRuntime /></MemoryRouter>;
    const view = render(tree); state.user = null;
    view.rerender(<MemoryRouter><AnalyticsRuntime /></MemoryRouter>);
    expect(analytics.track).toHaveBeenCalledTimes(1);
    expect(analytics.setContext).toHaveBeenLastCalledWith(expect.objectContaining({ user_id: '', user_key: '', is_login: 'N' }));
});
it('桥接 Agent 事件并保留已有接收方，卸载恢复', () => {
    const previous = vi.fn(); window.__CODRIVE_AGENT_ANALYTICS__ = previous;
    const view = render(<MemoryRouter><AnalyticsRuntime /></MemoryRouter>);
    window.__CODRIVE_AGENT_ANALYTICS__?.('agent_message_sent', { text_len: 10 });
    expect(analytics.track).toHaveBeenLastCalledWith('codrive_agent_message_sent', { text_len: 10 });
    expect(previous).toHaveBeenCalledOnce(); view.unmount();
    expect(window.__CODRIVE_AGENT_ANALYTICS__).toBe(previous);
});
it('详情展示实例去重，关闭和再次打开重新记录', () => {
    const view = renderHook(({ id }) => useAnalyticsView('codrive_task_open', id), { initialProps: { id: 'task-1' as string | undefined } });
    view.rerender({ id: 'task-1' }); expect(analytics.track).toHaveBeenCalledTimes(1);
    view.rerender({ id: undefined }); view.rerender({ id: 'task-1' }); expect(analytics.track).toHaveBeenCalledTimes(2);
});
it('详情路径模板化，未知路径不上传原文', () => {
    expect(getAnalyticsPage('/project-space/requirements/req-1/work-items/task-1')).toBe('/project-space/requirements/:id/work-items/:workItemId');
    expect(getAnalyticsPage('/private-token')).toBe('/other');
});

it('工作台采用真实选中空间，空间未就绪不发送空空间访问', async () => {
    setAnalyticsSpaceId(null);
    render(<MemoryRouter initialEntries={['/']}><AnalyticsRuntime /></MemoryRouter>);
    expect(analytics.track).not.toHaveBeenCalled();
    await act(async () => setAnalyticsSpaceId('chosen-space'));
    expect(analytics.track).toHaveBeenCalledTimes(1);
    expect(analytics.setContext).toHaveBeenLastCalledWith(expect.objectContaining({ space_id: 'chosen-space', page_path: '/' }));
    await act(async () => setAnalyticsSpaceId('another-space'));
    expect(analytics.track).toHaveBeenCalledTimes(2);
});
it('Agent 仅三类主指标上报，过程事件仍交给已有调试接收方', () => {
    const previous = vi.fn(); window.__CODRIVE_AGENT_ANALYTICS__ = previous;
    render(<MemoryRouter><AnalyticsRuntime /></MemoryRouter>);
    vi.mocked(analytics.track).mockClear();
    for (const event of ['agent_overlay_open', 'agent_message_sent', 'agent_action_result', 'agent_overlay_close', 'agent_stream_opened', 'agent_queue_flush'] as const) {
        window.__CODRIVE_AGENT_ANALYTICS__?.(event, {});
    }
    expect(analytics.track).toHaveBeenCalledTimes(3);
    expect(previous).toHaveBeenCalledTimes(6);
});

it('账号字段变化更新公共上下文，缺失时清空且不重复上报页面', () => {
    const view = render(<MemoryRouter><AnalyticsRuntime /></MemoryRouter>);
    state.user = { userId: 'user-1', user_key: 'changed-account' };
    view.rerender(<MemoryRouter><AnalyticsRuntime /></MemoryRouter>);
    expect(analytics.setContext).toHaveBeenLastCalledWith(expect.objectContaining({ user_key: 'changed-account', user_id: 'user-1' }));
    state.user = { userId: 'user-2' };
    view.rerender(<MemoryRouter><AnalyticsRuntime /></MemoryRouter>);
    expect(analytics.setContext).toHaveBeenLastCalledWith(expect.objectContaining({ user_key: '', user_id: 'user-2' }));
    expect(analytics.track).toHaveBeenCalledTimes(1);
});
