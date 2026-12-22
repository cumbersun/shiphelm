import dayjs from 'dayjs';
import { showNotification } from '@gate/gate-ui';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { WorkItemExecutionViewV5 } from './WorkItemExecutionViewV5';
import { MemoryRouter } from 'react-router-dom';
const renderTask = (view: React.ReactNode) => render(<MemoryRouter>{view}</MemoryRouter>);

vi.mock('../../requirement-workflow/ManualWorkflow', () => ({ ManualWorkflow: ({ onUpdated }: { onUpdated?: () => void }) => <button onClick={() => onUpdated?.()}>确认并继续</button> }));
const workflowLoadingHarness = vi.hoisted(() => ({ realQuery: false, get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get: workflowLoadingHarness.get } }));
vi.mock('../../requirement-workflow/runtimeApi', async (importOriginal) => {
    const actual = await importOriginal<typeof import('../../requirement-workflow/runtimeApi')>();
    return { ...actual, useTaskWorkflow: (id?: string, owner?: { assigneeId?: string; userId?: string }) => workflowLoadingHarness.realQuery ? actual.useTaskWorkflow(id, owner) : ({ data: { publication: id === 'linked-task' ? { id: 'fixed-publication' } : null } }) };
});
afterEach(() => { workflowLoadingHarness.realQuery = false; });
vi.mock('@/ui', () => ({ InlineLoading: () => null, DetailDrawerSkeleton: () => <div>任务加载中</div>, Tag: ({ children }: { children: React.ReactNode }) => <span>{children}</span> }));
vi.mock('@/views/navigation', () => ({ useDocumentTitle: vi.fn() }));
vi.mock('@/api/requirementQualityReviewApi', () => ({ useRequirementQualityReviewQuery: () => ({}) }));
vi.mock('@/components/activity/ActivityTimelinePanel', () => ({ ActivityTimelinePanel: () => <div>评论区域</div> }));
vi.mock('./LocalToolsHeaderButton', () => ({ LocalToolsHeaderButton: () => <button>本地工具</button> }));
vi.mock('./MulticaHeaderButton', () => ({ MulticaHeaderButton: () => <button>Multica</button> }));
vi.mock('./WorkItemExecutionDescriptionPanel', () => ({ WorkItemExecutionDescriptionPanel: () => <div>任务描述</div> }));
vi.mock('./WorkItemExecutionDocumentsPanel', () => ({ WorkItemExecutionDocumentsPanel: () => <div>任务文档</div> }));
vi.mock('./WorkItemRequirementStagePanel', () => ({ WorkItemRequirementStagePanel: () => null }));
const patchTask = vi.hoisted(() => vi.fn().mockResolvedValue({}));
vi.mock('@/api/workItemsApi', () => ({ usePatchWorkItemMutation: () => ({ mutateAsync: patchTask }) }));
vi.mock('@/api/taskUrgeApi', () => ({ useTaskUrges: () => ({ ids: new Set<string>(), pendingId: undefined, urge: vi.fn() }) }));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { items: [] } }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: any) => select({ user: { userId: 'owner' } }) }));
vi.mock('@/api/assigneeScheduleApi', async (importOriginal) => ({
    ...await importOriginal<typeof import('@/api/assigneeScheduleApi')>(), fetchAssigneeSchedule: async () => [],
}));
vi.mock('./RequirementInfoReviewWorkspace', () => ({ RequirementInfoReviewWorkspace: () => null }));
vi.mock('./RequirementCollaborationAssessmentWorkspace', () => ({ RequirementCollaborationAssessmentWorkspace: () => null }));
vi.mock('./RequirementQualityReviewWorkspace', () => ({ RequirementQualityReviewWorkspace: () => null }));
const requirement: Requirement = { id: 'req', title: '父需求', requirementNo: 'REQ-42', status: 'in_progress', description: '', projectId: 'project', priority: 'P2', creatorId: 'user', actualProposer: null, expectedGoLive: null, participants: { PM: [], PD: [], UI: [], DEV: [], QC: [] }, cards: {}, updatedAt: 0 };
const workItem: WorkItem = { id: 'task', requirementId: 'req', requirementNodeId: 'node', nodeTitle: '开发', workItemType: 'task', title: '开发任务', status: 'pending', assigneeUserId: 'owner', assigneeName: '负责人' };

