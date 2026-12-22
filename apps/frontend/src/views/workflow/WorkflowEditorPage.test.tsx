import { normalizeFileOutputs } from './workflowOutputs';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { showNotification } from '@gate/gate-ui';

import { WorkflowEditorPage } from './WorkflowEditorPage';
import { outputPresentation } from './workflowOutputs';
const formCatalog = [{value:'REQUIREMENT',label:'需求',fields:[
 {key:'title',label:'标题',type:'TEXT',required:true,targetField:'title'},
 {key:'priority',label:'优先级',type:'SINGLE_SELECT',required:true,options:['P0','P1','P2','P3'],targetField:'priority'},
]}];
import type { WorkflowDraft, WorkflowNode } from './workflowTypes';

const workflowApiMocks = vi.hoisted(() => ({
    refetch: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    publish: vi.fn(),
    delete: vi.fn(),
    detail: undefined as unknown,
}));

const workflowPendingState = vi.hoisted(() => ({ create: false, update: false, publish: false, delete: false, fetching: false, error: false }));

beforeEach(() => {
    Object.assign(workflowPendingState, { create: false, update: false, publish: false, delete: false, fetching: false, error: false });
});

const sourceState = vi.hoisted(() => ({ detailError: false, skillsError: false, detailPending: false, skillsPending: false }));

const agentApiMocks = vi.hoisted(() => ({
    patch: vi.fn(),
    create: vi.fn(),
}));

const currentUserMock = vi.hoisted(() => ({
    user: { username: 'Admin', user_key: 'admin', roles: ['SYSTEM_ADMIN'], is_super_admin: true },
}));

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: currentUserMock.user }),
}));

vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: () => ({ data: { list: [{ id: 'user-2', username: '张三', userKey: 'zhangsan' }] }, isFetching: false }),
}));

