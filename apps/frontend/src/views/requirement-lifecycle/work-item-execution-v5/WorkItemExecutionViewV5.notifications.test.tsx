import { useState } from 'react';
import { ThemeProvider, NotificationsProvider, useNotifications, showNotification } from '@gate/gate-ui';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { WorkItemExecutionViewV5 } from './WorkItemExecutionViewV5';
import { MemoryRouter } from 'react-router-dom';

vi.mock('../../requirement-workflow/ManualWorkflow', () => ({ ManualWorkflow: ({ onUpdated }: { onUpdated?: () => void }) => <button onClick={() => onUpdated?.()}>确认并继续</button> }));
const workflowLoadingHarness = vi.hoisted(() => ({ realQuery: false, get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get: workflowLoadingHarness.get } }));
vi.mock('../../requirement-workflow/runtimeApi', async (importOriginal) => {
    const actual = await importOriginal<typeof import('../../requirement-workflow/runtimeApi')>();
    return { ...actual, useTaskWorkflow: (id?: string, owner?: { assigneeId?: string; userId?: string }) => workflowLoadingHarness.realQuery ? actual.useTaskWorkflow(id, owner) : ({ data: { publication: id === 'linked-task' ? { id: 'fixed-publication' } : null } }) };
});
afterEach(() => { workflowLoadingHarness.realQuery = false; });
vi.mock('@/ui', () => ({ DetailDrawerSkeleton: () => <div>任务加载中</div>, Tag: ({ children }: { children: React.ReactNode }) => <span>{children}</span> }));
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
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { items: [] } }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: any) => select({ user: { userId: 'owner' } }) }));
vi.mock('../TaskManagementPanelV5', () => ({ AssigneeScheduleRangePicker: () => null }));
vi.mock('./RequirementInfoReviewWorkspace', () => ({ RequirementInfoReviewWorkspace: () => null }));
vi.mock('./RequirementCollaborationAssessmentWorkspace', () => ({ RequirementCollaborationAssessmentWorkspace: () => null }));
vi.mock('./RequirementQualityReviewWorkspace', () => ({ RequirementQualityReviewWorkspace: () => null }));
const requirement: Requirement = { id: 'req', title: '父需求', requirementNo: 'REQ-42', status: 'in_progress', description: '', projectId: 'project', priority: 'P2', creatorId: 'user', actualProposer: null, expectedGoLive: null, participants: { PM: [], PD: [], UI: [], DEV: [], QC: [] }, cards: {}, updatedAt: 0 };
const workItem: WorkItem = { id: 'task', requirementId: 'req', requirementNodeId: 'node', nodeTitle: '开发', workItemType: 'task', title: '开发任务', status: 'pending', assigneeUserId: 'owner', assigneeName: '负责人' };

function NotificationProbe() {
    const { notifications } = useNotifications();
    return <div data-testid="notices">{notifications.map(item => <p key={item.id}>{item.message}</p>)}</div>;
}
function ProviderHarness() {
    const [revision, setRevision] = useState(0);
    const [opened, setOpened] = useState(false);
    return <>
        <button onClick={() => setRevision(value => value + 1)}>刷新父级 {revision}</button>
        <button onClick={() => setOpened(true)}>打开任务</button>
        <NotificationProbe />
        {opened && <WorkItemExecutionViewV5 requirement={requirement} workItem={{ ...workItem, id: 'linked-task' }} embeddedPreview onBackToRequirement={() => undefined} />}
    </>;
}
it('shows the completion toast through the real provider after its global reference is cleared', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(<QueryClientProvider client={client}><MemoryRouter initialEntries={['/?workflowCompletionTask=linked-task']}><ThemeProvider><NotificationsProvider><NotificationsProvider><ProviderHarness /></NotificationsProvider></NotificationsProvider></ThemeProvider></MemoryRouter></QueryClientProvider>);
    try {
        fireEvent.click(screen.getByRole('button', { name: '刷新父级 0' }));
        const transientProvider = render(<NotificationsProvider><span>临时页面</span></NotificationsProvider>);
        transientProvider.unmount();
        expect(() => showNotification({ message: 'global probe' })).toThrow('Notifications context is not mounted yet.');
        fireEvent.click(screen.getByRole('button', { name: '打开任务' }));
        await screen.findByRole('button', { name: '确认并继续' });
        await waitFor(() => expect(screen.getByTestId('notices').textContent).toBe('此任务需在 Workflow 中确认最后一步后完成，请继续处理当前步骤。'));
        fireEvent.click(screen.getByRole('button', { name: '刷新父级 1' }));
        expect(screen.getByTestId('notices').children).toHaveLength(1);
    } finally { view.unmount(); client.clear(); vi.unstubAllGlobals(); }
});