function deferredWorkflow() {
    let resolve!: (value: { data: { workItemId: string; publication: { id: string } | null; instance: null } }) => void;
    let reject!: (reason: Error) => void;
    const promise = new Promise<Parameters<typeof resolve>[0]>((res, rej) => { resolve = res; reject = rej; });
    return { promise, resolve, reject };
}
const workflowResponse = (id: string, linked = true) => ({ data: { workItemId: id, publication: linked ? { id: 'publication' } : null, instance: null } });

describe.each([true, false])('Workflow loading (embedded=%s)', (embeddedPreview) => {
    function mountTask() {
        workflowLoadingHarness.realQuery = true;
        workflowLoadingHarness.get.mockReset();
        const pending = deferredWorkflow();
        workflowLoadingHarness.get.mockReturnValueOnce(pending.promise);
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
        const taskView = (id: string) => <QueryClientProvider client={client}><MemoryRouter initialEntries={['/?task_tab=execution']}><WorkItemExecutionViewV5 requirement={requirement} workItem={{ ...workItem, id }} embeddedPreview={embeddedPreview} headerPrompt={<button>复制Prompt</button>} onBackToRequirement={() => undefined} /></MemoryRouter></QueryClientProvider>;
        const view = render(taskView('first'));
        return { ...view, pending, client, switchTask: (id: string) => view.rerender(taskView(id)) };
    }
    function expectNoLegacyPage() {
        expect(screen.queryByRole('tab', { name: '详情' })).toBeNull();
        expect(screen.queryByRole('tab', { name: '执行' })).toBeNull();
        expect(screen.queryByText('任务描述')).toBeNull();
        expect(screen.queryByRole('button', { name: '复制Prompt' })).toBeNull();
    }
    it('waits for the binding on first entry and retains Workflow during background refresh failures', async () => {
        const view = mountTask();
        expect(screen.getByRole('status', { name: '正在加载任务页面' })).toBeTruthy();
        expectNoLegacyPage();
        await act(async () => view.pending.resolve(workflowResponse('first')));
        await screen.findByRole('button', { name: '确认并继续' });
        expectNoLegacyPage();
        const refresh = deferredWorkflow();
        workflowLoadingHarness.get.mockReturnValueOnce(refresh.promise);
        let refreshing!: Promise<void>;
        act(() => { refreshing = view.client.refetchQueries({ queryKey: ['task-workflow', 'first'] }); });
        expect(screen.getByRole('button', { name: '确认并继续' })).toBeTruthy();
        expect(screen.queryByRole('status', { name: '正在加载任务页面' })).toBeNull();
        await act(async () => { refresh.reject(new Error('offline')); await refreshing; });
        expect(screen.getByRole('button', { name: '确认并继续' })).toBeTruthy();
        expectNoLegacyPage();
        view.unmount(); view.client.clear();
    });
    it('does not reuse the previous task page while the next binding is unresolved', async () => {
        const view = mountTask();
        await act(async () => view.pending.resolve(workflowResponse('first')));
        await screen.findByRole('button', { name: '确认并继续' });
        const next = deferredWorkflow();
        workflowLoadingHarness.get.mockReturnValueOnce(next.promise);
        view.switchTask('second');
        expect(screen.getByRole('status', { name: '正在加载任务页面' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '确认并继续' })).toBeNull();
        expectNoLegacyPage();
        expect(workflowLoadingHarness.get).toHaveBeenLastCalledWith('/api/work-items/second/workflow', { skipErrorToast: true });
        await act(async () => next.resolve(workflowResponse('second', false)));
        await screen.findByRole('tab', { name: '详情' });
        expect(screen.getByRole('tab', { name: '执行' }).getAttribute('aria-selected')).toBe('true');
        view.unmount(); view.client.clear();
    });
    it('shows a retry state on initial failure instead of falling back to ordinary task tabs', async () => {
        const view = mountTask();
        await act(async () => view.pending.reject(new Error('offline')));
        await screen.findByRole('alert');
        expectNoLegacyPage();
        const retry = deferredWorkflow();
        workflowLoadingHarness.get.mockReturnValueOnce(retry.promise);
        fireEvent.click(screen.getByRole('button', { name: '重试' }));
        expectNoLegacyPage();
        await act(async () => retry.resolve(workflowResponse('first')));
        await screen.findByRole('button', { name: '确认并继续' });
        expect(screen.queryByRole('alert')).toBeNull();
        expectNoLegacyPage();
        view.unmount(); view.client.clear();
    });
});

