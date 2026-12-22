import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import type { CSSProperties, InputHTMLAttributes, ReactNode } from 'react';
import { UseSkillInTaskDialog } from '@/views/project-space/space-skill/UseSkillInTaskDialog';
import type { SkillWithCardsItem } from '@/api/spaceSkillApi';
import { REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH } from '@/views/requirement-lifecycle/requirementDetailPreview';
import { AgentManagementPage } from './AgentManagementPage';

// 页面级集成测试会冷加载真实的列表与详情组件，首个用例可能超过默认 5 秒。
vi.setConfig({ testTimeout: 15_000 });

const api = vi.hoisted(() => ({ detailRefetch: vi.fn(), create: vi.fn(), patch: vi.fn(), put: vi.fn(), deleteAgent: vi.fn(), favorite: vi.fn(), analyze: vi.fn(), notify: vi.fn(), admin: false, readonly: false, skillsFailed: false, canDelete: true, skills: [{ skillId: 's1', skillName: '已有 Skill', enabled: true }] }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: { roles: api.admin ? ['SYSTEM_ADMIN'] : [] } }) }));
vi.mock('@/api/agentApi', () => ({
    useAgentsQuery: () => ({ data: [{
        id: 'a1', name: '真实 Agent', description: '真实描述', instruction: '原始指令', owner: '本人', scopeType: 'PRIVATE',
        canDelete: api.canDelete, scene: '需求设计', version: '0.0.1', skills: ['已有 Skill'], readOnly: api.readonly, createdAt: '', updatedAt: '',
        overview: {
            oneLineOverview: '原概览',
            capabilities: [{ title: '原能力', description: '原能力说明' }],
            outcomes: [{ title: '原效果', description: '原效果说明' }],
            suitableScenarios: ['原适用场景'], unsuitableScenarios: ['原不适用场景'],
            requiredInputs: ['原输入'], expectedOutputs: ['原输出'],
        },
    }], refetch: vi.fn() }),
    usePlatformAgentsQuery: () => ({ data: [], refetch: vi.fn() }),
    usePlatformAddedQuery: () => ({ data: new Set() }),
    useAgentDetailQuery: () => ({ data: undefined, refetch: api.detailRefetch }),
    useAgentSkillsQuery: () => ({ data: api.skills, isError: api.skillsFailed, refetch: vi.fn() }),
    usePutAgentSkillsMutation: () => ({ mutate: api.put }),
    usePatchAgentMutation: () => ({ mutate: api.patch }),
    useDeleteAgentMutation: () => ({ mutate: api.deleteAgent, isPending: false, isSuccess: false }),
    useCreateAgentMutation: () => ({ mutate: api.create }),
    useAddPlatformAgentMutation: () => ({ mutate: vi.fn() }),
    useSetAgentFavoriteMutation: () => ({ mutate: api.favorite, isPending: false }),
}));
vi.mock('@/api/spaceSkillApi', () => ({ analyzeGlobalSkillContent: api.analyze }));
vi.mock('@/api/globalSkillApi', () => ({ useUserSkillsQuery: () => ({ data: { list: [{ id: 's1', name: '已有 Skill' }, { id: 's2', name: '新增 Skill' }] } }) }));
vi.mock('@/ui', async () => {
    const Container = ({ children, title }: { children?: ReactNode; title?: string }) => <div>{title ? <h2>{title}</h2> : null}{children}</div>;
    const DialogContent = ({ children, title, styles }: { children?: ReactNode; title?: string; styles?: { content?: CSSProperties } }) => <div data-testid="dialog-content" data-height={styles?.content?.height} style={styles?.content}>{title ? <h2>{title}</h2> : null}{children}</div>;
    const Dialog = Object.assign(({ open, children }: { open: boolean; children: ReactNode }) => open ? <div role="dialog">{children}</div> : null, { Header: Container, Content: Container, Body: Container, Footer: Container, Close: Container });
    Dialog.Content = DialogContent;
    const DangerConfirmDialog = ({ open, title, description, confirmText = '删除', cancelText = '取消', onConfirm, onOpenChange }: { open: boolean; title: string; description: string; confirmText?: string; cancelText?: string; onConfirm: () => void; onOpenChange: (open: boolean) => void }) => open ? <div role="dialog"><h2>{title}</h2><p>{description}</p><button type="button" onClick={() => onOpenChange(false)}>{cancelText}</button><button type="button" onClick={onConfirm}>{confirmText}</button></div> : null;
    // 列表与详情外壳用真实共享组件；浮层、页头和搜索框仍替换为便于断言的轻量实现。
    return {
        ...await import('@/ui/ListActionButtons'),
        ...await import('@/ui/ListToolbarActions'),
        ...await import('@/ui/data-table'),
        ...await import('@/ui/Tag'),
        ...await import('@/ui/SectionHeaderTitle'),
        DangerConfirmDialog, Dialog, RightDrawer: ({ open, children, onOpenChange, width, removeScrollLock }: { removeScrollLock?: boolean; open: boolean; children: (p: { close: () => void }) => ReactNode; onOpenChange: (open: boolean) => void; width?: string }) => open ? <div data-testid="agent-detail-drawer" data-width={width} data-scroll-unlocked={Boolean(removeScrollLock)}>{children({ close: () => onOpenChange(false) })}</div> : null, PageHeader: Container, SearchInput: ({ value, onChange, placeholder }: InputHTMLAttributes<HTMLInputElement>) => <input value={value} onChange={onChange} placeholder={placeholder} />, SectionLoading: () => <span>加载中</span> };
});
vi.mock('@gate/gate-ui', async () => {
    const { createContext, useContext } = await import('react');
    const TabsContext = createContext<{ value?: string | null; onChange?: (value: string) => void }>({});
    const Tabs = Object.assign(
        ({ value, onChange, children }: { value?: string | null; onChange?: (value: string) => void; children?: ReactNode }) => <TabsContext.Provider value={{ value, onChange }}>{children}</TabsContext.Provider>,
        {
            List: ({ children }: { children?: ReactNode }) => <div role="tablist">{children}</div>,
            Tab: function Tab({ value, children }: { value: string; children?: ReactNode }) {
                const context = useContext(TabsContext);
                return <button type="button" role="tab" aria-selected={context.value === value} onClick={() => context.onChange?.(value)}>{children}</button>;
            },
        },
    );
    return {
    Tabs,
    Pagination: () => null,
    Tooltip: ({ children }: { children?: ReactNode }) => <>{children}</>,
    Button: ({ children, onClick, disabled }: { children: ReactNode; onClick?: () => void; disabled?: boolean }) => <button disabled={disabled} onClick={onClick}>{children}</button>,
    Avatar: () => <span />,
    Loading: () => <span>任务加载中</span>,
    Select: ({ value, onChange, data = [], ...props }: { value?: string; onChange?: (value: string) => void; data?: Array<string | { value: string; label: string }> }) => <select value={value} onChange={(event) => onChange?.(event.currentTarget.value)} {...props}>{data.map((item) => typeof item === 'string' ? <option key={item}>{item}</option> : <option key={item.value} value={item.value}>{item.label}</option>)}</select>,
    Input: (props: InputHTMLAttributes<HTMLInputElement>) => <input {...props} />,
    Skeleton: () => <span />,
    Empty: ({ label }: { label: string }) => <span>{label}</span>,
    Textarea: ({ value, onChange, disabled, ...props }: { value: string; onChange: (e: unknown) => void; disabled?: boolean; 'aria-label'?: string }) => <textarea aria-label={props['aria-label'] || 'Agent 指令'} value={value} onChange={onChange} disabled={disabled} />,
    Switch: ({ checked, onChange, disabled, ...props }: InputHTMLAttributes<HTMLInputElement>) => <input {...props} type="checkbox" role="switch" checked={checked} disabled={disabled} onChange={onChange} />,
    Checkbox: ({ checked, onChange, disabled }: { checked: boolean; onChange: (e: unknown) => void; disabled?: boolean }) => <input type="checkbox" checked={checked} disabled={disabled} onChange={onChange} />,
    showNotification: api.notify,
    };
});
const tasks = vi.hoisted(() => ({
    query: vi.fn(), failed: false, loading: false,
    list: [
        { id: 'work-1', taskTitle: '核对架构', workItemType: 'requirement', status: 'pending', requirement: { id: 'req-1', title: 'REQ-3281 架构评审', spaceId: 'space-1' } },
        { id: 'work-2', taskTitle: '实现界面', workItemType: 'requirement', status: 'in_progress', requirement: { id: 'req-2', title: 'REQ-3282 前端开发', spaceId: 'space-2' } },
        { id: 'work-done', taskTitle: '已完成工作', workItemType: 'requirement', status: 'completed', requirement: { id: 'req-3', title: '历史工作', spaceId: 'space-1' } },
    ],
}));
vi.mock('@/api/workbenchApi', () => ({
    useWorkItemsQuery: (query: unknown, enabled: boolean, allPages: boolean) => {
        tasks.query(query, enabled);
        if (enabled) expect(allPages).toBe(true);
        return { data: tasks.failed || tasks.loading ? undefined : { list: tasks.list }, isError: tasks.failed, isFetching: tasks.loading };
    },
}));
beforeEach(() => { api.admin = false; api.canDelete = true; api.skills[0].enabled = true; api.put.mockClear(); api.readonly = false; api.skillsFailed = false; api.patch.mockClear(); api.deleteAgent.mockClear(); api.analyze.mockReset(); api.notify.mockClear(); tasks.failed = false; tasks.loading = false; tasks.query.mockClear(); });
function Location() { const location = useLocation(); return <output data-testid="location">{location.pathname}{location.search}</output>; }
function open() { render(<MemoryRouter initialEntries={['/agent-management?agent=a1&source=detail']}><AgentManagementPage /><Location /></MemoryRouter>); }
/** 编辑、升级、删除等管理操作在详情头部的「更多」菜单里（同需求详情）。 */
async function chooseMenuAction(name: string) {
    fireEvent.click(screen.getByRole('button', { name: '更多' }));
    fireEvent.click(await screen.findByText(name));
}
it('opens the Figma create flow from its URL state without mounting the detail drawer', () => {
    render(<MemoryRouter initialEntries={['/agent-management?createAgent=1']}><AgentManagementPage /><Location /></MemoryRouter>);
    expect(screen.getByRole('heading', { name: '新建 Agent' })).toBeTruthy();
    expect(screen.getByText('配置执行目标、Skills 和运行环境，再生成员工可读的 Agent 概览。')).toBeTruthy();
});
it('restores a linked detail and submits edited instruction only after confirmation', () => {
    api.readonly = false;
    open();
    expect(screen.getByTestId('agent-detail-drawer').getAttribute('data-width')).toBe(REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH);
    expect(screen.getByRole('heading', { name: '真实 Agent' })).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '指令' }));
    fireEvent.change(screen.getByLabelText('Agent 指令'), { target: { value: '修改后的指令' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(api.patch).not.toHaveBeenCalled();
    fireEvent.click(screen.getAllByRole('button', { name: '保存' }).slice(-1)[0]);
    expect(api.patch).toHaveBeenCalledWith({ id: 'a1', patch: { instruction: '修改后的指令' } }, expect.objectContaining({ onSuccess: expect.any(Function) }));
});
it('edits the Agent overview manually without an AI regeneration entry', async () => {
    open();
    await chooseMenuAction('编辑 Agent 概览');

    expect(screen.getByTestId('dialog-content').getAttribute('data-height')).toBe('574');

    expect(screen.queryByRole('textbox', { name: 'Agent 名称' })).toBeNull();
    expect(screen.queryByRole('textbox', { name: '编辑 Agent 指令' })).toBeNull();
    expect(screen.getByDisplayValue('原概览')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'AI 重新生成' })).toBeNull();
    expect(screen.queryByRole('textbox', { name: '能力 1 标题' })).toBeNull();
    expect(screen.queryByRole('textbox', { name: '效果 1 标题' })).toBeNull();
    expect(screen.queryByRole('textbox', { name: '用途说明' })).toBeNull();
    expect(screen.queryByRole('textbox', { name: '版本号' })).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: '一句话概览' }), { target: { value: '手动修改概览' } });
    fireEvent.change(screen.getByRole('textbox', { name: '需要提供' }), { target: { value: '新输入' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(api.patch).toHaveBeenCalledWith({ id: 'a1', patch: expect.objectContaining({ overview: expect.objectContaining({ oneLineOverview: '手动修改概览', requiredInputs: ['新输入'] }) }) }, expect.anything());
    expect(api.analyze).not.toHaveBeenCalled();
});
it('retains current bindings and submits added skills to the existing mutation', async () => {
    api.readonly = false;
    open();
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    expect(screen.getByText('绑定Skills')).toBeTruthy();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByText('新增 Skill')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '添加 Skill' }));
    await waitFor(() => expect((screen.getAllByRole('checkbox')[0] as HTMLInputElement).checked).toBe(true));
    fireEvent.click(screen.getAllByRole('checkbox')[1]);
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    fireEvent.click(screen.getAllByRole('button', { name: '保存' }).slice(-1)[0]);
    expect(api.put).toHaveBeenCalledWith({ skillIds: ['s1', 's2'], disabledSkillIds: [] }, expect.objectContaining({ onSuccess: expect.any(Function) }));
});
it('linked readonly agents expose bound skills without editable controls', async () => {
    api.readonly = true;
    open();
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    expect(screen.getAllByText('已有 Skill').length).toBeGreaterThan(0);
    expect(screen.queryByRole('checkbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '更多' }));
    expect(await screen.findByText('取消引用')).toBeTruthy();
    expect(screen.queryByText('编辑 Agent 概览')).toBeNull();
});

it('favorites the selected agent without closing its detail', () => {
    open();
    fireEvent.click(screen.getByRole('button', { name: '收藏' }));
    expect(api.favorite).toHaveBeenCalledWith({ id: 'a1', favorite: true }, expect.objectContaining({ onSuccess: expect.any(Function) }));
    expect(screen.getByRole('heading', { name: '真实 Agent' })).toBeTruthy();
});

it('keeps the detail open when Agent deletion is canceled', async () => {
    open();
    await chooseMenuAction('删除 Agent');
    expect(screen.getByRole('heading', { name: '删除 Agent' })).toBeTruthy();
    expect(screen.getByText('确认删除真实 Agent？')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.getByRole('heading', { name: '真实 Agent' })).toBeTruthy();
    expect(api.deleteAgent).not.toHaveBeenCalled();
});

it('deletes an Agent only after the shared confirmation action', async () => {
    open();
    await chooseMenuAction('删除 Agent');
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    expect(api.deleteAgent).toHaveBeenCalledWith('a1', expect.objectContaining({ onSuccess: expect.any(Function) }));
});

it('does not allow overwriting bindings when the binding query fails', () => {
    api.readonly = false;
    api.skillsFailed = true;
    open();
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    expect(screen.queryByRole('button', { name: '保存' })).toBeNull();
    expect(screen.getByText('Skill 加载失败')).toBeTruthy();
});

it('queries my unfinished tasks on demand, searches and navigates to the selected task', () => {
    open();
    expect(screen.getByTestId('agent-detail-drawer').getAttribute('data-scroll-unlocked')).toBe('false');
    expect(tasks.query.mock.calls.some(([, enabled]) => enabled)).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '在任务中使用' }));
    expect(screen.getByText('选择任务')).toBeTruthy();
    expect(screen.getByTestId('agent-detail-drawer').getAttribute('data-scroll-unlocked')).toBe('true');
    expect(tasks.query).toHaveBeenLastCalledWith(expect.objectContaining({
        conditions: [
            { spaceId: '', workItemType: 'requirement', field: 'assignee', op: 'in', values: ['$me'] },
            { spaceId: '', workItemType: 'requirement', field: 'workbenchGroupStatus', op: 'in', values: ['pending', 'in_progress'] },
        ],
        showTerminated: false,
    }), true);
    expect(screen.queryByText(/已完成工作/)).toBeNull();
    expect((screen.getByRole('button', { name: '进入任务' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByPlaceholderText('搜索任务编号或名称'), { target: { value: '3282' } });
    expect(screen.queryByText(/REQ-3281/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /REQ-3282/ }));
    fireEvent.click(screen.getByRole('button', { name: '进入任务' }));
    expect(screen.getByTestId('location').textContent).toBe('/project-space/requirements/req-2/work-items/work-2?spaceId=space-2&agentId=a1');
});
it('shows task query failures and prevents entering without a task', () => {
    tasks.failed = true;
    open();
    fireEvent.click(screen.getByRole('button', { name: '在任务中使用' }));
    expect(screen.getByText('任务加载失败')).toBeTruthy();
    expect((screen.getByRole('button', { name: '进入任务' }) as HTMLButtonElement).disabled).toBe(true);
});
it('shows task loading without losing the detail', () => {
    tasks.loading = true;
    open();
    fireEvent.click(screen.getByRole('button', { name: '在任务中使用' }));
    expect(screen.getByText('正在加载任务…')).toBeTruthy();
    expect(screen.getByRole('heading', { name: '真实 Agent' })).toBeTruthy();
});

it('shows an empty result when no unfinished task matches the search', () => {
    open();
    fireEvent.click(screen.getByRole('button', { name: '在任务中使用' }));
    fireEvent.change(screen.getByPlaceholderText('搜索任务编号或名称'), { target: { value: 'no-matching-task' } });
    expect(screen.getByText('暂无可用任务')).toBeTruthy();
    expect((screen.getByRole('button', { name: '进入任务' }) as HTMLButtonElement).disabled).toBe(true);
});
it('preserves the SkillHub selection callback including the original skill', () => {
    const skill = { skillId: 'skill-1', name: 'skill-one', displayName: '测试能力' } as SkillWithCardsItem;
    const onEnterTask = vi.fn();
    render(<UseSkillInTaskDialog open skill={skill} onOpenChange={vi.fn()} onEnterTask={onEnterTask} />);
    expect(screen.getByText('能力会被预选到任务中，但不会自动开始执行。')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /REQ-3281/ }));
    fireEvent.click(screen.getByRole('button', { name: '进入任务' }));
    expect(onEnterTask).toHaveBeenCalledWith(tasks.list[0], skill);
});


