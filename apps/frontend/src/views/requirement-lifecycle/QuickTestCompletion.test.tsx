import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render as renderUI, screen, waitFor, cleanup } from '@testing-library/react';
import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { TaskManagementPanelV5 } from './TaskManagementPanelV5';

function render(ui: React.ReactElement) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return renderUI(ui, { wrapper: ({ children }) => <MemoryRouter><QueryClientProvider client={client}>{children}</QueryClientProvider></MemoryRouter> });
}
const api = vi.hoisted(() => ({
    user: { userId: 'user', is_super_admin: false, adminSpaceIds: [] as string[] },
    workflow: vi.fn().mockResolvedValue({ data: { publication: null, instance: null } }),
    cardDetail: { id: 'fe', nodeId: 'node-fe', status: 'active', title: '' },
    create: vi.fn().mockResolvedValue({ id: 'new-task' }),
    patch: vi.fn().mockResolvedValue({}),
    remove: vi.fn().mockResolvedValue({}),
    refetch: vi.fn().mockResolvedValue({}),
    finalize: vi.fn().mockResolvedValue({}),
    artifacts: [] as Array<{ id: string; artifact_type: string; name: string }>,
    items: [
        { id: 'task-fe', title: '前端页面', nodeCode: 'fe', requirementNodeId: 'node-fe', status: 'pending', assigneeUserId: 'user', assigneeName: '测试人员', workItemType: 'requirement' },
        { id: 'task-be', title: '后端接口', nodeCode: 'be', requirementNodeId: 'node-be', status: 'pending', assigneeUserId: 'user', assigneeName: '测试人员', workItemType: 'requirement' },
    ],
}));
vi.mock('@/utils/request', () => ({ request: { get: api.workflow } }));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/SectionHeaderTitle'),
    ...await import('@/ui/SectionLoading'),
    ...await import('@/ui/InlineLoading'),
    RightDrawer: () => null,
}));
vi.mock('@/api/workItemsApi', () => ({
    useWorkItemsQuery: (args: any) => ({ data: { items: args.workItemType === 'review' ? [] : api.items }, isLoading: false, refetch: api.refetch }),
    useCreateWorkItemMutation: () => ({ mutateAsync: api.create }),
    usePatchWorkItemMutation: () => ({ mutateAsync: api.patch }),
    useDeleteWorkItemMutation: () => ({ mutateAsync: api.remove }),
}));
vi.mock('@/api/requirementApi', () => ({
    useCardDetailQuery: () => ({ data: api.cardDetail, refetch: api.refetch }),
    useUsersQuery: () => ({ data: { list: [{ id: 'user', username: '测试人员' }] } }),
    useFinalizeRequirementArtifactMutation: () => ({ mutateAsync: api.finalize }),
    fetchRequirementArtifacts: async () => ({ artifacts: api.artifacts }),
}));
vi.mock('./RequirementConfirmDialogV5', () => ({
    RequirementConfirmDialogV5: ({ open, title, description, confirmText, onConfirm }: any) => open
        ? <div role="dialog" aria-label={title}><div>{description}</div><button onClick={onConfirm}>{confirmText}</button></div>
        : null,
}));
vi.mock('@/api/assigneeScheduleApi', () => ({ fetchAssigneeSchedule: vi.fn().mockResolvedValue({ items: [] }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: any) => select({ user: api.user }) }));


const taskProps = { req: { id: 'req1' } as any, reqId: 'req1', selectedCardId: 'fe', selectedNodeId: 'node-fe', onOpenCard: vi.fn(), flow: (all: boolean) => <div>流程范围：{all ? '全部' : '当前'}</div> };

beforeEach(() => {
    api.user = { userId: 'user', is_super_admin: false, adminSpaceIds: [] };
    localStorage.clear(); sessionStorage.clear(); vi.clearAllMocks();
    api.workflow.mockReset().mockResolvedValue({ data: { publication: null, instance: null } });
    api.items = [{ id: 'task-test', title: '测试验证', nodeTitle: '测试验证', nodeCode: 'test_1', requirementNodeId: 'node-test', status: 'pending', assigneeUserId: 'user', assigneeName: '测试人员', workItemType: 'requirement', taskKind: 'operation' } as any];
});
afterEach(cleanup);
const props = () => ({ ...taskProps, req: { id: 'req1', templateName: '快速优化', members: [{ roleKey: 'PD', users: [{ userId: 'user' }] }] } as any, selectedCardId: 'test_1', selectedNodeId: 'node-test' });