describe('task drawer experience', () => {
    it('keeps the selected schedule start when the task refreshes before selecting the end', async () => {
        patchTask.mockClear();
        const date = (day: number) => dayjs().date(day).format('YYYY-MM-DD');
        const task = { ...workItem, plannedStartAt: date(1), plannedEndAt: date(2) };
        const view = (title: string) => <MemoryRouter><WorkItemExecutionViewV5 requirement={requirement}
            workItem={{ ...task, title }} onBackToRequirement={() => undefined} /></MemoryRouter>;
        const panel = render(view('任务'));
        fireEvent.click(screen.getByRole('button', { name: '编辑排期' }));
        const cell = (day: number) => document.querySelector<HTMLElement>(
            `.ant-picker-cell-in-view[title="${date(day)}"] .ant-picker-cell-inner`,
        )!;
        await waitFor(() => expect(cell(5)).toBeTruthy());
        fireEvent.click(cell(5));
        panel.rerender(view('更新后的任务'));
        fireEvent.click(cell(7));
        await waitFor(() => expect(patchTask).toHaveBeenCalledWith({ id: task.id, patch: expect.objectContaining({
            planned_start_at: date(5) + 'T00:00:00+08:00', planned_end_at: date(7) + 'T23:59:59+08:00',
        }) }));
    });
    it.each(['pending', 'in_progress'])('lets the owner complete a %s task after the requirement is completed', async (status) => {
        patchTask.mockClear();
        renderTask(<WorkItemExecutionViewV5 requirement={{ ...requirement, status: 'completed' }} workItem={{ ...workItem, status, assigneeUserId: 'owner' }} onBackToRequirement={() => undefined} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑状态' }));
        fireEvent.change(await screen.findByRole('combobox'), { target: { value: 'completed' } });
        fireEvent.click(await screen.findByRole('button', { name: '确认完成' }));
        await waitFor(() => expect(patchTask).toHaveBeenCalledWith({ id: 'task', patch: { status: 'completed' } }));
    });
    it.each([
        { requirementStatus: 'completed', status: 'completed', assigneeUserId: 'owner', workItemType: 'requirement' },
        { requirementStatus: 'terminated', status: 'pending', assigneeUserId: 'owner', workItemType: 'requirement' },
        { requirementStatus: 'completed', status: 'pending', assigneeUserId: 'someone-else', workItemType: 'requirement' },
        { requirementStatus: 'completed', status: 'pending', assigneeUserId: 'owner', workItemType: 'review' },
    ])('keeps restricted task statuses read-only: %o', ({ requirementStatus, ...task }) => {
        renderTask(<WorkItemExecutionViewV5 requirement={{ ...requirement, status: requirementStatus as Requirement['status'] }} workItem={{ ...workItem, ...task }} onBackToRequirement={() => undefined} />);
        const trigger = screen.getByRole('button', { name: '编辑状态' });
        expect(trigger.textContent).toContain(task.status === 'completed' ? '已完成' : '待处理');
        expect((trigger as HTMLButtonElement).disabled).toBe(true);
    });
    it('names the requirement badge accurately and offers explicit back navigation', () => {
        const back = vi.fn();
        renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={workItem} embeddedPreview headerPrompt={<button>复制Prompt</button>} onBackToRequirement={back} />);
        expect(screen.getByRole('button', { name: '复制需求编号：REQ-42' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '复制Prompt' })).toBeTruthy();
        expect(screen.queryByText('字段建议')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '返回需求详情' }));
        expect(back).toHaveBeenCalledOnce();
    });
    it('returns to the source list while keeping the parent requirement accessible', () => {
        const toList = vi.fn();
        const toRequirement = vi.fn();
        renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={workItem} embeddedPreview
            onReturnToList={toList} onBackToRequirement={toRequirement} />);
        fireEvent.click(screen.getByRole('button', { name: '返回列表' }));
        expect(toList).toHaveBeenCalledOnce();
        fireEvent.click(screen.getByTitle(requirement.title));
        expect(toRequirement).toHaveBeenCalledOnce();
    });
    it('offers retry without leaving the failed task', () => {
        const retry = vi.fn(); const back = vi.fn();
        renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={undefined} workItemError onRetry={retry} onBackToRequirement={back} />);
        fireEvent.click(screen.getByRole('button', { name: '重试' }));
        expect(retry).toHaveBeenCalledOnce(); expect(back).not.toHaveBeenCalled();
    });
    it('can show and hide properties without losing task content', () => {
        renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={workItem} embeddedPreview onBackToRequirement={() => undefined} />);
        const toggle = screen.getByRole('button', { name: '任务属性' });
        fireEvent.click(toggle); expect(toggle.getAttribute('aria-expanded')).toBe('true');
        expect(screen.getByText('任务描述')).toBeTruthy();
        fireEvent.keyDown(toggle, { key: 'Escape' }); expect(toggle.getAttribute('aria-expanded')).toBe('false');
        expect(document.activeElement).toBe(toggle);
    });
});