vi.mock('@/ui/UserSelect', () => ({
    UserSelect: ({ options, selectedIds, onSelectedIdsChange }: { options: Array<{ value: string; label: string }>; selectedIds: string[]; onSelectedIdsChange: (ids: string[]) => void }) => (
        <select aria-label="搜索并选择检查成员" value={selectedIds[0] ?? ''} onChange={(event) => onSelectedIdsChange(event.target.value ? [event.target.value] : [])}>
            <option value="">请选择</option>
            {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </select>
    ),
}));

vi.mock('./workflowApi', () => ({
    useWorkflowFormFieldsQuery: () => ({ data: formCatalog, isPending: false, isError: false }),
    // A disabled TanStack query on `/new` remains pending, but it is not fetching.
    useWorkflowDetailQuery: () => ({ data: workflowApiMocks.detail, isPending: true, isFetching: workflowPendingState.fetching, isError: workflowPendingState.error, error: new Error('连接中断'), refetch: workflowApiMocks.refetch }),
    useCreateWorkflowMutation: () => ({ mutateAsync: workflowApiMocks.create, isPending: workflowPendingState.create }),
    useUpdateWorkflowMutation: () => ({ mutateAsync: workflowApiMocks.update, isPending: workflowPendingState.update }),
    usePublishWorkflowMutation: () => ({ mutateAsync: workflowApiMocks.publish, isPending: workflowPendingState.publish }),
    useDeleteWorkflowMutation: () => ({ mutateAsync: workflowApiMocks.delete, isPending: workflowPendingState.delete }),
    useWorkflowBindingTargetsQuery: () => ({ data: [{ id: 'template-1', name: '产品需求流程', nodes: [{ id: 'node-1', name: '测试设计' }, { id: 'node-2', name: '质量审查' }] }], isPending: false, isError: false }),
    useWorkflowBusinessLinesQuery: () => ({ data: [{ id: 'parent-1', name: '产品研发', children: [{ id: 'child-1', name: '前端研发' }] }], isPending: false, isError: false }),
}));

vi.mock('@/api/agentApi', () => ({
    useAgentsQuery: () => ({
        data: [{
            id: 'agent-1',
            name: '测试 Agent',
            description: '生成测试点与测试用例',
            instruction: '请生成结构化测试用例',
            version: '1.2.0',
            isOwned: true,
            scopeType: 'PRIVATE',
            skills: ['PRD 评审'],
            overview: {
                oneLineOverview: '自动生成结构化测试方案',
                capabilities: [{ title: '分析需求', description: '识别测试范围和风险' }],
                outcomes: [{ title: '提高覆盖率', description: '减少测试遗漏' }],
                suitableScenarios: ['需求评审后生成测试点'],
                unsuitableScenarios: ['替代最终人工验收'],
                requiredInputs: ['需求文档'],
                expectedOutputs: ['结构化测试用例'],
            },
            changeLogs: [{ version: '1.2.0', note: '完善测试能力', createdAt: '2026-09-20T08:00:00Z' }],
            usageRecords: [{ taskId: 'task-1', taskTitle: 'REQ-3584 Workflow 验收', userId: 'user-1', userName: '张三', createdAt: '2026-09-20T09:30:00Z' }],
        }, {
            id: 'agent-2', name: '第二 Agent', description: '负责复核', instruction: '第二 Agent 指令', version: '2.0.0', isOwned: true, scopeType: 'PRIVATE', skills: ['skill-2'], changeLogs: [], usageRecords: [],
        }, {
            id: 'other-agent', name: '他人 Agent', description: '他人创建的 Agent', instruction: '原指令', version: '1.0.0', isOwned: false, scopeType: 'PRIVATE', changeLogs: [], usageRecords: [],
        }],
        isPending: false,
        isError: false,
    }),
    usePlatformAgentsQuery: () => ({ data: [{ id: 'org-agent', name: '组织 Agent', description: '组织共享能力', instruction: '只读指令', version: '2.0.0', scopeType: 'PUBLIC' }], isPending: false, isError: false }),
    useAgentDetailQuery: (agentId?: string) => ({
        data: !agentId || sourceState.detailError || sourceState.detailPending ? undefined : {
            id: agentId,
            name: agentId === 'agent-1' ? '测试 Agent' : agentId === 'agent-2' ? '第二 Agent' : agentId === 'org-agent' ? '组织 Agent' : '他人 Agent',
            description: '完整来源说明',
            instruction: agentId === 'agent-1' ? '请生成结构化测试用例' : agentId === 'agent-2' ? '第二 Agent 指令' : '只读指令',
            version: agentId === 'agent-1' ? '1.2.0' : '2.0.0',
        },
        isPending: sourceState.detailPending, isError: sourceState.detailError, refetch: vi.fn(),
    }),
    useAgentSkillsQuery: (agentId?: string) => ({
        data: sourceState.skillsError || sourceState.skillsPending ? undefined : agentId === 'agent-1'
            ? [
                { agentId: 'agent-1', skillId: 'skill-1', skillKey: 'prd-review', skillName: 'PRD 评审', sortOrder: 0, enabled: true },
                { agentId: 'agent-1', skillId: 'skill-legacy', skillKey: 'legacy-skill', skillName: '历史 Skill', sortOrder: 1, enabled: true },
                { agentId: 'agent-1', skillId: 'disabled-skill', skillKey: 'disabled', skillName: '已禁用 Skill', sortOrder: 2, enabled: false },
            ]
            : agentId === 'agent-2'
                ? [{ agentId: 'agent-2', skillId: 'skill-2', skillKey: 'test-case', skillName: '测试用例生成', sortOrder: 0, enabled: true }]
                : agentId ? [] : undefined,
        isPending: sourceState.skillsPending,
        isError: sourceState.skillsError,
        refetch: vi.fn(),
    }),
    useCreateAgentMutation: () => ({ mutateAsync: agentApiMocks.create, isPending: false }),
    useAgentSkillOptionsQuery: () => ({
        data: [
            { id: 'skill-1', skillKey: 'prd-review', name: 'prd-review', displayName: 'PRD 评审' },
            { id: 'skill-2', skillKey: 'test-case', name: 'test-case', displayName: '测试用例生成' },
        ],
        isPending: false,
        isError: false,
    }),
    usePatchAgentMutation: () => ({ mutateAsync: agentApiMocks.patch, isPending: false }),
}));

function openLibraryAgentImport(name: string) {
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    fireEvent.click(screen.getByRole('button', { name: '添加 Agent' }));
    const dialog = screen.getByRole('dialog');
    const source = within(dialog).getByRole('option', { name }) as HTMLOptionElement;
    fireEvent.change(within(dialog).getByLabelText('从 Agent 库导入'), { target: { value: source.value } });
}

async function addLibraryAgent(name: string) {
    fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
    openLibraryAgentImport(name);
    await waitFor(() => expect((screen.getByRole('button', { name: '保存 Agent 配置' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '保存 Agent 配置' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
}

describe('Workflow editor creation shell', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        workflowApiMocks.detail = undefined;
        Object.assign(sourceState, { detailError: false, skillsError: false, detailPending: false, skillsPending: false });
        currentUserMock.user = { username: 'Admin', user_key: 'admin', roles: ['SYSTEM_ADMIN'], is_super_admin: true };
    });

    it('shows skeleton until existing configuration arrives, keeps data during refresh, and supports retry', async () => {
        const page = <MemoryRouter initialEntries={['/workflows/loading-flow']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>;
        const view = render(page);
        expect(screen.getByRole('status', { name: '正在加载 Workflow 配置' })).toBeTruthy();
        expect(screen.queryByText('草稿')).toBeNull();
        expect(screen.queryByLabelText('名称')).toBeNull();
        workflowPendingState.error = true;
        view.rerender(<MemoryRouter initialEntries={['/workflows/loading-flow']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        expect(screen.queryByRole('status', { name: '正在加载 Workflow 配置' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '重新加载' }));
        expect(workflowApiMocks.refetch).toHaveBeenCalledTimes(1);
        workflowPendingState.error = false;
        workflowApiMocks.detail = { id: 'loading-flow', name: '真实流程', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'PUBLISHED', currentVersion: 'v1.0.0', graph: { schemaVersion: 2, nodes: [], edges: [] } };
        view.rerender(<MemoryRouter initialEntries={['/workflows/loading-flow']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        await screen.findByRole('heading', { name: '真实流程' });
        expect(screen.queryByText('草稿')).toBeNull();
        workflowPendingState.fetching = true;
        view.rerender(<MemoryRouter initialEntries={['/workflows/loading-flow']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        expect(screen.getByRole('heading', { name: '真实流程' })).toBeTruthy();
        expect(screen.queryByRole('status', { name: '正在加载 Workflow 配置' })).toBeNull();
    });

    it('keeps new workflows at personal scope', () => {
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );
        const scopeSelect = screen.getByLabelText('级别') as HTMLSelectElement;
        expect(scopeSelect.closest('label')).toBeNull();
        expect(scopeSelect.disabled).toBe(true);
        expect(screen.getByLabelText('如需升级组织级请联系管理员')).toBeTruthy();
        fireEvent.change(scopeSelect, { target: { value: 'ORGANIZATION' } });
        expect(scopeSelect.value).toBe('PERSONAL');
    });

    it('keeps save draft visible while editing a node and focuses the Workflow name when it is missing', async () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        expect(screen.getByRole('button', { name: '保存草稿' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '保留节点名称' } });
        fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));

        const field = screen.getByLabelText('名称');
        await waitFor(() => expect(document.activeElement).toBe(field));
        expect(screen.getByRole('alert').textContent).toBe('请输入名称');
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('保留节点名称');
    });

    it('saves an empty new graph as a draft without requiring a binding or publishing it', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'draft-empty', status: 'DRAFT' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/new" element={<WorkflowEditorPage />} /><Route path="/workflows/draft-empty" element={<div>新建草稿编辑页</div>} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '  待编排流程  ' } });
        fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));

        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        expect(workflowApiMocks.create).toHaveBeenCalledWith(expect.objectContaining({ name: '待编排流程', scopeType: 'PERSONAL', graph: expect.objectContaining({ nodes: [], edges: [] }) }));
        expect(await screen.findByText('新建草稿编辑页')).toBeTruthy();
        expect(screen.queryByText('Workflow 列表页')).toBeNull();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(showNotification).toHaveBeenCalledWith({ type: 'success', message: 'Workflow 已保存为草稿' });
    });

    it('saves unfinished nodes with their capabilities and individual output requirements as a draft', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'draft-config', status: 'DRAFT' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/new" element={<WorkflowEditorPage />} /><Route path="/workflows/draft-config" element={<div>配置草稿编辑页</div>} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '未完善的配置流程' } });
        await addLibraryAgent('测试 Agent');
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '   ' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.change(screen.getByLabelText('节点 Skills'), { target: { value: 'skill-1' } });
        fireEvent.change(screen.getByLabelText('产物名称 1'), { target: { value: '需求说明' } });
        fireEvent.change(screen.getByLabelText('产物规则 1'), { target: { value: '保留章节与交付要求' } });
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 2'), { target: { value: 'FILE' } });
        fireEvent.change(screen.getByLabelText('产物名称 2'), { target: { value: '评审记录' } });
        fireEvent.change(screen.getByLabelText('产物规则 2'), { target: { value: '记录待补充事项' } });
        fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));

        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const payload = workflowApiMocks.create.mock.calls[0][0];
        expect(payload.graph.nodes).toHaveLength(1);
        expect(payload.graph.nodes[0]).toMatchObject({
            name: '   ',
            capabilities: {
                skills: [{ skillId: 'skill-1' }],
                agents: [{ sourceAgentId: 'agent-1', instruction: '请生成结构化测试用例' }],
            },
            outputs: [
                { name: '需求说明', instructions: '保留章节与交付要求' },
                { type: 'FILE', name: '评审记录', instructions: '记录待补充事项' },
            ],
        });
        expect(await screen.findByText('配置草稿编辑页')).toBeTruthy();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it('keeps a failed new draft on the editor with its changes available for retry', async () => {
        workflowApiMocks.create.mockRejectedValueOnce(new Error('草稿保存失败，请重试')).mockResolvedValue({ id: 'draft-retry', status: 'DRAFT' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/new" element={<WorkflowEditorPage />} /><Route path="/workflows/draft-retry" element={<div>重试后的草稿编辑页</div>} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '待保存的流程' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '待补充的节点' } });
        fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));

        expect(await screen.findByText('草稿保存失败，请重试')).toBeTruthy();
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('待补充的节点');
        expect(screen.queryByText('重试后的草稿编辑页')).toBeNull();
        expect((screen.getByRole('button', { name: '保存草稿' }) as HTMLButtonElement).disabled).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(2));
        expect(workflowApiMocks.create.mock.calls[1][0]).toEqual(workflowApiMocks.create.mock.calls[0][0]);
        expect(workflowApiMocks.create.mock.calls[1][0].graph.nodes[0].outputs).toEqual([expect.objectContaining({ type: 'FILE' })]);
        expect(await screen.findByText('重试后的草稿编辑页')).toBeTruthy();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
    });

    it.each(['create', 'update', 'publish', 'delete', 'fetching'] as const)('disables new draft saving and publishing while %s is pending', (pending) => {
        workflowPendingState[pending] = true;
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        const save = screen.getByRole('button', { name: '保存草稿' }) as HTMLButtonElement;
        const publish = screen.getByRole('button', { name: '发布' }) as HTMLButtonElement;
        expect(save.disabled).toBe(true);
        expect(publish.disabled).toBe(true);
        fireEvent.click(save);
        fireEvent.click(publish);
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('returns missing Workflow name validation to the flow field without treating a node name as the flow name', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'named-workflow', status: 'DRAFT' });
        workflowApiMocks.publish.mockResolvedValue({ id: 'named-workflow', status: 'PUBLISHED' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);

        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '执行节点名称' } });
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));
        fireEvent.change(screen.getByLabelText('节点指令'), { target: { value: '保留节点指令' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.change(screen.getByLabelText('节点 Skills'), { target: { value: 'skill-1' } });
        fireEvent.change(screen.getByLabelText('产物名称 1'), { target: { value: '需求说明' } });
        fireEvent.change(screen.getByLabelText('产物规则 1'), { target: { value: '保留独立产物规则' } });
        fireEvent.click(screen.getByRole('button', { name: '发布' }));

        const nameField = screen.getByLabelText('名称') as HTMLInputElement;
        await waitFor(() => expect(document.activeElement).toBe(nameField));
        const alert = screen.getByRole('alert');
        expect(alert.textContent).toBe('请输入名称');
        expect(nameField.getAttribute('aria-invalid')).toBe('true');
        expect(nameField.getAttribute('aria-describedby')?.split(' ')).toContain(alert.id);
        expect(screen.queryByLabelText('节点名称')).toBeNull();
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();

        fireEvent.change(nameField, { target: { value: '需求处理流程' } });
        expect(screen.queryByRole('alert')).toBeNull();
        expect(nameField.getAttribute('aria-invalid')).not.toBe('true');
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('执行节点名称');
        fireEvent.click(screen.getByRole('button', { name: '设置' }));
        expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('需求处理流程');
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('节点 Skills') as HTMLSelectElement).value).toBe('skill-1');
        expect((screen.getByLabelText('产物名称 1') as HTMLInputElement).value).toBe('需求说明');
        expect((screen.getByLabelText('产物规则 1') as HTMLTextAreaElement).value).toBe('保留独立产物规则');
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        expect(screen.getByText('发布前校验已通过')).toBeTruthy();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));
        await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalledTimes(1));
        expect(workflowApiMocks.create.mock.calls[0][0]).toMatchObject({
            name: '需求处理流程',
            graph: { nodes: [{ name: '执行节点名称', instruction: '保留节点指令', capabilities: { skills: [{ skillId: 'skill-1' }] }, outputs: [{ name: '需求说明', instructions: '保留独立产物规则' }] }] },
        });
    });

    it('focuses the Workflow name field when an existing flow name is cleared before saving', async () => {
        workflowApiMocks.detail = {
            id: 'workflow-name', name: '已有流程', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'DRAFT', isOwned: true,
            graph: { schemaVersion: 2, nodes: [{ id: 'node-1', type: 'agent', name: '已有节点', description: '', position: { x: 100, y: 80 }, capabilities: { skills: [], agents: [] } }], edges: [] },
        };
        render(<MemoryRouter initialEntries={['/workflows/workflow-name']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '设置' }));
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '   ' } });
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));

        const field = screen.getByLabelText('名称');
        await waitFor(() => expect(document.activeElement).toBe(field));
        expect(screen.getByRole('alert').textContent).toBe('请输入名称');
        expect(field.getAttribute('aria-invalid')).toBe('true');
        expect(screen.queryByLabelText('节点名称')).toBeNull();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        expect(screen.queryByText('Workflow 列表页')).toBeNull();
    });

    it('closes the leave dialog and returns to the missing flow name instead of saving or navigating', async () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '已填写节点名称' } });
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));

        const field = screen.getByLabelText('名称');
        await waitFor(() => expect(document.activeElement).toBe(field));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(screen.getByRole('alert').textContent).toBe('请输入名称');
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(screen.queryByText('Workflow 列表页')).toBeNull();
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('已填写节点名称');
    });

    it('reports a missing node name independently when the Workflow name is already filled', () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '有效流程名称' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '   ' } });
        fireEvent.click(screen.getByRole('button', { name: '发布' }));

        expect(screen.getByText('请完善节点“未命名节点”：请填写节点名称')).toBeTruthy();
        expect(screen.queryByText('请输入名称')).toBeNull();
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '设置' }));
        expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('有效流程名称');
    });

    it('saves an inline Agent node only in Workflow without creating an AgentHub Agent', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-new', status: 'DRAFT' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '内联 Agent 流程' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        const inspectorHeader = screen.getByTestId('workflow-inspector-header');
        expect(within(inspectorHeader).getAllByRole('button').map((button) => button.textContent)).toEqual(['删除节点']);
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '新建测试 Agent' } });
        fireEvent.change(screen.getByLabelText('节点说明'), { target: { value: '为需求生成测试方案' } });
        expect(screen.queryByRole('heading', { name: '这个 Agent 是做什么的' })).toBeNull();
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));
        fireEvent.change(screen.getByLabelText('节点指令'), { target: { value: '生成测试方案' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.change(screen.getByLabelText('节点 Skills'), { target: { value: 'skill-1' } });

        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalled());
        expect(workflowApiMocks.create.mock.calls[0][0].graph.nodes).toEqual([expect.objectContaining({ id: 'agent-1', name: '新建测试 Agent', description: '为需求生成测试方案', instruction: '生成测试方案', capabilities: { skills: [expect.objectContaining({ skillId: 'skill-1' })], agents: [] } })]);
        expect(workflowApiMocks.create.mock.calls[0][0].graph.nodes[0].agentId).toBeUndefined();
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it('publishes an inline Agent node without creating or updating AgentHub', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-inline', status: 'DRAFT' });
        workflowApiMocks.publish.mockResolvedValue({ id: 'workflow-inline', status: 'PUBLISHED' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '内联 Agent 发布' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));
        fireEvent.change(screen.getByLabelText('节点指令'), { target: { value: '分析需求' } });
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));

        await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalled());
        expect(workflowApiMocks.create.mock.calls[0][0].graph.nodes[0]).toEqual(expect.objectContaining({ instruction: '分析需求' }));
        expect(workflowApiMocks.create.mock.calls[0][0].graph.nodes[0].agentId).toBeUndefined();
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
        expect(await screen.findByText('Workflow 列表页')).toBeTruthy();
    });

    it('only offers serial execution and human check nodes in this release', () => { render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage/>}/></Routes></MemoryRouter>);expect(screen.queryByRole('button',{name:'添加 条件判断 节点'})).toBeNull();expect(screen.getByText('本期仅支持串行流程，按顺序添加节点')).toBeTruthy();});

    it('prompts before leaving with unsaved edits', () => {
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '未保存 Workflow' } });
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));

        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByText('返回 Workflow 列表前，是否保存当前修改？')).toBeTruthy();
        fireEvent.click(within(dialog).getByRole('button', { name: '取消' }));
        expect(screen.queryByRole('dialog')).toBeNull();

        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '放弃' }));
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('allows V2 node configuration with no instruction or Agent', async () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '纯配置流程' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        expect(screen.getAllByRole('tab').map(tab => tab.textContent)).toEqual(['基本信息', '指令', '能力配置', '使用记录']);
        expect(screen.queryByLabelText('引用 Agent')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('removes only the chosen Agent while retaining node Skills', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-new', status: 'DRAFT' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '独立移除 Agent' } });
        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.change(screen.getByLabelText('节点 Skills'), { target: { value: 'skill-2' } });
        fireEvent.click(screen.getByRole('button', { name: '删除 Agent 测试 Agent' }));
        expect(screen.getByText('暂无 Agent')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalled());
        const node = workflowApiMocks.create.mock.calls[0][0].graph.nodes[0];
        expect(node.capabilities.agents).toEqual([]);
        expect(node.capabilities.skills).toEqual([expect.objectContaining({ skillId: 'skill-2' })]);
        expect(node.agentId).toBeUndefined();
    });

    it('inserts task, node, and requirement variables into an Agent instruction', () => {
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));

        expect((screen.getByLabelText('节点指令') as HTMLTextAreaElement).rows).toBe(8);
        expect(screen.getByText('任务变量')).toBeTruthy();
        expect(screen.getByText('节点变量')).toBeTruthy();
        expect(screen.getByText('需求变量')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '插入任务名称变量' }));
        fireEvent.click(screen.getByRole('button', { name: '插入任务负责人变量' }));
        fireEvent.click(screen.getByRole('button', { name: '插入节点状态变量' }));
        fireEvent.click(screen.getByRole('button', { name: '插入需求描述变量' }));
        fireEvent.click(screen.getByRole('button', { name: '插入需求优先级变量' }));

        expect((screen.getByLabelText('节点指令') as HTMLTextAreaElement).value).toBe(
            '{{task.title}}\n{{task.assigneeName}}\n{{node.status}}\n{{requirement.description}}\n{{requirement.priority}}',
        );
    });

    it('keeps Agent data passing automatic without exposing mapping fields', async () => {
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));

        expect(screen.getByLabelText('节点 Skills')).toBeTruthy();
        expect(screen.queryByRole('link', { name: '去 SkillHub 新建' })).toBeNull();
        expect(screen.queryByText('默认自动传递')).toBeNull();
        expect(screen.queryByRole('button', { name: '自定义数据映射' })).toBeNull();
        expect(screen.queryByLabelText('输入映射')).toBeNull();
        expect(screen.queryByLabelText('输出名称')).toBeNull();
        expect(screen.getByRole('button', { name: '保存草稿' })).toBeTruthy();

        fireEvent.click(document.querySelector('.react-flow__pane')!);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '自动传递流程' } });
        expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('自动传递流程');
    });

    it('configures a fixed form artifact after choosing a review node', async () => {
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'REVIEW' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));

        expect(screen.getByLabelText('表单标题')).toBeTruthy();
        expect(screen.getByLabelText('修改对象')).toBeTruthy();
        expect(screen.getByLabelText('添加已有字段')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '取消' }));

        fireEvent.click(document.querySelector('.react-flow__pane')!);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '补充信息流程' } });
        expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('补充信息流程');
    });

    it('edits one type per output and adds independent rows instead of a node-level multi-select', () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect(screen.queryByLabelText('产物类型', { exact: true })).toBeNull();
        const firstType = screen.getByLabelText('产物类型 1') as HTMLSelectElement;
        expect(firstType.multiple).toBe(false);
        fireEvent.change(firstType, { target: { value: 'JSON' } });
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('JSON');
        expect((screen.getByLabelText('产物类型 2') as HTMLSelectElement).value).toBe('FILE');
        expect(screen.getAllByRole('article', { name: /^产物 \d+$/ })).toHaveLength(2);
    });

    it('saves duplicate-type output rows with independent names and rules and restores them after loading', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'multi-output', status: 'DRAFT' });
        const view = render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '多产物流程' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.change(screen.getByLabelText('产物类型 1'), { target: { value: 'JSON' } });
        fireEvent.change(screen.getByLabelText('产物名称 1'), { target: { value: '审查结论' } });
        fireEvent.change(screen.getByLabelText('产物规则 1'), { target: { value: '返回摘要' } });
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 2'), { target: { value: 'JSON' } });
        fireEvent.change(screen.getByLabelText('产物名称 2'), { target: { value: '执行明细' } });
        fireEvent.change(screen.getByLabelText('产物规则 2'), { target: { value: '返回各项检查结果' } });
        fireEvent.click(within(screen.getByRole('article', { name: '产物 2' })).getByRole('button', { name: /配置 JSON 对象 产物/ }));
        const outputAdvanced = within(screen.getByRole('dialog')).getByText('高级设置', { selector: 'summary' }).closest('details')!;
        expect(outputAdvanced.hasAttribute('open')).toBe(false);
        fireEvent.click(within(screen.getByRole('dialog')).getByText('高级设置', { selector: 'summary' }));
        fireEvent.click(screen.getByRole('switch', { name: '必须返回' }));
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 3'), { target: { value: 'FILE' } });
        fireEvent.change(screen.getByLabelText('产物名称 3'), { target: { value: '交互原型' } });
        fireEvent.change(screen.getByLabelText('产物规则 3'), { target: { value: '展示关键交互流程' } });
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByText('高级设置', { selector: 'summary' }));
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: 'PRD已确认，开始识别协作方' } });
        fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('产物名称 1') as HTMLInputElement).value).toBe('审查结论');
        expect((screen.getByLabelText('产物规则 2') as HTMLTextAreaElement).value).toBe('返回各项检查结果');
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const saved = workflowApiMocks.create.mock.calls[0][0];
        expect(saved.graph.nodes[0]).toMatchObject({ outputTypes: ['JSON', 'FILE'], outputType: 'JSON' });
        const outputs = saved.graph.nodes[0].outputs;
        expect(outputs).toEqual([
            expect.objectContaining({ type: 'JSON', name: '审查结论', instructions: '返回摘要', jsonSchema: expect.objectContaining({ required: ['summary'] }) }),
            expect.objectContaining({ type: 'JSON', name: '执行明细', instructions: '返回各项检查结果', required: true }),
            expect.objectContaining({ type: 'FILE', name: '交互原型', instructions: '展示关键交互流程' }),
        ]);
        expect(new Set(outputs.map((output: { id: string }) => output.id)).size).toBe(3);
        expect(outputPresentation(outputs[2])).toBe('FILE');
        expect(saved.graph.nodes[0].stepGate).toEqual({ mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: 'PRD已确认，开始识别协作方' });
        view.unmount();
        workflowApiMocks.detail = { ...saved, id: 'multi-output', status: 'DRAFT', isOwned: true };
        render(<MemoryRouter initialEntries={['/workflows/multi-output']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('JSON');
        expect((screen.getByLabelText('产物类型 2') as HTMLSelectElement).value).toBe('JSON');
        expect((screen.getByLabelText('产物名称 1') as HTMLInputElement).value).toBe('审查结论');
        expect((screen.getByLabelText('产物规则 1') as HTMLTextAreaElement).value).toBe('返回摘要');
        expect((screen.getByLabelText('产物名称 2') as HTMLInputElement).value).toBe('执行明细');
        expect((screen.getByLabelText('产物规则 2') as HTMLTextAreaElement).value).toBe('返回各项检查结果');
        expect((screen.getByLabelText('产物类型 3') as HTMLSelectElement).value).toBe('FILE');
    });

    it('saves and reloads duplicate file and link outputs with independent format, address rules and required flags', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'file-link-output', status: 'DRAFT' });
        const view = render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '文件链接交付流程' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.change(screen.getByLabelText('产物类型 1'), { target: { value: 'FILE' } });
        fireEvent.change(screen.getByLabelText('产物名称 1'), { target: { value: '需求文档' } });
        fireEvent.change(screen.getByLabelText('产物规则 1'), { target: { value: '包含验收条件' } });
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 2'), { target: { value: 'FILE' } });
        fireEvent.change(screen.getByLabelText('产物名称 2'), { target: { value: '评审文档' } });
        fireEvent.click(screen.getByRole('switch', { name: '必须交付 2' }));
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 3'), { target: { value: 'FILE' } });
        fireEvent.change(screen.getByLabelText('产物名称 3'), { target: { value: '原型链接' } });
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 4'), { target: { value: 'FILE' } });
        fireEvent.change(screen.getByLabelText('产物名称 4'), { target: { value: '代码仓库' } });
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const saved = JSON.parse(JSON.stringify(workflowApiMocks.create.mock.calls[0][0]));
        expect(saved.graph.nodes[0]).toMatchObject({ nodeCategory: 'EXECUTION', outputType: 'FILE', outputTypes: ['FILE'], outputName: '需求文档', outputs: [
            expect.objectContaining({ type: 'FILE', name: '需求文档', instructions: '包含验收条件' }),
            expect.objectContaining({ type: 'FILE', name: '评审文档', required: true }),
            expect.objectContaining({ type: 'FILE', name: '原型链接' }),
            expect.objectContaining({ type: 'FILE', name: '代码仓库' }),
        ] });
        expect(new Set(saved.graph.nodes[0].outputs.map((output: { id: string }) => output.id)).size).toBe(4);
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        view.unmount();
        workflowApiMocks.detail = { ...saved, id: 'file-link-output', status: 'DRAFT', isOwned: true };
        render(<MemoryRouter initialEntries={['/workflows/file-link-output']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByRole('switch', { name: '必须交付 2' }) as HTMLInputElement).checked).toBe(true);
    });

    it('keeps the form title input focused while its value changes', () => {
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'REVIEW' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        const keyInput = screen.getByLabelText('表单标题') as HTMLInputElement;
        keyInput.focus();

        for (const value of ['s', 'su', 'sup']) {
            fireEvent.change(keyInput, { target: { value } });
            expect(screen.getByLabelText('表单标题')).toBe(keyInput);
            expect(document.activeElement).toBe(keyInput);
            expect(keyInput.value).toBe(value);
        }
    });

    it('allows removing the last form field while the Workflow remains a draft', async () => {
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'REVIEW' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.click(screen.getByRole('button', { name: '删除字段 标题' }));

        expect(screen.queryByRole('button', { name: '删除字段 标题' })).toBeNull();
    });

    it('saves independent field AI settings and mappings without preview values', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'field-form', status: 'DRAFT' });
        const view = render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '字段表单流程' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'REVIEW' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：标题' }));
        fireEvent.change(screen.getByLabelText('添加已有字段'), { target: { value: 'priority' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalled());
        const payload = workflowApiMocks.create.mock.calls[0][0];
        expect(payload.graph.nodes[0].outputSchema).toMatchObject({ mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM', fields: [{ key: 'title', targetField: 'title', aiSuggestions: true }, { key: 'priority', targetField: 'priority', aiSuggestions: false }] });
        view.unmount();
    });

    it('keeps workflow deletion in the detail header with a confirmation', async () => {
        workflowApiMocks.detail = {
            id: 'workflow-1', name: '待删除 Workflow', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'DRAFT', owner: 'Hankin',
            nodeCount: 0, callCount: 0, favoriteCount: 0, isOwned: true, isFavorited: false,
            graph: { nodes: [], edges: [] }, createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
        };
        workflowApiMocks.delete.mockResolvedValue({ id: 'workflow-1' });
        render(
            <MemoryRouter initialEntries={['/workflows/workflow-1']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        const scopeSelect = await screen.findByLabelText('级别') as HTMLSelectElement;
        expect(scopeSelect.disabled).toBe(false);
        fireEvent.change(scopeSelect, { target: { value: 'ORGANIZATION' } });
        expect(scopeSelect.value).toBe('ORGANIZATION');
        fireEvent.click(await screen.findByRole('button', { name: '删除 Workflow' }));
        expect(within(screen.getByRole('dialog')).getByText('确认删除“待删除 Workflow”？删除后将解除已发布的流程绑定。')).toBeTruthy();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '删除' }));
        await waitFor(() => expect(workflowApiMocks.delete).toHaveBeenCalledWith('workflow-1'));
    });

    it('does not show the copy action on a shared workflow detail page', async () => {
        workflowApiMocks.detail = {
            id: 'workflow-1', name: '组织流程', description: '说明', scopeType: 'ORGANIZATION', scene: '需求设计', status: 'PUBLISHED', owner: 'Other',
            nodeCount: 1, callCount: 0, favoriteCount: 0, isOwned: false, isFavorited: false,
            graph: { nodes: [{ id: 'agent-1', type: 'agent', name: 'Agent', description: '', position: { x: 12, y: 34 }, instruction: '执行' }], edges: [] },
            createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
        };
        render(<MemoryRouter initialEntries={['/workflows/workflow-1']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        expect(screen.getByRole('button', { name: '删除 Workflow' })).toBeTruthy();
        expect(await screen.findByLabelText('名称')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '复制为我的 Workflow' })).toBeNull();
        expect((screen.getByLabelText('级别') as HTMLSelectElement).value).toBe('ORGANIZATION');
        expect(screen.getByTestId('workflow-node-agent')).toBeTruthy();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
    });

    it('shows member selection when human check uses a specified reviewer', () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '添加 人工 Check 节点' }));
        fireEvent.change(screen.getByLabelText('检查人'), { target: { value: 'SPECIFIED_USER' } });
        expect(screen.getByLabelText('指定成员')).toBeTruthy();
        fireEvent.change(screen.getByLabelText('搜索并选择检查成员'), { target: { value: 'user-2' } });
        expect((screen.getByLabelText('搜索并选择检查成员') as HTMLSelectElement).value).toBe('user-2');
    });

    it('shows explicit system boundaries and blocks publishing an incomplete graph', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-1' });
        workflowApiMocks.update.mockResolvedValue({ id: 'workflow-1' });
        workflowApiMocks.publish.mockResolvedValue({ id: 'workflow-1', status: 'PUBLISHED', currentVersion: 'v1.0.0', binding: '产品需求流程 → 测试设计' });
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        expect(screen.getByRole('heading', { name: '新建 Workflow' })).toBeTruthy();
        const palette = screen.getByRole('complementary', { name: '节点面板' });
        expect(within(palette).getByText('节点类型')).toBeTruthy();
        expect(within(palette).getAllByRole('button').map(button => button.getAttribute('aria-label'))).toEqual(['添加 业务节点 节点', '添加 人工 Check 节点']);
        expect(within(palette).queryByText('现有 Agent')).toBeNull();
        expect(within(palette).queryByLabelText('搜索 Agent')).toBeNull();
        expect(within(palette).queryByText('测试 Agent')).toBeNull();
        const scopeSelect = screen.getByLabelText('级别') as HTMLSelectElement;
        expect(scopeSelect.value).toBe('PERSONAL');
        expect(scopeSelect.disabled).toBe(true);
        expect(screen.getByLabelText('使用场景')).toBeTruthy();
        expect(screen.getByLabelText('描述')).toBeTruthy();
        expect(screen.getByTestId('workflow-node-start')).toBeTruthy();
        expect(screen.getByTestId('workflow-node-end')).toBeTruthy();
        expect((screen.getByRole('button', { name: '智能排版' }) as HTMLButtonElement).disabled).toBe(true);

        await addLibraryAgent('测试 Agent');
        expect(document.querySelector('.react-flow')).toBeTruthy();
        expect(screen.getByTestId('workflow-node-agent').textContent).toContain('执行节点');
        expect(screen.getAllByRole('tab').map(tab => tab.textContent)).toEqual(['基本信息', '指令', '能力配置', '使用记录']);
        const inspectorHeader = screen.getByTestId('workflow-inspector-header');
        expect(within(inspectorHeader).getAllByRole('button').map(button => button.textContent)).toEqual(['删除节点']);
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));
        expect((screen.getByLabelText('节点指令') as HTMLTextAreaElement).disabled).toBe(false);
        expect((screen.getByLabelText('节点指令') as HTMLTextAreaElement).value).toBe('');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect(screen.getByRole('button', { name: '编辑 Agent 测试 Agent' })).toBeTruthy();
        expect((screen.getByLabelText('节点 Skills') as HTMLSelectElement).disabled).toBe(false);

        fireEvent.click(screen.getByRole('button', { name: '添加 人工 Check 节点' }));
        expect(screen.getByLabelText('检查人')).toBeTruthy();
        expect(screen.getByLabelText('检查指令')).toBeTruthy();
        expect(screen.queryByLabelText('处理时限')).toBeNull();

        fireEvent.click(screen.getByRole('tab', { name: '高级配置' }));
        expect(screen.getByLabelText('处理时限')).toBeTruthy();
        expect(screen.getByLabelText('超时后')).toBeTruthy();

        expect(screen.getByTestId('workflow-node-agent')).toBeTruthy();
        expect(screen.getByTestId('workflow-node-human-check')).toBeTruthy();
        expect(screen.getByRole('heading', { name: '人工 Check' })).toBeTruthy();

        const layoutButton = screen.getByRole('button', { name: '智能排版' }) as HTMLButtonElement;
        expect(layoutButton.disabled).toBe(false);
        fireEvent.click(layoutButton);

        fireEvent.click(document.querySelector('.react-flow__pane')!);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '测试流程' } });
        expect(screen.getByRole('button', { name: '保存草稿' })).toBeTruthy();

        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        expect(screen.getByText(/请完善节点/)).toBeTruthy();
        expect(screen.queryByText('发布前校验已通过')).toBeNull();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
    });

    it('publishes a valid single-Agent Workflow without requiring a target node', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-1' });
        workflowApiMocks.publish.mockResolvedValue({ id: 'workflow-1', status: 'PUBLISHED', currentVersion: 'v1.0.0', binding: '产品需求流程 → 测试设计' });
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes>
                    <Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} />
                    <Route path="/workflows" element={<div>Workflow 列表页</div>} />
                </Routes>
            </MemoryRouter>,
        );

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '测试流程' } });
        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        expect(screen.getByText('发布前校验已通过')).toBeTruthy();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));
        await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalledWith({ workflowId: 'workflow-1', payload: {} }));
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
        expect(await screen.findByText('Workflow 列表页')).toBeTruthy();
        expect(showNotification).toHaveBeenCalledWith({ type: 'success', message: 'Workflow 发布成功' });
        expect(screen.queryByText('返回 Workflow 列表前，是否保存当前修改？')).toBeNull();
    });

    it('publishes a referenced Agent with editable output settings without updating AgentHub', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-1' });
        workflowApiMocks.publish.mockResolvedValue({ id: 'workflow-1', status: 'PUBLISHED' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '引用 Agent 的流程' } });
        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));
        expect((screen.getByLabelText('节点指令') as HTMLTextAreaElement).disabled).toBe(false);
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('节点 Skills') as HTMLSelectElement).disabled).toBe(false);
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'REVIEW' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单标题') as HTMLInputElement).disabled).toBe(false);
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '补充材料' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));

        await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalled());
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(workflowApiMocks.create.mock.calls[0][0].graph.nodes[0]).toEqual(expect.objectContaining({ instruction: '', capabilities: { skills: [], agents: [expect.objectContaining({ sourceAgentId: 'agent-1', sourceAgentVersion: '1.2.0', instruction: '请生成结构化测试用例' })] }, outputType: 'FORM', outputSchema: expect.objectContaining({ title: '补充材料' }) }));
        expect(await screen.findByText('Workflow 列表页')).toBeTruthy();
    });

    it('hides publish for an unchanged published workflow and shows template usage after an edit', async () => {
        workflowApiMocks.detail = {
            id: 'workflow-1', name: '已发布 Workflow', description: '', scopeType: 'PERSONAL', scene: '需求设计',
            status: 'PUBLISHED', owner: '我', nodeCount: 1, callCount: 0, favoriteCount: 0, currentVersion: 'v1.0.0', isOwned: true, isFavorited: false,
            binding: '产品需求流程 → 测试设计、质量审查',
            bindings: [
                { templateId: 'template-1', templateName: '产品需求流程', nodeId: 'node-1', nodeName: '测试设计', isDefault: true },
                { templateId: 'template-1', templateName: '产品需求流程', nodeId: 'node-2', nodeName: '质量审查', isDefault: true },
            ],
            graph: { nodes: [{ id: 'agent-1', type: 'agent', name: 'Agent · 测试', description: '', position: { x: 120, y: 80 }, instruction: '执行测试', inputMapping: 'request -> request', outputName: 'result', outputType: 'TEXT' }], edges: [] },
            createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
        };
        render(
            <MemoryRouter initialEntries={['/workflows/workflow-1']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        await waitFor(() => expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('已发布 Workflow'));
        const bindingText = '用于「产品需求流程」的「测试设计」节点；用于「产品需求流程」的「质量审查」节点';
        const bindingSummary = screen.getByText(bindingText);
        expect(bindingSummary.getAttribute('title')).toBeNull();
        expect(screen.queryByRole('tooltip')).toBeNull();
        fireEvent.mouseEnter(bindingSummary);
        expect(within(screen.getByRole('tooltip')).getAllByText('产品需求流程')).toHaveLength(1);
        expect(within(screen.getByRole('tooltip')).getAllByRole('listitem').map((item) => item.textContent)).toEqual(['测试设计', '质量审查']);
        fireEvent.mouseLeave(bindingSummary);
        expect(screen.queryByRole('tooltip')).toBeNull();
        fireEvent.focus(bindingSummary);
        expect(within(screen.getByRole('tooltip')).getAllByRole('listitem')).toHaveLength(2);
        fireEvent.blur(bindingSummary);
        expect(screen.queryByRole('button', { name: '发布' })).toBeNull();
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '已发布 Workflow 2' } });
        expect(screen.queryByRole('button', { name: '发布' })).toBeNull();
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '修改后的节点' } });
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        expect(screen.queryByLabelText('工作项流程 1')).toBeNull();
        expect(screen.queryByRole('button', { name: '移除测试设计' })).toBeNull();
        expect(screen.queryByLabelText('设为默认 Workflow')).toBeNull();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: 'Agent · 测试' } });
        expect(screen.queryByRole('button', { name: '发布' })).toBeNull();
        workflowApiMocks.update.mockResolvedValue({ id: 'workflow-1', status: 'DRAFT' });
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '更新节点配置' } });
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull());
        expect(screen.getByText('草稿')).toBeTruthy();
        expect(screen.getByRole('button', { name: '发布' })).toBeTruthy();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(workflowApiMocks.update.mock.calls[0][0].payload.graph.nodes[0].name).toBe('更新节点配置');
    });

    it('saves a description change on the detail page without leaving or publishing', async () => {
        workflowApiMocks.detail = {
            id: 'workflow-1', name: '已发布 Workflow', description: '原说明', scopeType: 'PERSONAL', scene: '需求设计',
            status: 'PUBLISHED', owner: '我', nodeCount: 1, callCount: 0, favoriteCount: 0, currentVersion: 'v1.0.0', isOwned: true, isFavorited: false,
            graph: { nodes: [{ id: 'agent-1', type: 'agent', name: 'Agent · 测试', description: '', position: { x: 120, y: 80 }, instruction: '执行测试', outputType: 'TEXT' }], edges: [] },
            createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
        };
        workflowApiMocks.update.mockResolvedValue({ id: 'workflow-1', status: 'PUBLISHED' }).mockRejectedValueOnce(new Error('保存失败，请重试'));
        render(
            <MemoryRouter initialEntries={['/workflows/workflow-1']}>
                <Routes>
                    <Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} />
                    <Route path="/workflows" element={<div>Workflow 列表页</div>} />
                </Routes>
            </MemoryRouter>,
        );

        await waitFor(() => expect((screen.getByLabelText('描述') as HTMLTextAreaElement).value).toBe('原说明'));
        expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull();
        fireEvent.change(screen.getByLabelText('描述'), { target: { value: '更新后的说明' } });
        expect(screen.queryByRole('button', { name: '发布' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        expect(await screen.findByText('保存失败，请重试')).toBeTruthy();
        expect(screen.getByRole('button', { name: '保存更新' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));

        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalledTimes(2));
        expect(workflowApiMocks.update).toHaveBeenLastCalledWith({ workflowId: 'workflow-1', payload: expect.objectContaining({ description: '更新后的说明' }) });
        await waitFor(() => expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull());
        expect(screen.queryByText('草稿')).toBeNull();
        expect(screen.getAllByText('v1.0.0').length).toBeGreaterThan(0);
        expect(screen.queryByRole('button', { name: '发布' })).toBeNull();
        expect(workflowApiMocks.update.mock.calls[1][0].payload.graph).toEqual({ ...(workflowApiMocks.detail as WorkflowDraft).graph, nodes: (workflowApiMocks.detail as WorkflowDraft).graph.nodes.map(normalizeFileOutputs) });
        expect(screen.queryByText('Workflow 列表页')).toBeNull();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(showNotification).toHaveBeenCalledWith({ type: 'success', message: '基本信息已保存' });
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        expect(screen.getByText('Workflow 列表页')).toBeTruthy();
        expect(screen.queryByText('返回 Workflow 列表前，是否保存当前修改？')).toBeNull();
    });

    it('allows a saved Agent reference missing from the local Agent list to reach publish validation', async () => {
        workflowApiMocks.detail = {
            id: 'workflow-1', name: '道德经 Workflow', description: '', scopeType: 'PERSONAL', scene: '需求设计',
            status: 'DRAFT', owner: '我', nodeCount: 1, callCount: 0, favoriteCount: 0, isOwned: true, isFavorited: false,
            graph: { nodes: [{ id: 'agent-1', type: 'agent', name: 'Agent · 道德经Agent', description: '', position: { x: 120, y: 80 }, agentId: 'agent-not-in-list', agentVersion: '0.0.1', instruction: '解读道德经', outputType: 'TEXT' }], edges: [] },
            createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
        };
        render(
            <MemoryRouter initialEntries={['/workflows/workflow-1']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        await waitFor(() => expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('道德经 Workflow'));
        fireEvent.click(screen.getByRole('button', { name: '发布' }));

        expect(screen.getByText('发布前校验已通过')).toBeTruthy();
        expect(screen.queryByText('请完善节点“Agent · 道德经Agent”：引用的 Agent 不可用')).toBeNull();
    });

    it('does not show a success notification when publishing fails', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-1' });
        workflowApiMocks.publish.mockRejectedValue(new Error('Agent 已删除'));
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '失败发布流程' } });
        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));

        expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'Agent 已删除');
        expect(showNotification).not.toHaveBeenCalled();
    });

    it('shows the node name and required action when the publish API rejects an empty instruction', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-1' });
        workflowApiMocks.publish.mockRejectedValue(new Error('agent node must configure instruction: node "agent-1" field "instruction"'));
        render(
            <MemoryRouter initialEntries={['/workflows/new']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '失败发布流程' } });
        await addLibraryAgent('测试 Agent');
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));

        expect(await screen.findByRole('alert')).toHaveProperty('textContent', '请完善节点“执行节点”：请在“指令”中填写执行要求');
        expect(screen.queryByText(/agent node must configure instruction/)).toBeNull();
    });

    it('keeps an imported organization Agent as a read-only library reference', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-import', status: 'DRAFT' });
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '节点内导入 Agent' } });
        await addLibraryAgent('组织 Agent');
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '独立节点名称' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑 Agent 组织 Agent' }));
        const dialog = screen.getByRole('dialog');
        expect((within(dialog).getByLabelText('Agent 名称') as HTMLInputElement).readOnly).toBe(true);
        fireEvent.click(within(dialog).getByRole('tab', { name: '指令' }));
        const instruction = within(dialog).getByLabelText('Agent 指令') as HTMLTextAreaElement;
        expect(instruction.readOnly).toBe(true);
        expect(instruction.value).toBe('只读指令');
        fireEvent.click(within(dialog).getByRole('button', { name: '保存 Agent 配置' }));
        expect(screen.getByRole('button', { name: '编辑 Agent 组织 Agent' })).toBeTruthy();
        expect(screen.getAllByTestId('workflow-node-agent')).toHaveLength(1);
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalled());
        expect(workflowApiMocks.create.mock.calls[0][0].graph.nodes).toEqual([expect.objectContaining({
            name: '独立节点名称',
            instruction: '',
            capabilities: { skills: [], agents: [expect.objectContaining({ name: '组织 Agent', instruction: '只读指令', sourceAgentId: 'org-agent', sourceAgentVersion: '2.0.0' })] },
        })]);
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it('cancels an unsaved Agent configuration without adding it to the node', async () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '添加 Agent' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('Agent 名称'), { target: { value: '取消的新 Agent' } });
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(screen.getByText('暂无 Agent')).toBeTruthy();
        expect(screen.queryByText('取消的新 Agent')).toBeNull();
    });

    it('closes a read-only imported Agent without changing its reference', async () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        await addLibraryAgent('他人 Agent');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑 Agent 他人 Agent' }));
        expect((within(screen.getByRole('dialog')).getByLabelText('Agent 名称') as HTMLInputElement).readOnly).toBe(true);
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(screen.getByRole('button', { name: '编辑 Agent 他人 Agent' })).toBeTruthy();
        expect(screen.queryByText('已改但取消')).toBeNull();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it('blocks saving an unavailable V1 Agent reference instead of using its historical copy', async () => {
        sourceState.detailError = true;
        workflowApiMocks.detail = { id: 'workflow-1', name: '历史配置', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'PUBLISHED', isOwned: true, graph: { nodes: [{ id: 'legacy', type: 'agent', name: '旧节点', description: '', position: { x: 0, y: 0 }, agentId: 'unavailable', agentVersion: '0.1', instruction: '历史指令', skillIds: ['missing-skill'] }], edges: [] } };
        render(<MemoryRouter initialEntries={['/workflows/workflow-1']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑 Agent 旧节点' }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByRole('alert').textContent).toContain('Agent 配置加载失败');
        expect((within(dialog).getByRole('button', { name: '保存 Agent 配置' }) as HTMLButtonElement).disabled).toBe(true);
        expect((within(dialog).getByLabelText('Agent 名称') as HTMLInputElement).readOnly).toBe(true);
    });

    it('restores a saved graph without exposing draft save action', async () => {
        workflowApiMocks.detail = {
            id: 'workflow-1',
            name: '已保存 Workflow',
            description: '重新进入仍保留拓扑',
            scopeType: 'PERSONAL',
            scene: '研发效能',
            status: 'DRAFT',
            owner: '我',
            nodeCount: 2,
            callCount: 0,
            favoriteCount: 0,
            isOwned: true,
            isFavorited: false,
            graph: {
                nodes: [
                    { id: 'agent-1', type: 'agent', name: 'Agent · 测试 Agent', description: '执行', position: { x: 120, y: 80 } },
                    { id: 'condition-2', type: 'condition', name: '条件判断', description: '判断', position: { x: 420, y: 80 } },
                ],
                edges: [{ id: 'agent-1-condition-2', source: 'agent-1', target: 'condition-2' }],
            },
            createdAt: '2026-09-20T08:00:00Z',
            updatedAt: '2026-09-20T08:00:00Z',
        };
        workflowApiMocks.update.mockResolvedValue(workflowApiMocks.detail);

        render(
            <MemoryRouter initialEntries={['/workflows/workflow-1']}>
                <Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes>
            </MemoryRouter>,
        );

        await waitFor(() => expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('已保存 Workflow'));
        expect(screen.getByTestId('workflow-node-agent')).toBeTruthy();

        fireEvent.click(screen.getByRole('button', { name: '智能排版' }));

        expect(screen.queryByRole('button', { name: '保存草稿' })).toBeNull();
    });

    it('filters Skills by name without dropping already selected Skills', () => {
        render(<MemoryRouter initialEntries={['/workflows/new']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));

        expect(screen.getAllByText('PRD 评审').length).toBeGreaterThan(0);
        const search = screen.getByRole('textbox', { name: '搜索 Skill 名称' });
        fireEvent.change(search, { target: { value: '测试用例生成' } });
        const select = screen.getByLabelText('节点 Skills') as HTMLSelectElement;
        expect([...select.options].map((option) => option.textContent)).toEqual(['测试用例生成']);
        expect(screen.getAllByText('test-case').length).toBeGreaterThan(0);
        expect(screen.queryByText('prd-review')).toBeNull();
        fireEvent.change(search, { target: { value: 'test-case' } });
        expect([...select.options].map((option) => option.textContent)).toEqual(['测试用例生成']);
        fireEvent.change(select, { target: { value: 'skill-2' } });
        fireEvent.change(search, { target: { value: '' } });
        expect([...select.selectedOptions].map((option) => option.value)).toEqual(['skill-2']);
        expect([...select.selectedOptions].map((option) => option.textContent)).toEqual(['测试用例生成']);
    });
});

import { createAbeeWorkflow, createScenarioForm, SCENARIO_CATALOG, SCENARIO_PROFILES } from './workflowScenario';
it('preserves the five-step scenario and same-format declarations in the publish payload', async () => {
    workflowApiMocks.create.mockResolvedValue({ id: 'workflow-abee', status: 'DRAFT' });
    workflowApiMocks.publish.mockResolvedValue({ id: 'workflow-abee', status: 'PUBLISHED' });
    const seed = { name: '需求方案设计', description: '', scene: '需求设计', creationMethod: 'TEMPLATE', graph: createAbeeWorkflow() };
    render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);
    fireEvent.click(screen.getByRole('button', { name: '发布' }));
    expect(screen.getByText('发布前校验已通过')).toBeTruthy();
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));
    await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalled());
    const nodes = workflowApiMocks.create.mock.calls[0][0].graph.nodes;
    expect(nodes).toHaveLength(5);
    expect(nodes[0].outputSchema.profile).toBe('ABEE_BASIC_INFO');
    expect(nodes[3].outputs.map((output: { id: string }) => output.id)).toEqual(['collaboration', 'collaboration_notes', 'review_pack']);
    expect(nodes[4].stepGate.action).toBe('COMPLETE_TASK');
    expect(nodes[4].outputs[0].reviewConfig.allowEmptyFinalSelection).toBe(true);
    expect(agentApiMocks.create).not.toHaveBeenCalled();
    expect(agentApiMocks.patch).not.toHaveBeenCalled();
});