test.each(['快速优化', '快速优化需求', '快速需求'])('%s test title opens execution; its completion button completes without a report', async templateName => {
    const onOpenCard = vi.fn(), onCompleteNode = vi.fn();
    const p = props(); p.req.templateName = templateName;
    render(<TaskManagementPanelV5 {...p} onOpenCard={onOpenCard} onCompleteNode={onCompleteNode} />);
    fireEvent.click(screen.getByRole('button', { name: '测试验证' }));
    expect(onOpenCard).toHaveBeenCalledWith('test_1', 'task-test');
    expect(api.patch).not.toHaveBeenCalled();
    onOpenCard.mockClear();
    fireEvent.click(screen.getByRole('button', { name: '完成任务：测试验证' }));
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith(expect.objectContaining({ id: 'task-test', patch: expect.objectContaining({ status: 'completed' }) })));
    expect(onCompleteNode).toHaveBeenCalledWith('test_1');
    expect(onOpenCard).not.toHaveBeenCalled();
    expect(screen.queryByText('请先完成验收报告')).toBeNull();
    expect(api.workflow).not.toHaveBeenCalledWith(expect.stringContaining('/report'));
});

test('regular requirements keep the acceptance-report entry and gate', async () => {
    const onOpenCard = vi.fn(); const p = props(); p.req.templateName = '常规需求';
    render(<TaskManagementPanelV5 {...p} onOpenCard={onOpenCard} />);
    fireEvent.click(screen.getByRole('button', { name: '测试验证' }));
    expect(onOpenCard).toHaveBeenCalledWith('test_1', 'task-test');
    fireEvent.click(screen.getByRole('button', { name: '完成任务：测试验证' }));
    await screen.findByText('请先完成验收报告');
    expect(api.patch).not.toHaveBeenCalled();
});

test.each([true, false])('production PD acceptance uses the current report exemption (%s)', async exempt => {
    const p = props();
    p.req.templateName = '分站需求';
    api.items[0] = { ...api.items[0], title: 'PD生产验收', nodeTitle: '生产发布', nodeCode: 'release_1' } as any;
    api.workflow.mockImplementation(async (url: string) => ({ data: url.endsWith('/report')
        ? { canCompleteWithoutReport: exempt, submissionCount: 0 }
        : { publication: null, instance: null } }));
    render(<TaskManagementPanelV5 {...p} selectedCardId="release_1" />);
    fireEvent.click(screen.getByRole('button', { name: '完成任务：PD生产验收' }));
    if (exempt) {
        await waitFor(() => expect(api.patch).toHaveBeenCalledWith(expect.objectContaining({ id: 'task-test', patch: { status: 'completed' } })));
        expect(screen.queryByText('请先完成验收报告')).toBeNull();
    } else {
        await screen.findByText('请先完成验收报告');
        expect(api.patch).not.toHaveBeenCalled();
    }
});

test('a non-assignee cannot directly complete a quick test task', async () => {
    api.items[0].assigneeUserId = 'someone-else';
    render(<TaskManagementPanelV5 {...props()} />);
    fireEvent.click(screen.getByRole('button', { name: '测试验证' }));
    expect(api.patch).not.toHaveBeenCalled();
});

test('pre-release tasks on quick requirements retain their report entry', () => {
    api.items = [{ ...api.items[0], title: 'PD预发验收', nodeTitle: '预发验证', nodeCode: 'pre_release_1' } as any];
    const onOpenCard = vi.fn();
    render(<TaskManagementPanelV5 {...props()} selectedCardId="pre_release_1" onOpenCard={onOpenCard} />);
    fireEvent.click(screen.getByRole('button', { name: 'PD预发验收' }));
    expect(onOpenCard).toHaveBeenCalledWith('pre_release_1', 'task-test');
    expect(api.patch).not.toHaveBeenCalled();
});

test('quick test still requires security acceptance information when the requirement is tagged', async () => {
    const p = props();
    p.req.tags = [{ code: 'security_acceptance', name: '安全验收' }];
    render(<TaskManagementPanelV5 {...p} />);
    fireEvent.click(screen.getByRole('button', { name: '完成任务：测试验证' }));
    await screen.findByRole('dialog', { name: '确认完成任务' });
    expect(api.patch).not.toHaveBeenCalled();
    expect(screen.queryByText('请先完成验收报告')).toBeNull();
});