it('hides the single Workflow tab and retains ordinary task tabs', async () => {
    const design = { ...workItem, id: 'linked-task', nodeCode: 'research_1', roleKey: 'UI', taskKind: 'delivery' as const };
    const view = renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={design} headerPrompt={<button>复制Prompt</button>} embeddedPreview onBackToRequirement={() => undefined} />);
    await screen.findByRole('button', { name: '确认并继续' });
    expect(view.container.querySelector('.cli-task-toolbar')).toBeNull();
    expect(view.container.querySelector('.task-detail-header .task-panel-controls-slot')).not.toBeNull();
    expect(screen.queryByRole('button', { name: '复制Prompt' })).toBeNull();
    expect(screen.queryByRole('tablist', { name: '任务页面' })).toBeNull();
    expect(screen.getByRole('button', { name: '确认并继续' })).toBeTruthy();
    expect(screen.queryByRole('tab', { name: '详情' })).toBeNull();
    expect(screen.queryByRole('tab', { name: '执行' })).toBeNull();
    view.unmount();
    renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={{ ...design, id: 'ordinary-task', roleKey: 'PD' }} embeddedPreview onBackToRequirement={() => undefined} />);
    expect(screen.queryByRole('tab', { name: 'Workflow' })).toBeNull();
    expect(screen.getByRole('tab', { name: '详情' })).toBeTruthy();
    expect(screen.getByRole('tab', { name: '执行' })).toBeTruthy();
});


it('keeps Workflow content open after confirmation without invoking legacy review navigation', async () => {
    const leave = vi.fn();
    renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={{ ...workItem, id: 'linked-task' }} embeddedPreview onBackToRequirement={leave} onInformationReviewConfirmed={leave} />);
    fireEvent.click(await screen.findByRole('button', { name: '确认并继续' }));
    expect(leave).not.toHaveBeenCalled();
    expect(screen.queryByRole('tablist', { name: '任务页面' })).toBeNull();
    expect(screen.getByRole('button', { name: '确认并继续' })).toBeTruthy();
});