it('returns to the unfiltered list after creating an Agent without opening details', async () => {
    api.create.mockImplementation((_body, options) => options.onSuccess({ id: 'a1' }));
    api.analyze.mockResolvedValue({ overview: { oneLineOverview: '概览', capabilities: [], outcomes: [], suitableScenarios: [], unsuitableScenarios: [], requiredInputs: [], expectedOutputs: [] } });
    render(<MemoryRouter initialEntries={['/agent-management']}><AgentManagementPage /><Location /></MemoryRouter>);
    fireEvent.change(screen.getByPlaceholderText('搜索Agent'), { target: { value: '不会匹配' } });
    fireEvent.click(screen.getByRole('button', { name: '新建Agent' }));
    fireEvent.change(screen.getByPlaceholderText(/命名规范/), { target: { value: '真实 Agent' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.change(screen.getByLabelText('Agent 指令'), { target: { value: '执行任务' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '填入 AI 建议' })).toBeTruthy());
    fireEvent.click(screen.getByRole('button', { name: '填入 AI 建议' }));
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.click(screen.getByRole('button', { name: '发布' }));
    await waitFor(() => expect(screen.queryByRole('heading', { name: '新建 Agent' })).toBeNull());
    expect(screen.queryByTestId('agent-detail-drawer')).toBeNull();
    expect(screen.getByTestId('location').textContent).toBe('/agent-management');
    expect((screen.getByPlaceholderText('搜索Agent') as HTMLInputElement).value).toBe('');
    expect(screen.getByText('真实 Agent')).toBeTruthy();
});

it('refreshes usage records when the usage tab opens', () => {
    api.detailRefetch.mockClear();
    open();
    fireEvent.click(screen.getByRole('tab', { name: '使用记录' }));
    expect(api.detailRefetch).toHaveBeenCalledTimes(1);
});

it('keeps a disabled Skill bound and persists its switch state', () => {
    open();
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    const toggle = screen.getByRole('switch', { name: '启用 已有 Skill' });
    expect((toggle as HTMLInputElement).checked).toBe(true);
    fireEvent.click(toggle);
    expect((toggle as HTMLInputElement).checked).toBe(false);
    expect(screen.getByRole('button', { name: '移除 已有 Skill' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    fireEvent.click(screen.getAllByRole('button', { name: '保存' }).slice(-1)[0]);
    expect(api.put).toHaveBeenCalledWith({ skillIds: ['s1'], disabledSkillIds: ['s1'] }, expect.anything());
});

it('restores a disabled binding and allows enabling it again', () => {
    api.skills[0].enabled = false;
    open();
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    const toggle = screen.getByRole('switch', { name: '启用 已有 Skill' });
    expect((toggle as HTMLInputElement).checked).toBe(false);
    fireEvent.click(toggle);
    expect((toggle as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    fireEvent.click(screen.getAllByRole('button', { name: '保存' }).slice(-1)[0]);
    expect(api.put).toHaveBeenCalledWith({ skillIds: ['s1'], disabledSkillIds: [] }, expect.anything());
});

it('discards picker changes on cancel and filters available Skills', () => {
    open();
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    fireEvent.click(screen.getByRole('button', { name: '添加 Skill' }));
    expect(screen.getByText('选择一个工作区 skill 分配给该智能体。')).toBeTruthy();
    fireEvent.change(screen.getByPlaceholderText('搜索Skill编号或名称'), { target: { value: '新增' } });
    expect(screen.getAllByRole('checkbox')).toHaveLength(1);
    fireEvent.click(screen.getByRole('checkbox'));
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.queryByRole('button', { name: '移除 新增 Skill' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '添加 Skill' }));
    expect((screen.getByPlaceholderText('搜索Skill编号或名称') as HTMLInputElement).value).toBe('');
    expect((screen.getAllByRole('checkbox')[1] as HTMLInputElement).checked).toBe(false);
});

it('hides deletion when the backend denies deletion permission', async () => {
    api.canDelete = false;
    open();
    fireEvent.click(screen.getByRole('button', { name: '更多' }));
    expect(await screen.findByText('编辑 Agent 概览')).toBeTruthy();
    expect(screen.queryByText('删除 Agent')).toBeNull();
    expect(screen.queryByText('取消引用')).toBeNull();
});

it('only exposes overview fields and only patches overview content', async () => {
    open();
    await chooseMenuAction('编辑 Agent 概览');
    for (const label of ['Agent 名称', '编辑 Agent 指令', '版本号']) {
        expect(screen.queryByRole('textbox', { name: label })).toBeNull();
    }
    expect(document.querySelector('#agent-edit-scene')).toBeNull();
    // 只统计编辑弹窗内的输入框，列表搜索框不在其中。
    expect(within(screen.getByRole('dialog')).getAllByRole('textbox')).toHaveLength(5);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(Object.keys(api.patch.mock.calls[0][0].patch).sort()).toEqual(['overview']);
});

it('lets a system admin upgrade a personal Agent and refresh its entry', async () => {
    api.admin = true;
    open();
    await chooseMenuAction('升级为组织级');
    expect(api.patch).toHaveBeenCalledWith({ id: 'a1', patch: { scopeType: 'PUBLIC' } }, expect.objectContaining({ onSuccess: expect.any(Function), onError: expect.any(Function) }));
});
it.each([{ admin: false, linked: false }, { admin: true, linked: true }])('hides organization upgrade for $admin admin / $linked linked', ({ admin, linked }) => {
    api.admin = admin;
    api.readonly = linked;
    open();
    // 有菜单时展开后核对；没有任何可用操作时菜单本身不出现。
    const more = screen.queryByRole('button', { name: '更多' });
    if (more) fireEvent.click(more);
    expect(screen.queryByText('升级为组织级')).toBeNull();
});

it('enables newly added Skills while preserving existing disabled bindings', () => {
    api.skills[0].enabled = false;
    open();
    fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
    expect((screen.getByRole('switch', { name: '启用 已有 Skill' }) as HTMLInputElement).checked).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '添加 Skill' }));
    fireEvent.click(screen.getAllByRole('checkbox')[1]);
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    expect((screen.getByRole('switch', { name: '启用 已有 Skill' }) as HTMLInputElement).checked).toBe(false);
    expect((screen.getByRole('switch', { name: '启用 新增 Skill' }) as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    fireEvent.click(screen.getAllByRole('button', { name: '保存' }).slice(-1)[0]);
    expect(api.put).toHaveBeenCalledWith({ skillIds: ['s1', 's2'], disabledSkillIds: ['s1'] }, expect.anything());
});

it('keeps the original Agent tabs without a field-output binding entry', () => {
    api.admin = true;
    open();
    expect(screen.queryByRole('tab', { name: '字段产出' })).toBeNull();
    expect(screen.getByRole('tab', { name: '指令' })).toBeTruthy();
    expect(screen.getByRole('tab', { name: '能力配置' })).toBeTruthy();
});
it('keeps linked platform Agent details without a field-output binding entry', () => {
    api.admin = true;
    api.readonly = true;
    open();
    expect(screen.queryByRole('tab', { name: '字段产出' })).toBeNull();
    expect(screen.getByRole('tab', { name: '版本说明' })).toBeTruthy();
});