test('quick test completes directly even when its Workflow is bound', async () => {
    api.workflow.mockResolvedValue({ data: { publication: { id: 'bound' }, instance: null } });
    const onOpenCard = vi.fn();
    render(<TaskManagementPanelV5 {...props()} onOpenCard={onOpenCard} />);
    fireEvent.click(screen.getByRole('button', { name: '完成任务：测试验证' }));
    await waitFor(() => expect(api.patch).toHaveBeenCalled());
    expect(onOpenCard).not.toHaveBeenCalled();
    expect(api.workflow).not.toHaveBeenCalled();
});

test.each(['线上验收', 'PD线上验收'])('quick %s title and row do nothing; only its completion button completes', async title => {
    api.items = [{...api.items[0],title,nodeTitle:'生产发布',nodeCode:'release_1'} as any];
    api.workflow.mockResolvedValue({data:{publication:{id:'bound'},instance:null}});
    const onOpenCard=vi.fn();
    render(<TaskManagementPanelV5 {...props()} selectedCardId="release_1" onOpenCard={onOpenCard}/>);
    expect(screen.queryByRole('button', { name: title })).toBeNull();
    fireEvent.click(screen.getByLabelText(`操作任务：${title}`));
    fireEvent.keyDown(screen.getByLabelText(`操作任务：${title}`), { key: 'Enter' });
    expect(api.patch).not.toHaveBeenCalled();
    expect(onOpenCard).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: `完成任务：${title}` }));
    await waitFor(()=>expect(api.patch).toHaveBeenCalledWith(expect.objectContaining({patch:{status:'completed'}})));
    expect(onOpenCard).not.toHaveBeenCalled();
    expect(api.workflow).not.toHaveBeenCalled();
});

test('quick release task keeps its Workflow completion gate', async () => {
    api.items=[{...api.items[0],title:'发布',nodeTitle:'生产发布',nodeCode:'release_1'} as any];
    api.workflow.mockResolvedValue({data:{publication:{id:'bound'},instance:null}});
    const onOpenCard=vi.fn();
    render(<TaskManagementPanelV5 {...props()} selectedCardId="release_1" onOpenCard={onOpenCard}/>);
    fireEvent.click(screen.getByRole('button',{name:'完成任务：发布'}));
    await waitFor(()=>expect(onOpenCard).toHaveBeenCalledWith('release_1','task-test',{workflowCompletion:true}));
    expect(api.patch).not.toHaveBeenCalled();
});

// Regression: the release assignee also participates as PD/DEV/QC.
test.each(['快速优化', '快速优化需求', '快速需求', '常规需求'])('%s release respects its template report policy for a multi-role assignee', async templateName => {
    api.items = [{ ...api.items[0], title: '发布', nodeTitle: '生产发布', nodeCode: 'release_1', roleKey: 'DEV', taskSubType: 'release' } as any];
    const p = props();
    p.req.templateName = templateName;
    p.req.members = ['PD', 'DEV', 'QC'].map(roleKey => ({ roleKey, users: [{ userId: 'user' }] }));
    const onOpenCard = vi.fn();
    render(<TaskManagementPanelV5 {...p} selectedCardId="release_1" onOpenCard={onOpenCard} />);
    if (templateName === '常规需求') {
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        expect(onOpenCard).toHaveBeenCalledWith('release_1', 'task-test');
    } else {
        expect(screen.queryByRole('button', { name: '发布' })).toBeNull();
        const row = screen.getByLabelText('操作任务：发布');
        fireEvent.click(screen.getByText('发布', { exact: true }));
        fireEvent.click(row);
        fireEvent.keyDown(row, { key: 'Enter' });
        fireEvent.keyDown(row, { key: ' ' });
        expect(row.tabIndex).toBe(-1);
        expect(onOpenCard).not.toHaveBeenCalled();
    }
    expect(api.patch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '完成任务：发布' }));
    if (templateName === '常规需求') {
        await screen.findByText('请先完成验收报告');
        expect(api.patch).not.toHaveBeenCalled();
    } else {
        await waitFor(() => expect(api.patch).toHaveBeenCalledWith(expect.objectContaining({ patch: { status: 'completed' } })));
        expect(screen.queryByText('请先完成验收报告')).toBeNull();
        expect(api.workflow.mock.calls.some(([url]) => String(url).endsWith('/report'))).toBe(false);
    }
});