describe.each([true, false])('Workflow access guard (embedded=%s)', embeddedPreview => {
    it.each(['direct', 'changed'])('denies %s access and hides cached workspace with a return action', async mode => {
        workflowLoadingHarness.realQuery = true;
        const allowed = workflowResponse('task').data;
        const denied = { workItemId: 'task', publication: null, instance: null, access: { hasWorkflow: true, allowed: false, reason: '仅当前任务经办人可以访问 Workflow 工作台' } };
        workflowLoadingHarness.get.mockReset().mockResolvedValue({ data: mode === 'direct' ? denied : allowed });
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); const back = vi.fn();
        const view = render(<QueryClientProvider client={client}><MemoryRouter><WorkItemExecutionViewV5 requirement={requirement} workItem={workItem} embeddedPreview={embeddedPreview} onBackToRequirement={back} /></MemoryRouter></QueryClientProvider>);
        if (mode === 'changed') {
            await screen.findByRole('button', { name: '确认并继续' }); workflowLoadingHarness.get.mockResolvedValue({ data: denied });
            await act(async () => { await client.refetchQueries({ queryKey: ['task-workflow', 'task'] }); });
        }
        await screen.findByText(denied.access.reason);
        expect(screen.queryByRole('button', { name: '确认并继续' })).toBeNull();
        expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
        expect(screen.queryByRole('tab', { name: '详情' })).toBeNull();
        const backButtons = screen.getAllByRole('button', { name: '返回需求详情' });
        fireEvent.click(backButtons[backButtons.length - 1]); expect(back).toHaveBeenCalledTimes(1);
        view.unmount(); client.clear();
    });
});

it.each([true, false])('uses server access with stale task ownership (embedded=%s)', async embeddedPreview => {
    workflowLoadingHarness.realQuery = true;
    workflowLoadingHarness.get.mockReset().mockResolvedValue({ data: { ...workflowResponse('task').data, access: { hasWorkflow: true, allowed: true, reason: '' } } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(<QueryClientProvider client={client}><MemoryRouter><WorkItemExecutionViewV5 requirement={requirement} workItem={{ ...workItem, assigneeUserId: 'old-owner' }} embeddedPreview={embeddedPreview} onBackToRequirement={() => undefined} /></MemoryRouter></QueryClientProvider>);
    await screen.findByRole('button', { name: '确认并继续' });
    expect(screen.queryByText('仅当前任务经办人可以访问 Workflow 工作台')).toBeNull();
    view.unmount(); client.clear();
});


describe('Workflow completion entry notice', () => {
    it.each([['linked-task', 'pending', true], ['other', 'pending', false], ['linked-task', 'completed', false]])('shows a one-time toast only for %s %s', async (id, status, visible) => {
        vi.mocked(showNotification).mockClear();
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(<QueryClientProvider client={client}><MemoryRouter initialEntries={['/?workflowCompletionTask=linked-task']}><WorkItemExecutionViewV5 requirement={requirement} workItem={{ ...workItem, id, status }} onBackToRequirement={() => undefined} /></MemoryRouter></QueryClientProvider>);
        if (visible) {
            await waitFor(() => expect(showNotification).toHaveBeenCalledExactlyOnceWith({ type: 'warning', message: '此任务需在 Workflow 中确认最后一步后完成，请继续处理当前步骤。' }));
            fireEvent.click(await screen.findByRole('button', { name: '确认并继续' }));
            expect(showNotification).toHaveBeenCalledTimes(1);
        } else expect(showNotification).not.toHaveBeenCalled();
        expect(screen.queryByText('此任务需在 Workflow 中确认最后一步后完成，请继续处理当前步骤。')).toBeNull();
    });
});

it.each(['pending', 'in_progress', 'completed', 'cancelled', 'skipped'] as const)('keeps manual completion available for %s tasks', (status) => {
    renderTask(<WorkItemExecutionViewV5 requirement={requirement} workItem={{ ...workItem, id: 'linked-task', status }} embeddedPreview onBackToRequirement={() => undefined} />);
    expect(screen.getByRole('button', { name: '人工完成任务' })).toBeTruthy();
});