it.each(['核对需求基本信息', '识别协作方'])('opens %s scenario field configuration in a dialog, keeping the inspector compact', (name) => {
    const seed = { name: '需求方案设计', description: '', scene: '需求设计', creationMethod: 'TEMPLATE', graph: createAbeeWorkflow() };
    render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
    const node = screen.getAllByTestId('workflow-node-agent').find(element => within(element).queryByText(name, { exact: true }))!;
    fireEvent.click(node);
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    expect(screen.getAllByRole('button', { name: '配置表单' })).toHaveLength(1);
    expect(screen.getByLabelText('产物类型 1')).toBeTruthy();
    expect(screen.queryByRole('article', { name: '步骤确认' })).toBeNull();
    expect(screen.queryByRole('button', { name: '配置提交动作' })).toBeNull();
    expect(screen.getByRole('button', { name: '校验输出示例' }).closest('details')!.hasAttribute('open')).toBe(false);
    expect(screen.queryByLabelText('表单标题')).toBeNull();
    expect(screen.queryByLabelText('字段 Key 1')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByLabelText('表单标题')).toBeTruthy();
    expect(within(dialog).getByRole('region', { name: '字段表单预览' })).toBeTruthy();
    expect((within(dialog).getByLabelText('修改对象') as HTMLSelectElement).disabled).toBe(true);
    fireEvent.click(within(dialog).getByRole('button', { name: '取消' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('button', { name: '配置表单' })).toBeTruthy();
});

describe('统一表单配置接入 Workflow 保存', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        workflowApiMocks.detail = undefined;
        Object.assign(sourceState, { detailError: false, skillsError: false, detailPending: false, skillsPending: false });
        currentUserMock.user = { username: 'Admin', user_key: 'admin', roles: ['SYSTEM_ADMIN'], is_super_admin: true };
    });

    it('表单和文档混合节点按条保留产物，表单字段仍共用统一入口', () => {
        const graph = createAbeeWorkflow();
        const seed = { name: '需求方案设计', description: '', scene: '需求设计', creationMethod: 'TEMPLATE', graph };
        render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        const node = screen.getAllByTestId('workflow-node-agent').find(element => within(element).queryByText('识别协作方', { exact: true }))!;
        fireEvent.click(node);
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect(screen.getAllByRole('button', { name: '配置表单' })).toHaveLength(1);
        expect(screen.getByLabelText('产物类型 1')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '配置提交动作' })).toBeNull();
        expect(screen.getByRole('button', { name: '配置 文件 产物 协作确认说明' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '配置 文件 产物 最终评审包' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 协作确认说明' }));
        expect((within(screen.getByRole('dialog')).getByLabelText('产物名称') as HTMLInputElement).value).toBe('协作确认说明');
        expect(screen.getByRole('button', { name: '保存产物配置' })).toBeTruthy();
    });

    it('统一弹窗保存字段、产物元信息和提交动作，实际 Workflow 请求保留其他产物与结果 ID', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'integrated-form', status: 'DRAFT' });
        const node: WorkflowNode = {
            id: 'form-node', type: 'agent', name: '核对信息', description: '', position: { x: 120, y: 80 }, instruction: '核对需求',
            outputType: 'FORM', outputTypes: ['FORM', 'MARKDOWN'],
            outputSchema: { mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM', title: '信息表单', fields: [{ key: 'title', targetField: 'title', label: '标题', type: 'TEXT', required: true }] },
            outputs: [
                { id: 'stable_form', type: 'FORM', name: '信息结果', required: true, presentation: 'FORM' },
                { id: 'stable_notes', type: 'MARKDOWN', name: '核对说明', required: false, delivery: 'MATERIALS', presentation: 'DOCUMENT' },
            ],
        };
        const seed = { name: '统一表单流程', description: '', scene: '需求设计', creationMethod: 'BLANK', graph: { nodes: [node], edges: [] } };
        render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '已确认的信息表单' } });
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：标题' }));
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'CONFIRM_OUTPUTS' } });
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '确认信息并继续' } });
        fireEvent.click(within(screen.getByRole('dialog')).getByText('高级设置', { selector: 'summary' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: '确认信息结果' } });
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('内容要求'), { target: { value: '包含确认依据' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(screen.getByText('已确认的信息表单')).toBeTruthy();
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const saved = workflowApiMocks.create.mock.calls[0][0].graph.nodes[0];
        expect(saved.outputSchema).toMatchObject({ title: '已确认的信息表单', fields: [{ key: 'title', targetField: 'title', aiSuggestions: true }] });
        expect(saved.outputs[0]).toMatchObject({ id: 'stable_form', name: '确认信息结果', instructions: '包含确认依据', required: true });
        expect(saved.outputs[1]).toEqual(normalizeFileOutputs(node).outputs![1]);
        expect(saved.stepGate).toEqual({ mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '确认信息并继续' });
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it('普通审查节点选择角色协同六项后，Workflow 请求和重新加载保留场景、排序、AI 与原有动作能力', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'collaboration-form', status: 'DRAFT' });
        const node: WorkflowNode = {
            id: 'review-collaboration', type: 'agent', nodeCategory: 'REVIEW', name: '确认角色协作', description: '', position: { x: 120, y: 80 }, instruction: '保留既有指令',
            capabilities: { skills: [{ id: 'node-skill', skillId: 'skill-1' }], agents: [] },
            outputType: 'FORM', outputTypes: ['FORM'],
            outputSchema: { mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM', title: '原业务表单', fields: [{ key: 'title', targetField: 'title', label: '标题', type: 'TEXT', required: true }] },
            outputs: [{ id: 'stable_collaboration_form', type: 'FORM', name: '原产物名称', instructions: '保留原产物规则', required: true, presentation: 'FORM' }],
            stepGate: { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '人工确认后继续' },
        };
        const seed = { name: '角色协同表单流程', description: '', scene: '需求设计', creationMethod: 'BLANK', graph: { schemaVersion: 2, nodes: [node], edges: [] } };
        const view = render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单类型'), { target: { value: 'ABEE_COLLABORATION' } });
        fireEvent.click(screen.getByRole('button', { name: '切换并替换字段' }));
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：是否需要推广' }));
        fireEvent.click(screen.getByRole('button', { name: '上移 TS 通知形式' }));
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(workflowApiMocks.create).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const saved = JSON.parse(JSON.stringify(workflowApiMocks.create.mock.calls[0][0]));
        const savedNode = saved.graph.nodes[0];
        expect(savedNode.outputSchema).toMatchObject({ mode: 'SCENARIO_FIELDS', profile: 'ABEE_COLLABORATION', profileVersion: 1, targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM' });
        expect(savedNode.outputSchema.fields.map((field: { key: string }) => field.key)).toEqual(['tsNotificationForms', 'promotion', 'seoAcceptance', 'riskAcceptance', 'securityAcceptance', 'gatepayContractChange']);
        expect(savedNode.outputSchema.fields[0]).toMatchObject({ type: 'MULTI_SELECT', exclusiveOption: 'none', aiSuggestions: true });
        expect(savedNode.outputSchema.fields[1]).toMatchObject({ type: 'SINGLE_SELECT', options: ['yes', 'no'], aiSuggestions: false });
        expect(savedNode.outputs).toEqual(normalizeFileOutputs(node).outputs);
        expect(savedNode.stepGate).toEqual(node.stepGate);
        expect(savedNode.capabilities).toEqual(node.capabilities);
        expect(savedNode.instruction).toBe(node.instruction);
        expect(savedNode.scenarioStep).toBeUndefined();
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
        view.unmount();
        workflowApiMocks.detail = { ...saved, id: 'collaboration-form', status: 'DRAFT', isOwned: true };
        render(<MemoryRouter initialEntries={['/workflows/collaboration-form']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单类型') as HTMLSelectElement).value).toBe('ABEE_COLLABORATION');
        expect((screen.getByRole('button', { name: '上移 TS 通知形式' }) as HTMLButtonElement).disabled).toBe(true);
        expect((screen.getByRole('switch', { name: 'AI 建议：是否需要推广' }) as HTMLInputElement).checked).toBe(false);
        expect((screen.getByRole('switch', { name: 'AI 建议：TS 通知形式' }) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('CONFIRM_OUTPUTS');
        expect((screen.getByLabelText('确认按钮文案') as HTMLInputElement).value).toBe('人工确认后继续');
    });

    it('Markdown 与 HTML 只共用一个提交动作入口，简化弹窗编辑后 Workflow 保存仍保留材料交付和结果标识', async () => {
        workflowApiMocks.create.mockResolvedValue({ id: 'document-workflow', status: 'DRAFT' });
        const node: WorkflowNode = {
            id: 'document-node', type: 'agent', name: '编写方案', description: '', position: { x: 120, y: 80 }, instruction: '生成 PRD 与原型',
            outputType: 'MARKDOWN', outputTypes: ['MARKDOWN', 'HTML'],
            outputs: [
                { id: 'stable_prd', type: 'MARKDOWN', name: '需求 PRD', required: true, delivery: 'MATERIALS', presentation: 'DOCUMENT' },
                { id: 'stable_prototype', type: 'HTML', name: '交互原型', required: false, delivery: 'MATERIALS', presentation: 'DOCUMENT' },
            ],
        };
        const seed = { name: '文档流程', description: '', scene: '需求设计', creationMethod: 'BLANK', graph: { nodes: [node], edges: [] } };
        render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect(screen.getAllByRole('button', { name: '配置提交动作' })).toHaveLength(1);
        expect(screen.queryByRole('article', { name: '步骤确认' })).toBeNull();
        expect(screen.queryByRole('button', { name: '配置步骤确认' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 需求 PRD' }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).queryByLabelText('展示方式')).toBeNull();
        expect(within(dialog).getByLabelText('产物名称').closest('details')).toBeNull();
        expect(within(dialog).getByLabelText('产物规则').closest('details')).toBeNull();
        const advanced = within(dialog).getByText('高级设置', { selector: 'summary' }).closest('details')!;
        expect(advanced.hasAttribute('open')).toBe(false);
        expect(within(dialog).getByLabelText('必须返回').closest('details')).toBe(advanced);
        expect(within(dialog).queryByLabelText('返回内容')).toBeNull();
        fireEvent.change(within(dialog).getByLabelText('产物名称'), { target: { value: '最终需求 PRD' } });
        fireEvent.change(within(dialog).getByLabelText('产物规则'), { target: { value: '包含业务规则和验收条件' } });
        fireEvent.click(within(dialog).getByRole('button', { name: '保存产物配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 交互原型' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物规则'), { target: { value: '展示关键交互流程' } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        expect(within(screen.getByRole('dialog')).getByText('提交设置')).toBeTruthy();
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'CONFIRM_PLAN' } });
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '确认方案后继续' } });
        fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const saved = workflowApiMocks.create.mock.calls[0][0].graph.nodes[0];
        expect(saved.outputs).toEqual([
            { ...normalizeFileOutputs(node).outputs![0], name: '最终需求 PRD', instructions: '包含业务规则和验收条件' },
            { ...normalizeFileOutputs(node).outputs![1], instructions: '展示关键交互流程' },
        ]);
        expect(saved.stepGate).toEqual({ mode: 'USER_CONFIRM', action: 'CONFIRM_PLAN', actionLabel: '确认方案后继续' });
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it.each(['CONFIRM_OUTPUTS', 'REMOVE'] as const)('Abee 文档步骤调整动作 %s 后按当前配置保存，保留文档材料契约', async (action) => {
        workflowApiMocks.create.mockResolvedValue({ id: 'abee-document-workflow', status: 'DRAFT' });
        const graph = createAbeeWorkflow();
        const seed = { name: '需求方案设计', description: '', scene: '需求设计', creationMethod: 'TEMPLATE', graph };
        render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        const node = screen.getAllByTestId('workflow-node-agent').find(element => within(element).queryByText('编写需求方案', { exact: true }))!;
        fireEvent.click(node);
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect(screen.getAllByRole('button', { name: '配置提交动作' })).toHaveLength(1);
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).disabled).toBe(false);
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('CONFIRM_PLAN');
        expect(screen.getByRole('button', { name: '移除提交动作' })).toBeTruthy();
        if (action === 'REMOVE') {
            fireEvent.click(screen.getByRole('button', { name: '移除提交动作' }));
        } else {
            fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: action } });
            fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '确认方案内容' } });
            fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
        }
        fireEvent.click(screen.getByRole('button', { name: '返回 Workflow 列表' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '保存' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const saved = workflowApiMocks.create.mock.calls[0][0].graph.nodes[2];
        expect(saved.outputs).toEqual(normalizeFileOutputs(graph.nodes[2]).outputs);
        expect(saved.scenarioStep).toBe('PLAN');
        if (action === 'REMOVE') expect(saved.stepGate).toBeUndefined();
        else expect(saved.stepGate).toEqual({ mode: 'USER_CONFIRM', action, actionLabel: '确认方案内容' });
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });
});

describe('Workflow 分层配置', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        Object.assign(sourceState, { detailError: false, skillsError: false, detailPending: false, skillsPending: false });
        currentUserMock.user = { username: 'Admin', user_key: 'admin', roles: ['SYSTEM_ADMIN'], is_super_admin: true };
        workflowApiMocks.update.mockResolvedValue({ id: 'workflow-v2', status: 'DRAFT' });
        workflowApiMocks.detail = {
            id: 'workflow-v2', name: '分层配置', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'DRAFT', isOwned: true,
            graph: { schemaVersion: 2, nodes: [{
                id: 'node-v2', type: 'agent', name: '方案设计', description: '节点说明', instruction: '节点共同要求', position: { x: 120, y: 80 },
                inputMapping: 'context', outputName: 'result', outputType: 'MARKDOWN', outputTypes: ['MARKDOWN'],
                outputs: [{ id: 'prd', type: 'MARKDOWN', name: 'PRD', required: true }], stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认产物' },
                capabilities: { skills: [{ id: 'node-skill', skillId: 'skill-1' }], agents: [
                    { id: 'member-a', name: '分析 Agent', description: '分析需求', instruction: '分析专用指令', capabilities: { skills: [{ id: 'member-a-skill', skillId: 'skill-1' }] } },
                    { id: 'member-b', name: '评审 Agent', description: '评审需求', instruction: '评审专用指令', capabilities: { skills: [{ id: 'member-b-skill', skillId: 'skill-2' }] } },
                ] },
            }], edges: [] },
        };
    });

    function open() {
        const view = render(<MemoryRouter initialEntries={['/workflows/workflow-v2']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        return view;
    }

    it('saves one Agent locally without overwriting the node or another Agent, and persists the complete graph', async () => {
        open();
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑 Agent 分析 Agent' }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getAllByRole('tab').map(tab => tab.textContent)).toEqual(['基本信息', '指令', '能力配置', '使用记录']);
        fireEvent.change(within(dialog).getByLabelText('Agent 名称'), { target: { value: '分析副本' } });
        fireEvent.click(within(dialog).getByRole('tab', { name: '指令' }));
        fireEvent.change(within(dialog).getByLabelText('Agent 指令'), { target: { value: '只修改分析角色' } });
        fireEvent.click(within(dialog).getByRole('tab', { name: '能力配置' }));
        fireEvent.change(within(dialog).getByLabelText('Agent Skills'), { target: { value: 'skill-2' } });
        fireEvent.click(within(dialog).getByRole('button', { name: '保存 Agent 配置' }));
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '编辑 Agent 分析副本' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '编辑 Agent 评审 Agent' })).toBeTruthy();
        expect([...((screen.getByLabelText('节点 Skills') as HTMLSelectElement).selectedOptions)].map(item => item.value)).toEqual(['skill-1']);
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalled());
        const graph = workflowApiMocks.update.mock.calls[0][0].payload.graph;
        expect(graph.schemaVersion).toBe(2);
        expect(graph.nodes[0]).toEqual(expect.objectContaining({ instruction: '节点共同要求', outputs: [{ id: 'prd', type: 'FILE', name: 'PRD', required: true, delivery: 'MATERIALS', usage: 'DELIVERABLE', fileConfig: { format: 'ANY' } }], stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认产物' } }));
        expect(graph.nodes[0].capabilities.skills).toEqual([{ id: 'node-skill', skillId: 'skill-1' }]);
        expect(graph.nodes[0].capabilities.agents).toEqual([
            expect.objectContaining({ id: 'member-a', name: '分析副本', instruction: '只修改分析角色', capabilities: { skills: [expect.objectContaining({ skillId: 'skill-2' })] } }),
            expect.objectContaining({ id: 'member-b', name: '评审 Agent', instruction: '评审专用指令', capabilities: { skills: [{ id: 'member-b-skill', skillId: 'skill-2' }] } }),
        ]);
        expect(agentApiMocks.create).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it('adds multiple Agent configurations to one node, cancels edits and removes only the selected configuration', async () => {
        open();
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        for (const name of ['新 Agent 一', '新 Agent 二']) {
            fireEvent.click(screen.getByRole('button', { name: '添加 Agent' }));
            const dialog = screen.getByRole('dialog');
            fireEvent.change(within(dialog).getByLabelText('Agent 名称'), { target: { value: name } });
            fireEvent.click(within(dialog).getByRole('button', { name: '保存 Agent 配置' }));
        }
        expect(screen.getAllByTestId('workflow-node-agent')).toHaveLength(1);
        fireEvent.click(screen.getByRole('button', { name: '编辑 Agent 新 Agent 一' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('Agent 名称'), { target: { value: '放弃的修改' } });
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(screen.getByRole('button', { name: '编辑 Agent 新 Agent 一' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '删除 Agent 新 Agent 二' }));
        expect(screen.queryByRole('button', { name: '编辑 Agent 新 Agent 二' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalled());
        const node = workflowApiMocks.update.mock.calls[0][0].payload.graph.nodes[0];
        expect(node.capabilities.agents.map((agent: { name: string }) => agent.name)).toEqual(['分析 Agent', '评审 Agent', '新 Agent 一']);
        expect(new Set(node.capabilities.agents.map((agent: { id: string }) => agent.id)).size).toBe(3);
        expect(node.capabilities.skills).toEqual([{ id: 'node-skill', skillId: 'skill-1' }]);
        expect(node.outputs[0].id).toBe('prd');
    });

    it.each(['detailError', 'skillsError'] as const)('does not add a library copy when %s occurs', async (failure) => {
        open();
        sourceState[failure] = true;
        openLibraryAgentImport('测试 Agent');
        expect(await screen.findByRole('alert')).toHaveProperty('textContent', expect.stringContaining('未导入配置'));
        expect((screen.getByRole('button', { name: '保存 Agent 配置' }) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(screen.getAllByTestId('workflow-node-agent')).toHaveLength(1);
        expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull();
    });

    it('waits for complete library Skills and copies only enabled bindings once', async () => {
        const view = open();
        sourceState.skillsPending = true;
        openLibraryAgentImport('测试 Agent');
        expect((screen.getByRole('button', { name: '保存 Agent 配置' }) as HTMLButtonElement).disabled).toBe(true);
        expect(screen.getAllByTestId('workflow-node-agent')).toHaveLength(1);
        sourceState.skillsPending = false;
        view.rerender(<MemoryRouter initialEntries={['/workflows/workflow-v2']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        await waitFor(() => expect((screen.getByRole('button', { name: '保存 Agent 配置' }) as HTMLButtonElement).disabled).toBe(false));
        const dialog = screen.getByRole('dialog');
        expect((within(dialog).getByLabelText('Agent 说明') as HTMLTextAreaElement).value).toBe('完整来源说明');
        fireEvent.click(within(dialog).getByRole('tab', { name: '能力配置' }));
        expect([...((within(dialog).getByLabelText('Agent Skills') as HTMLSelectElement).selectedOptions)].map(option => option.value)).toEqual(['skill-1', 'skill-legacy']);
        fireEvent.change(within(dialog).getByLabelText('Agent Skills'), { target: { value: 'skill-2' } });
        fireEvent.click(within(dialog).getByRole('button', { name: '保存 Agent 配置' }));
        expect(screen.getAllByTestId('workflow-node-agent')).toHaveLength(1);
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalled());
        const node = workflowApiMocks.update.mock.calls[0][0].payload.graph.nodes[0];
        expect(node.instruction).toBe('节点共同要求');
        expect(node.capabilities.skills).toEqual([{ id: 'node-skill', skillId: 'skill-1' }]);
        expect(node.capabilities.agents).toHaveLength(3);
        expect(node.capabilities.agents[2]).toEqual(expect.objectContaining({ sourceAgentId: 'agent-1', sourceAgentVersion: '1.2.0', capabilities: { skills: [expect.objectContaining({ skillId: 'skill-2' })] } }));
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
    });

    it('cancels a pending library import and ignores later source completion', () => {
        const view = open();
        sourceState.detailPending = true;
        openLibraryAgentImport('测试 Agent');
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        sourceState.detailPending = false;
        view.rerender(<MemoryRouter initialEntries={['/workflows/workflow-v2']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        expect(screen.getAllByTestId('workflow-node-agent')).toHaveLength(1);
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull();
    });

    it('explicitly upgrades an unchanged V1 draft to V2 when publishing with an empty node instruction', async () => {
        const rawGraph = { nodes: [{ id: 'legacy-draft', type: 'agent', name: '旧草稿节点', description: '', instruction: '', position: { x: 20, y: 30 }, outputType: 'TEXT' }], edges: [] };
        workflowApiMocks.detail = { ...(workflowApiMocks.detail as object), status: 'DRAFT', graph: rawGraph };
        workflowApiMocks.publish.mockResolvedValue({ id: 'workflow-v2', status: 'PUBLISHED' });
        open();
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));
        await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalled());
        expect(workflowApiMocks.update.mock.calls[0][0].payload.graph).toEqual(expect.objectContaining({ schemaVersion: 2, nodes: [expect.objectContaining({ id: 'legacy-draft', instruction: '', capabilities: { skills: [], agents: [] } })] }));
        expect(rawGraph).not.toHaveProperty('schemaVersion');
    });

    it('upgrades legacy files on metadata-only save without changing the V1 Agent structure', async () => {
        const rawGraph = { nodes: [{ id: 'legacy-reference', type: 'agent', name: '旧引用节点', description: '原说明', instruction: '库角色指令', position: { x: 20, y: 30 }, agentId: 'agent-1', agentVersion: '0.1.0', skillIds: ['skill-1'], outputType: 'TEXT' }], edges: [] };
        workflowApiMocks.detail = { ...(workflowApiMocks.detail as object), status: 'PUBLISHED', graph: rawGraph };
        workflowApiMocks.update.mockResolvedValue({ id: 'workflow-v2', status: 'PUBLISHED' });
        open();
        expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull();
        expect(screen.queryByRole('button', { name: '发布' })).toBeNull();
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '旧引用节点' } });
        fireEvent.click(document.querySelector('.react-flow__pane')!);
        fireEvent.change(screen.getByLabelText('描述'), { target: { value: '只改流程说明' } });
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalled());
        expect(workflowApiMocks.update.mock.calls[0][0].payload.graph).toEqual({ ...rawGraph, nodes: (rawGraph.nodes as WorkflowNode[]).map(normalizeFileOutputs) });
        expect(workflowApiMocks.update.mock.calls[0][0].payload.graph.schemaVersion).toBeUndefined();
    });

    it('retains the usage tab and old task history for a V1 referenced Agent without changing the Workflow', () => {
        const rawGraph = { nodes: [{ id: 'legacy-reference', type: 'agent', name: '旧引用节点', description: '', instruction: '本地角色指令', position: { x: 20, y: 30 }, agentId: 'agent-1', agentVersion: '0.1.0', skillIds: ['skill-1'] }], edges: [] };
        workflowApiMocks.detail = { ...(workflowApiMocks.detail as object), status: 'PUBLISHED', graph: rawGraph };
        open();
        fireEvent.click(screen.getByRole('tab', { name: '使用记录' }));
        expect(screen.getByText('REQ-3584 Workflow 验收')).toBeTruthy();
        expect(screen.getByText(/张三 · .*2026/)).toBeTruthy();
        expect(screen.getByText('来源 Agent：测试 Agent')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        expect(agentApiMocks.patch).not.toHaveBeenCalled();
        expect(rawGraph.nodes[0].instruction).toBe('本地角色指令');
    });

    it('groups multiple members by source Agent and avoids repeating the same source history', () => {
        const draft = workflowApiMocks.detail as WorkflowDraft;
        draft.graph.nodes[0].capabilities!.agents.forEach((agent) => { agent.sourceAgentId = 'agent-1'; });
        draft.graph.nodes[0].capabilities!.agents.push({ id: 'third-member', name: '其他来源副本', description: '', sourceAgentId: 'agent-2', capabilities: { skills: [] } });
        open();
        fireEvent.click(screen.getByRole('tab', { name: '使用记录' }));
        expect(screen.getAllByText('REQ-3584 Workflow 验收')).toHaveLength(1);
        expect(screen.getByRole('region', { name: '测试 Agent 使用记录' })).toBeTruthy();
        expect(screen.getByRole('region', { name: '第二 Agent 使用记录' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '保存更新' })).toBeNull();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
    });

    it('keeps a usage entry with an empty state for a purely local Agent', () => {
        open();
        fireEvent.click(screen.getByRole('tab', { name: '使用记录' }));
        expect(screen.getByText('暂无使用记录')).toBeTruthy();
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑 Agent 分析 Agent' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('tab', { name: '使用记录' }));
        expect(within(screen.getByRole('dialog')).getByText('暂无使用记录')).toBeTruthy();
    });
});

describe('Workflow 节点类型配置', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        workflowApiMocks.detail = undefined;
        Object.assign(sourceState, { detailError: false, skillsError: false, detailPending: false, skillsPending: false });
        currentUserMock.user = { username: 'Admin', user_key: 'admin', roles: ['SYSTEM_ADMIN'], is_super_admin: true };
        workflowApiMocks.create.mockResolvedValue({ id: 'workflow-category', status: 'DRAFT' });
        workflowApiMocks.update.mockResolvedValue({ id: 'workflow-category', status: 'DRAFT' });
        workflowApiMocks.publish.mockResolvedValue({ id: 'workflow-category', status: 'PUBLISHED' });
    });

    function renderEditor(path = '/workflows/new') {
        return render(<MemoryRouter initialEntries={[path]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /><Route path="/workflows" element={<div>Workflow 列表页</div>} /></Routes></MemoryRouter>);
    }

    it('publishes a new review node with a fixed configurable form and restores its classification after loading', async () => {
        const view = renderEditor();
        fireEvent.change(screen.getByLabelText('名称'), { target: { value: '审查流程' } });
        fireEvent.click(screen.getByRole('button', { name: '添加 业务节点 节点' }));
        expect((screen.getByLabelText('节点类型') as HTMLSelectElement).value).toBe('EXECUTION');
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('执行节点');
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'REVIEW' } });
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('审查节点');
        expect(within(screen.getByTestId('workflow-node-agent')).getByText('审查节点')).toBeTruthy();
        expect(within(screen.getByTestId('workflow-node-agent')).getByText(/^审查节点 ·/)).toBeTruthy();
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        const artifactType = screen.getByLabelText('产物类型 1') as HTMLSelectElement;
        expect(artifactType.value).toBe('FORM');
        expect(artifactType.disabled).toBe(true);
        expect(screen.queryByRole('button', { name: '添加产物' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '需求审查字段' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));
        await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalledTimes(1));
        const saved = workflowApiMocks.create.mock.calls[0][0];
        expect(saved.graph.nodes[0]).toMatchObject({ name: '审查节点', nodeCategory: 'REVIEW', outputType: 'FORM', outputTypes: ['FORM'], outputSchema: { title: '需求审查字段' } });
        expect(saved.graph.nodes[0].outputs.map((output: { type: string }) => output.type)).toEqual(['FORM']);

        view.unmount();
        workflowApiMocks.detail = { ...saved, id: 'workflow-category', status: 'PUBLISHED', isOwned: true };
        renderEditor('/workflows/workflow-category');
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        expect((screen.getByLabelText('节点类型') as HTMLSelectElement).value).toBe('REVIEW');
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('审查节点');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('FORM');
        expect(screen.getByText('需求审查字段')).toBeTruthy();
        fireEvent.click(screen.getByRole('tab', { name: '使用记录' }));
        expect(screen.getByText('暂无使用记录')).toBeTruthy();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
    });

    it('preserves review form metadata when changing to text execution output, and isolates other nodes', async () => {
        const first: WorkflowNode = {
            id: 'first', type: 'agent', name: '审查准备', description: '', instruction: '保留节点指令', position: { x: 100, y: 80 },
            outputType: 'FORM', outputTypes: ['FORM', 'FILE'],
            outputSchema: { mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', title: '已有字段', fields: [{ key: 'title', targetField: 'title', label: '标题', type: 'TEXT', required: true, aiSuggestions: true }] },
            outputs: [{ id: 'stable_form', type: 'FORM', name: '已有表单', instructions: '核对信息并说明依据', required: true }, { id: 'existing_report', type: 'FILE', name: '说明文档', required: true }],
            capabilities: { skills: [{ id: 'node-skill', skillId: 'skill-1' }], agents: [{ id: 'member', name: '保留 Agent', description: '', instruction: '保留成员指令', capabilities: { skills: [{ id: 'member-skill', skillId: 'skill-2' }] } }] },
        };
        const second: WorkflowNode = { id: 'second', type: 'agent', nodeCategory: 'EXECUTION', name: '继续执行', description: '', position: { x: 100, y: 240 }, inputMapping: 'upstream', outputName: 'result', outputType: 'FILE', outputTypes: ['FILE'], capabilities: { skills: [], agents: [] } };
        workflowApiMocks.detail = { id: 'workflow-category', name: '混合类型流程', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'DRAFT', isOwned: true, graph: { schemaVersion: 2, nodes: [first, second], edges: [{ id: 'e1', source: 'first', target: 'second' }] } };
        renderEditor('/workflows/workflow-category');
        fireEvent.click(screen.getAllByTestId('workflow-node-agent')[0]);
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'REVIEW' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect(screen.getByRole('button', { name: '编辑 Agent 保留 Agent' })).toBeTruthy();
        expect(screen.getByText('已有字段')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '配置 文件 产物' })).toBeNull();
        fireEvent.click(screen.getAllByTestId('workflow-node-agent')[1]);
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        expect((screen.getByLabelText('节点类型') as HTMLSelectElement).value).toBe('EXECUTION');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('FILE');
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalledTimes(1));
        const reviewGraph = workflowApiMocks.update.mock.calls[0][0].payload.graph;
        expect(reviewGraph.nodes[0]).toMatchObject({ name: '审查节点', nodeCategory: 'REVIEW', outputType: 'FORM', outputTypes: ['FORM'], outputSchema: first.outputSchema, outputs: [first.outputs![0]], capabilities: first.capabilities, instruction: first.instruction });
        expect(reviewGraph.nodes[1]).toEqual(normalizeFileOutputs(second));

        fireEvent.click(screen.getAllByTestId('workflow-node-agent')[0]);
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'EXECUTION' } });
        expect((screen.getByLabelText('节点名称') as HTMLInputElement).value).toBe('执行节点');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('FILE');
        expect(screen.queryByRole('button', { name: '配置表单' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 2'), { target: { value: 'JSON' } });
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalledTimes(2));
        const executionGraph = workflowApiMocks.update.mock.calls[1][0].payload.graph;
        expect(executionGraph.nodes[0]).toMatchObject({ name: '执行节点', nodeCategory: 'EXECUTION', outputType: 'FILE', outputTypes: ['FILE', 'JSON'], capabilities: first.capabilities });
        expect(executionGraph.nodes[0].outputSchema).toBeUndefined();
        expect(executionGraph.nodes[0].outputs[0]).toMatchObject({ id: 'stable_form', type: 'FILE', name: '已有表单', instructions: '核对信息并说明依据', required: true });
        expect(executionGraph.nodes[0].outputs.map((output: { type: string }) => output.type)).toEqual(['FILE', 'JSON']);
        expect(executionGraph.nodes[1]).toEqual(normalizeFileOutputs(second));
    });

    it('keeps a legacy form unclassified until execution is explicitly selected, then saves it as text without losing other rows', async () => {
        const node: WorkflowNode = {
            id: 'legacy-form-node', type: 'agent', name: '历史产物配置', description: '', position: { x: 100, y: 80 },
            outputType: 'FORM', outputTypes: ['FORM', 'FILE'], outputSchema: { mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', title: '历史表单', fields: [{ key: 'title', label: '标题', type: 'TEXT', required: true }] },
            outputs: [{ id: 'legacy_form', type: 'FORM', name: '核对记录', instructions: '逐项核对并说明依据', required: true }, { id: 'legacy_notes', type: 'FILE', name: '补充说明', instructions: '保留背景材料', required: false }],
            capabilities: { skills: [], agents: [] },
        };
        workflowApiMocks.detail = { id: 'workflow-category', name: '历史流程', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'DRAFT', isOwned: true, graph: { schemaVersion: 2, nodes: [node], edges: [] } };
        renderEditor('/workflows/workflow-category');
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        expect((screen.getByLabelText('节点类型') as HTMLSelectElement).value).toBe('');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('FORM');
        expect(screen.getByRole('button', { name: '配置表单' })).toBeTruthy();
        expect(workflowApiMocks.update).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        fireEvent.change(screen.getByLabelText('节点类型'), { target: { value: 'EXECUTION' } });
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('FILE');
        expect((screen.getByLabelText('产物类型 2') as HTMLSelectElement).value).toBe('FILE');
        expect(screen.queryByRole('button', { name: '配置表单' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalledTimes(1));
        const saved = workflowApiMocks.update.mock.calls[0][0].payload.graph.nodes[0];
        expect(saved).toMatchObject({ nodeCategory: 'EXECUTION', outputType: 'FILE', outputTypes: ['FILE'] });
        expect(saved.outputSchema).toBeUndefined();
        expect(saved.outputs).toEqual([{ ...node.outputs![0], type: 'FILE', delivery: 'MATERIALS', usage: 'DELIVERABLE', fileConfig: { format: 'ANY' } }, normalizeFileOutputs(node).outputs![1]]);
    });

    it('keeps review and execution classification out of condition and human-check configuration', () => {
        renderEditor();
        expect(screen.queryByRole('button', { name: '添加 条件判断 节点' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '添加 人工 Check 节点' }));
        expect(screen.queryByLabelText('节点类型')).toBeNull();
    });

    it('saves and publishes a review form supplied without the legacy single output type', async () => {
        workflowApiMocks.detail = { id: 'workflow-category', name: '审查表单流程', description: '', scopeType: 'PERSONAL', scene: '需求设计', status: 'DRAFT', isOwned: true, graph: { schemaVersion: 2, nodes: [{
            id: 'review-only-array', type: 'agent', nodeCategory: 'REVIEW', name: '审查表单', description: '', position: { x: 100, y: 80 },
            outputTypes: ['FORM'], outputs: [{ id: 'review_form', type: 'FORM', name: '审查信息', required: true }],
            outputSchema: { title: '审查信息', fields: [{ key: 'title', label: '标题', type: 'TEXT', required: true }] }, capabilities: { skills: [], agents: [] },
        }], edges: [] } };
        renderEditor('/workflows/workflow-category');
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.change(screen.getByLabelText('节点名称'), { target: { value: '更新审查表单' } });
        fireEvent.click(screen.getByRole('button', { name: '保存更新' }));
        await waitFor(() => expect(workflowApiMocks.update).toHaveBeenCalledTimes(1));
        expect(workflowApiMocks.update.mock.calls[0][0].payload.graph.nodes[0]).toMatchObject({ nodeCategory: 'REVIEW', outputType: 'FORM', outputTypes: ['FORM'] });
        fireEvent.change(screen.getByLabelText('节点说明'), { target: { value: '补充审查说明后发布' } });
        fireEvent.click(screen.getByRole('button', { name: '发布' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认发布' }));
        await waitFor(() => expect(workflowApiMocks.publish).toHaveBeenCalledTimes(1));
        expect(workflowApiMocks.update.mock.calls[1][0].payload.graph.nodes[0]).toMatchObject({ nodeCategory: 'REVIEW', outputType: 'FORM', outputTypes: ['FORM'], description: '补充审查说明后发布' });
    });
});

describe('场景目录版本在 Workflow 保存请求中保持', () => {
    const original = SCENARIO_CATALOG.ABEE_COLLABORATION;
    beforeEach(() => {
        vi.clearAllMocks();
        workflowApiMocks.detail = undefined;
        Object.assign(sourceState, { detailError: false, skillsError: false, detailPending: false, skillsPending: false });
        currentUserMock.user = { username: 'Admin', user_key: 'admin', roles: ['SYSTEM_ADMIN'], is_super_admin: true };
        const schema = structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION);
        schema.fields.push({ key: 'collaborationNote', label: '补充协作说明', type: 'TEXTAREA', required: false, aiReview: true });
        SCENARIO_CATALOG.ABEE_COLLABORATION = {
            ...structuredClone(original), latestVersion: 2,
            versions: { ...structuredClone(original.versions), '2': { schema, requiredFieldKeys: [...original.versions['1'].requiredFieldKeys] } },
        };
    });
    afterEach(() => { SCENARIO_CATALOG.ABEE_COLLABORATION = original; });

    it.each([undefined, 1, 2])('保存及重新加载保留场景版本 %s，旧六项不自动跟随最新目录', async (version) => {
        const schema = version === undefined ? structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION) : createScenarioForm('ABEE_COLLABORATION', version);
        if (version === 2) schema.fields.push({ ...SCENARIO_CATALOG.ABEE_COLLABORATION.versions['2'].schema.fields[6], aiSuggestions: false });
        const node: WorkflowNode = {
            id: 'versioned-review', type: 'agent', nodeCategory: 'REVIEW', name: '版本化角色协同', description: '', position: { x: 120, y: 80 },
            outputType: 'FORM', outputTypes: ['FORM'], outputSchema: schema,
            outputs: [{ id: 'collaboration_form', type: 'FORM', name: '协作配置', required: true, presentation: 'FORM' }],
            stepGate: { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '确认协同信息' },
            capabilities: { skills: [], agents: [] },
        };
        workflowApiMocks.create.mockResolvedValue({ id: 'versioned-form', status: 'DRAFT' });
        const seed = { name: '版本化场景流程', description: '', scene: '需求设计', creationMethod: 'BLANK', graph: { schemaVersion: 2, nodes: [node], edges: [] } };
        const view = render(<MemoryRouter initialEntries={[{ pathname: '/workflows/new', state: { workflowSeed: seed } }]}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
        await waitFor(() => expect(workflowApiMocks.create).toHaveBeenCalledTimes(1));
        const saved = JSON.parse(JSON.stringify(workflowApiMocks.create.mock.calls[0][0]));
        expect(saved.graph.nodes[0].outputSchema).toEqual(schema);
        expect(saved.graph.nodes[0].outputSchema.profileVersion).toBe(version);
        expect(saved.graph.nodes[0].outputSchema.fields).toHaveLength(version === 2 ? 7 : 6);
        expect(saved.graph.nodes[0].stepGate).toEqual(node.stepGate);
        expect(workflowApiMocks.publish).not.toHaveBeenCalled();
        view.unmount();
        workflowApiMocks.detail = { ...saved, id: 'versioned-form', status: 'DRAFT', isOwned: true };
        render(<MemoryRouter initialEntries={['/workflows/versioned-form']}><Routes><Route path="/workflows/:workflowId" element={<WorkflowEditorPage />} /></Routes></MemoryRouter>);
        fireEvent.click(screen.getByTestId('workflow-node-agent'));
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe(String(version ?? 1));
        expect(screen.queryByLabelText('预览 补充协作说明') !== null).toBe(version === 2);
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('CONFIRM_OUTPUTS');
    });
});