test.each([
    ['PD预发验收', '预发验证', 'pre_release_1'],
    ['PD验收', '自定义节点', 'custom'],
])('existing quick %s completes without a report or Workflow form', async (title, nodeTitle, nodeCode) => {
    api.items = [{ ...api.items[0], title, nodeTitle, nodeCode } as any];
    api.workflow.mockResolvedValue({ data: { publication: { id: 'bound' }, instance: null } });
    render(<TaskManagementPanelV5 {...props()} selectedCardId={nodeCode} />);
    fireEvent.click(screen.getByRole('button', { name: `完成任务：${title}` }));
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith(expect.objectContaining({ patch: { status: 'completed' } })));
    expect(api.workflow).not.toHaveBeenCalled();
});

test.each([
    { assignee: 'someone-else', systemAdmin: false, status: 'pending', reason: '仅任务经办人或系统管理员可完成「执行跟进」' },
    { assignee: 'someone-else', systemAdmin: false, status: 'completed', reason: '仅负责人或空间管理员可操作任务状态' },
])('disables forbidden development follow-up actions ($systemAdmin / $status)', async ({ assignee, systemAdmin, status, reason }) => {
    api.user.is_super_admin = systemAdmin;
    api.user.adminSpaceIds = status === 'pending' ? ['space-1'] : [];
    api.items[0] = { ...api.items[0], title: '执行跟进', developmentFollowup: true, status, assigneeUserId: assignee } as any;
    const p = props();
    p.req.spaceId = 'space-1';
    p.req.currentVisibleNodeCode = 'test_1';
    render(<TaskManagementPanelV5 {...p} />);
    const button = screen.getByRole('button', { name: reason }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.mouseEnter(button.parentElement!);
    expect((await screen.findByRole('tooltip')).textContent).toBe(reason);
    fireEvent.click(button);
    expect(api.patch).not.toHaveBeenCalled();
});

test.each([false, true])('enables development follow-up completion for assignee or system admin (%s)', (systemAdmin) => {
    api.user.is_super_admin = systemAdmin;
    api.items[0] = { ...api.items[0], title: '执行跟进', developmentFollowup: true, assigneeUserId: systemAdmin ? 'someone-else' : 'user' } as any;
    const p = props();
    p.req.currentVisibleNodeCode = 'test_1';
    render(<TaskManagementPanelV5 {...p} />);
    expect((screen.getByRole('button', { name: '完成任务：执行跟进' }) as HTMLButtonElement).disabled).toBe(false);
});

test('shows the prerequisite tooltip and enables completion after reaching follow-up', async () => {
    const onCompleteNode = vi.fn();
    api.items[0] = {
        ...api.items[0], title: '执行跟进', nodeTitle: '进行中', nodeCode: 'dev_followup',
        requirementNodeId: 'node-followup', developmentFollowup: true,
    } as any;
    const p = props();
    p.req = { id: 'req1', templateName: '分站需求', currentVisibleNodeId: 'node-assess' };
    const { rerender } = render(<TaskManagementPanelV5 {...p} selectedCardId="dev_followup" selectedNodeId="node-followup" onCompleteNode={onCompleteNode} />);
    const reason = '请先完成进行中节点之前的流程';
    const blocked = screen.getByRole('button', { name: reason }) as HTMLButtonElement;
    expect(blocked.disabled).toBe(true);
    fireEvent.mouseEnter(blocked.parentElement!);
    expect((await screen.findByRole('tooltip')).textContent).toBe(reason);
    fireEvent.click(blocked);
    expect(api.patch).not.toHaveBeenCalled();

    p.req = { ...p.req, currentVisibleNodeId: 'node-followup' };
    rerender(<TaskManagementPanelV5 {...p} selectedCardId="dev_followup" selectedNodeId="node-followup" onCompleteNode={onCompleteNode} />);
    fireEvent.click(screen.getByRole('button', { name: '完成任务：执行跟进' }));
    await waitFor(() => expect(api.patch).toHaveBeenCalledExactlyOnceWith({ id: 'task-test', patch: { status: 'completed' } }));
    expect(onCompleteNode).not.toHaveBeenCalled();
});
