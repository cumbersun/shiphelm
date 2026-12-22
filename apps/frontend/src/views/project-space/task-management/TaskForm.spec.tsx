vi.mock('@/views/requirement-lifecycle/work-item-execution-v5/MulticaHeaderButton', () => ({
    MulticaHeaderButton: ({ target, disabledReason }: { target: { type: string; id: string }; disabledReason: string }) => <button aria-label="Multica" disabled={Boolean(disabledReason)} title={disabledReason} data-target={`${target.type}:${target.id}`}>Multica</button>,
}));
vi.mock('@/views/requirement-lifecycle/work-item-execution-v5/WorkItemRequirementStagePanel', () => ({
    MulticaBindingPanel: ({ target, issueTitle }: { target: { type: string; id: string }; issueTitle: string }) => <div data-testid="mission-multica-binding" data-target={`${target.type}:${target.id}`}>{issueTitle}</div>,
}));
vi.mock('@/api/requirementApi', async importOriginal => ({...await importOriginal<typeof import('@/api/requirementApi')>(), useRequirementQuery: () => ({data: undefined})}));
import { showNotification } from '@gate/gate-ui';
import { copyText } from '@/utils/clipboard';
import { describe, test, expect, vi, beforeEach } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createTaskFake } from './taskManagementFake';
import { newTaskDraft, type IndependentTask } from './taskManagementModel';
import type { TaskGateway } from './taskManagementGateway';
import { TaskDrawer, TaskForm } from './TaskDrawer';
import { MemoryRouter } from 'react-router-dom';
vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn() }));
vi.mock('@/utils/errorToast', async importOriginal => ({ ...(await importOriginal<typeof import('@/utils/errorToast')>()), wasErrorToastShown: () => false }));
const runtime = vi.hoisted(() => ({ gateway: undefined as TaskGateway | undefined, refresh: vi.fn(async () => {}) }));
vi.mock('./taskManagementRuntime', () => ({ taskMockEnabled: true, getTaskGateway: async () => runtime.gateway, useRefreshTasks: () => runtime.refresh }));
vi.mock('./useTaskPeople', () => ({ useTaskPeople: (context: any) => ({ options: [{ value: context.userId, label: context.userName }, {value: 'me', label: '我'}, {value: 'demo-colleague', label: '示例协作者'}].filter((item, index, all) => all.findIndex(other => other.value === item.value) === index), onSearch: vi.fn(), loading: false, error: '', retry: vi.fn() }) }));
vi.mock('./useTaskMetadata', () => ({ useTaskMetadata: () => ({ businessLines: [{ value: 'demo-business', label: '示例业务线' }], iterations: [{ value: 'demo-iteration', label: '示例迭代' }], iterationEnabled: true, businessLoading: false, iterationLoading: false, error: '', retry: vi.fn() }) }));
const context = { spaceId: 's', userId: 'me', userName: '我' };
let gateway: TaskGateway;
beforeEach(() => { gateway = createTaskFake(); runtime.gateway = gateway; runtime.refresh.mockClear(); });
async function mount(task?: Awaited<ReturnType<TaskGateway['create']>>, user = context) {
    const close = vi.fn();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><TaskForm context={user} task={task} options={await gateway.options(context)} onClose={close} /></QueryClientProvider>);
    return close;
}
const task = () => gateway.create(context, { ...newTaskDraft(context), title: '独立任务', businessLineId: 'demo-business' });
test.each(['pending', 'in_progress'] as const)('未选验收结果时拦截完成并保持原状态 %s', async status => {
    const source = { ...await task(), status, taskType: 'acceptance' as const, acceptance: { requirementId: 'req', role: 'owner' as const, reviewerId: 'me', assignmentState: 'assigned' as const,
            result: null, resultVersion: 0, canSubmitAcceptance: true, canComplete: true, canManage: false } };
    const write = vi.spyOn(gateway, 'update');
    await mount(source);
    fireEvent.change(screen.getByLabelText('状态'), { target: { value: 'completed' } });
    expect(screen.getByRole('alert').textContent).toContain('请先选择验收结果');
    expect(screen.getByRole('alert').textContent).not.toContain('acceptance operation invalid');
    expect((screen.getByLabelText('状态') as HTMLSelectElement).value).toBe(status);
    expect(write).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '重试保存' })).toBeNull();
    const results = screen.getByRole('radiogroup', { name: '验收结果' });
    const scroll = vi.fn();
    results.scrollIntoView = scroll;
    fireEvent.click(screen.getByRole('button', { name: '去选择' }));
    expect(scroll).toHaveBeenCalledWith({ block: 'center' });
    expect(document.activeElement).toBe(results.querySelector('input'));
});
test.each([['pending', 'in_progress'], ['in_progress', 'pending']] as const)('未选验收结果允许 %s → %s 并保存', async (status, next) => {
    const source = { ...await task(), status, taskType: 'acceptance' as const, acceptance: { requirementId: 'req', role: 'owner' as const, reviewerId: 'me', assignmentState: 'assigned' as const,
            result: null, resultVersion: 0, canSubmitAcceptance: true, canComplete: true, canManage: false } };
    const write = vi.spyOn(gateway, 'update').mockResolvedValue({ ...source, status: next, version: 2 });
    await mount(source);
    fireEvent.change(screen.getByLabelText('状态'), { target: { value: next } });
    await waitFor(() => expect(write).toHaveBeenCalledOnce());
    expect(write.mock.calls[0][3].status).toBe(next);
    expect((screen.getByLabelText('状态') as HTMLSelectElement).value).toBe(next);
    expect(screen.queryByRole('alert')).toBeNull();
});
describe('任务表单可观察出口', () => {
    test('非经办人的提醒引导查看结果，结果刷新后清除提醒', async () => {
        const source = { ...await task(), taskType: 'acceptance' as const, acceptance: { requirementId: 'req', role: 'owner' as const, reviewerId: 'other', assignmentState: 'assigned' as const,
                result: null, resultVersion: 0, canSubmitAcceptance: false, canComplete: false, canManage: true } };
        const options = await gateway.options(context);
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const view = (value: IndependentTask) =>
            <QueryClientProvider client={client}><TaskForm context={context} task={value} options={options} onClose={() => {}} /></QueryClientProvider>;
        const rendered = render(view(source));
        fireEvent.change(screen.getByLabelText('状态'), { target: { value: 'completed' } });
        expect(screen.getByRole('alert').textContent).toContain('请由经办人选择');
        expect(screen.queryByRole('button', { name: '去选择' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '查看验收结果' }));
        expect(document.activeElement).toBe(screen.getByRole('radiogroup', { name: '验收结果' }));
        rendered.rerender(view({ ...source, acceptance: { ...source.acceptance, result: 'passed', resultVersion: 1 } }));
        await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    });
    test('窄侧栏排期显示紧凑日期，进入编辑后不重复展示触发器', async () => {
        const item = await task();
        await mount({ ...item, startDate: '2026-09-18', endDate: '2026-09-19' });
        const trigger = screen.getByRole('button', { name: '编辑任务排期' });
        expect(trigger.textContent).toBe('09/18 ~ 09/19');
        expect(trigger.getAttribute('title')).toBe('2026-09-18 ~ 2026-09-19');
        fireEvent.click(trigger);
        expect(screen.queryByRole('button', { name: '编辑任务排期' })).toBeNull();
        expect(screen.getByLabelText('任务排期')).toBeTruthy();
    });
    test('跨年排期保留年份以区分日期', async () => {
        await mount({ ...await task(), startDate: '2026-12-31', endDate: '2027-01-02' });
        expect(screen.getByRole('button', { name: '编辑任务排期' }).textContent).toBe('26/12/31 ~ 27/01/02');
    });

    test('详情评论区不受新建表单样式影响', async () => {
        await mount(await task());
        expect(screen.getByLabelText('评论内容').closest('.ant-form')).toBeNull();
    });

    test('新建复用需求富文本表单并保留富文本内容', async () => {
        await mount();
        expect(screen.getByText('任务描述')).toBeTruthy();
        if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '富文本任务' } });
        fireEvent.change(screen.getByLabelText('任务描述编辑器'), { target: { value: '<p><strong>任务目标</strong></p>' } });
        fireEvent.change(screen.getByLabelText('主导业务线 *'), { target: { value: 'demo-business' } });
        fireEvent.click(screen.getByText('创建'));
        await waitFor(async () => expect((await gateway.list(context))[0]?.description).toBe('<p><strong>任务目标</strong></p>'));
    });
    test('标题校验显示在字段内，提交错误显示在底部操作区', async () => {
        await mount();
        if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '临时标题' } });
        if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '' } });
        expect(screen.getByText(/任务名称必填/).closest('.ant-form-item')).not.toBeNull();
        expect(document.querySelector('main > .task-error')).toBeNull();
    });
    test('新建必填、默认值与成功出口', async () => {
        const close = await mount();
        expect((screen.getByText('创建') as HTMLButtonElement).disabled).toBe(true);
        expect(screen.getByLabelText('状态').textContent).toContain('待处理');
        expect(screen.getByLabelText('状态').textContent).not.toContain('已取消');
        if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '新任务' } });
        fireEvent.change(screen.getByLabelText('主导业务线 *'), { target: { value: 'demo-business' } });
        fireEvent.click(screen.getByText('创建'));
        await waitFor(() => expect(close).toHaveBeenCalledOnce());
        const rows = await gateway.list(context);
        expect(rows).toHaveLength(1); expect(rows[0].estimate).toBeNull(); expect(rows[0].priority).toBe('P2');
    });
    test('创建失败保留用户输入，重试只提交一次', async () => {
        const create = vi.spyOn(gateway, 'create').mockRejectedValueOnce(new Error('网络失败'));
        await mount();
        if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '不能丢失的草稿' } });
        fireEvent.change(screen.getByLabelText('主导业务线 *'), { target: { value: 'demo-business' } });
        fireEvent.click(screen.getByText('创建')); fireEvent.click(screen.getByText('创建'));
        await screen.findByRole('alert'); expect(create).toHaveBeenCalledTimes(1);
        expect((screen.getByLabelText('任务名称') as HTMLInputElement).value).toBe('不能丢失的草稿');
        fireEvent.click(screen.getByText('创建'));
        await waitFor(() => expect(create).toHaveBeenCalledTimes(2));
        expect(await gateway.list(context)).toHaveLength(1);
    });
    test('更多菜单在浮层显示，选择删除后关闭菜单并二次确认', async () => {
        await mount(await task());
        expect(screen.queryByRole('button', { name: '删除任务' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '更多操作' }));
        const item = await screen.findByRole('button', { name: '删除任务' });
        expect(item.closest('.mission-detail-header')).toBeNull();
        fireEvent.click(item);
        expect(screen.queryByRole('button', { name: '删除任务' })).toBeNull();
        expect(screen.getByRole('dialog', { name: '删除任务' })).toBeTruthy();
    });
    test('详情恢复本地工具；保存仅影响本任务', async () => {
        const original = await task(); await mount(original);
        expect(screen.getByRole('button', { name: '本地工具' })).not.toBeNull(); expect(screen.queryByText('创建时间')).not.toBeNull();
        if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '修改标题' } });
    fireEvent.blur(screen.getByLabelText('任务名称'));
        expect(screen.queryByRole('button', { name: '保存' })).toBeNull();
        await waitFor(async () => expect((await gateway.get(context, original.id)).title).toBe('修改标题'));
        expect(runtime.refresh).toHaveBeenCalled();
    });
    test('文档按需添加，评论框固定在滚动内容之外', async () => {
        await mount(await task());
        expect(screen.queryByLabelText('链接地址')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '添加文档' }));
        expect(screen.queryByLabelText('链接地址')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
        expect(screen.getByLabelText('链接地址')).toBeTruthy();
        expect(screen.getByLabelText('评论内容').closest('main')).toBeNull();
        const picker = screen.getByLabelText('选择任务文档');
        const openPicker = vi.spyOn(picker, 'click');
        fireEvent.click(screen.getByRole('button', { name: '添加文档' }));
        fireEvent.click(screen.getByRole('button', { name: '上传文档' }));
        expect(openPicker).toHaveBeenCalledOnce();
        expect(screen.queryByLabelText('链接地址')).toBeNull();
        openPicker.mockRestore();
    });
    test('已通过后端资源权限返回的任务允许编辑和删除', async () => {
        const original = await task(); const assigned = await gateway.update(context, original.id, original.version, { ...original, assigneeId: 'other' });
        await mount(assigned, { ...context, userId: 'other' });
        expect(screen.getByRole('button', { name: '更多操作' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '编辑任务名称' }).getAttribute('aria-disabled')).toBe('false');
    });
    test('已完成状态冻结，描述仍可维护', async () => {
        const original = await task(); const completed = await gateway.update(context, original.id, original.version, { ...original, status: 'completed' });
        await mount(completed);
        expect((screen.getByLabelText('状态') as HTMLSelectElement).disabled).toBe(true);
        fireEvent.click(screen.getByText('暂无描述'));
        expect((screen.getByLabelText('任务描述编辑器') as HTMLTextAreaElement).disabled).toBe(false);
        expect(screen.getByRole('button', { name: '更多操作' })).toBeTruthy();
    });
    test('删除有二次确认，评论失败保留内容', async () => {
        const original = await task(); await mount(original);
        vi.spyOn(gateway, 'comment').mockRejectedValueOnce(new Error('评论失败'));
        fireEvent.change(screen.getByLabelText('评论内容'), { target: { value: '待发送评论' } });
        fireEvent.click(screen.getByText('发送')); await screen.findByRole('alert');
        expect((screen.getByLabelText('评论内容') as HTMLTextAreaElement).value).toBe('待发送评论');
        fireEvent.click(screen.getByRole('button', { name: '更多操作' }));
        fireEvent.click(await screen.findByRole('button', { name: '删除任务' })); expect(await gateway.list(context)).toHaveLength(1);
        fireEvent.click(screen.getByText('确认删除'));
        await waitFor(async () => expect(await gateway.list(context)).toHaveLength(0));
    });
    test('删除无权限时仅显示错误 toast，不展示详情错误条', async () => {
        const original = await task();
        await mount(original);
        let releaseRefresh = () => {};
        runtime.refresh.mockImplementation(() => new Promise<void>(resolve => { releaseRefresh = resolve; }));
        vi.spyOn(gateway, 'remove').mockRejectedValueOnce(new Error('仅任务创建人、所属空间管理员或系统管理员可删除该任务。'));
        try {
            fireEvent.click(screen.getByRole('button', { name: '更多操作' }));
            fireEvent.click(await screen.findByRole('button', { name: '删除任务' }));
            fireEvent.click(screen.getByText('确认删除'));
            await waitFor(() => expect(showNotification).toHaveBeenCalledWith({ type: 'error', message: '仅任务创建人、所属空间管理员或系统管理员可删除该任务。' }));
            expect(screen.queryByRole('alert')).toBeNull();
            await waitFor(() => expect((screen.getByText('确认删除') as HTMLButtonElement).disabled).toBe(false));
            fireEvent.click(screen.getByRole('button', { name: '取消' }));
            expect(screen.queryByRole('dialog', { name: '删除任务' })).toBeNull();
            expect(await gateway.list(context)).toHaveLength(1);
        } finally {
            releaseRefresh();
            runtime.refresh.mockImplementation(async () => {});
        }
    });
});

test.each(['completed', 'canceled'] as const)('终态 %s 不能发起本地执行', async status => {
    await mount({ ...await task(), status });
    expect((screen.getByRole('button', { name: '本地工具' }) as HTMLButtonElement).disabled).toBe(true);
});
test('未保存的任务修改禁止直接发起执行', async () => {
    await mount(await task());
    expect((screen.getByRole('button', { name: '本地工具' }) as HTMLButtonElement).disabled).toBe(false);
    if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '未保存' } });
    expect((screen.getByRole('button', { name: '本地工具' }) as HTMLButtonElement).disabled).toBe(true);
});

test('详情连续修改自动保存并使用最新版本，不回退到旧属性', async () => {
    const original = await task();
    await mount(original);
    if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '最新标题' } });
    fireEvent.blur(screen.getByLabelText('任务名称'));
    await waitFor(async () => expect((await gateway.get(context, original.id)).title).toBe('最新标题'));
    await waitFor(() => expect(screen.queryByRole('textbox', { name: '任务名称' })).toBeNull());
    expect(screen.getByRole('button', { name: '编辑任务名称' }).textContent).toContain('最新标题');
    fireEvent.change(screen.getByLabelText('优先级 *'), { target: { value: 'P1' } });
    await waitFor(async () => expect(await gateway.get(context, original.id)).toMatchObject({ title: '最新标题', priority: 'P1' }));
});
test('自动保存失败保留修改，手动重试成功，无统一保存按钮', async () => {
    const original = await task();
    const update = vi.spyOn(gateway, 'update').mockRejectedValueOnce(new Error('保存失败'));
    await mount(original);
    if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '保留我的修改' } });
    fireEvent.blur(screen.getByLabelText('任务名称'));
    await screen.findByText('保存失败，请按 Enter 重试');
    expect((screen.getByLabelText('任务名称') as HTMLInputElement).value).toBe('保留我的修改');
    expect(update).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button', { name: '保存' })).toBeNull();
    fireEvent.keyDown(screen.getByLabelText('任务名称'), { key: 'Enter' });
    await waitFor(async () => expect((await gateway.get(context, original.id)).title).toBe('保留我的修改'));
});

test('标题输入期间不保存，失焦后才提交', async () => {
    const original = await task();
    const update = vi.spyOn(gateway, 'update');
    await mount(original);
    if (screen.queryByRole('button', { name: '编辑任务名称' })) fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '失焦保存标题' } });
    await new Promise(resolve => setTimeout(resolve, 500));
    expect(update).not.toHaveBeenCalled();
    fireEvent.blur(screen.getByLabelText('任务名称'));
    await waitFor(async () => expect((await gateway.get(context, original.id)).title).toBe('失焦保存标题'));
});

test('描述编辑期间不保存，失焦后提交正文', async () => {
    const original = await task();
    const update = vi.spyOn(gateway, 'update');
    await mount(original);
    fireEvent.click(screen.getByText('暂无描述'));
    fireEvent.change(screen.getByLabelText('任务描述编辑器'), { target: { value: '<p>新的描述</p>' } });
    await new Promise(resolve => setTimeout(resolve, 500));
    expect(update).not.toHaveBeenCalled();
    fireEvent.blur(screen.getByLabelText('任务描述编辑器'));
    await waitFor(async () => expect((await gateway.get(context, original.id)).description).toBe('<p>新的描述</p>'));
});

test('描述链接只打开链接，不误进入编辑器', async () => {
    const item = { ...await task(), description: '<p><a href="https://example.com/doc">关联文档</a></p>' };
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    await mount(item);
    fireEvent.click(screen.getByText('关联文档'));
    expect(open).toHaveBeenCalledWith('https://example.com/doc', '_blank', 'noopener,noreferrer');
    expect(screen.queryByLabelText('任务描述编辑器')).toBeNull();
});

test('标题 Escape 取消编辑且不关闭详情、不提交修改', async () => {
    const original = await task();
    const update = vi.spyOn(gateway, 'update');
    const close = await mount(original);
    fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
    const input = screen.getByLabelText('任务名称');
    fireEvent.focus(input);
    fireEvent.change(input, { target: { value: '放弃的标题' } });
    fireEvent.keyDown(input, { key: 'Escape' });
    fireEvent.blur(input);
    expect(screen.queryByRole('textbox', { name: '任务名称' })).toBeNull();
    expect(screen.getByRole('button', { name: '编辑任务名称' }).textContent).toContain(original.title);
    expect(close).not.toHaveBeenCalled();
    expect(update).not.toHaveBeenCalled();
});
test('属性面板可以展开与收起，评论仍固定在主滚动区域之外', async () => {
    await mount(await task());
    fireEvent.click(screen.getByRole('button', { name: '显示属性' }));
    expect(screen.getByRole('button', { name: '隐藏属性' }).getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: '收起属性' }));
    expect(screen.getByRole('button', { name: '显示属性' }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByLabelText('评论内容').closest('main')).toBeNull();
});

test.each([true, false])('复制任务链接提供反馈，且不触发任务刷新：%s', async (success) => {
    vi.mocked(copyText).mockResolvedValue(success);
    vi.mocked(showNotification).mockClear();
    const item = await task();
    await mount(item);
    runtime.refresh.mockClear();
    fireEvent.click(screen.getByRole('button', { name: '复制链接' }));
    await waitFor(() => expect(copyText).toHaveBeenCalled());
    const url = new URL(vi.mocked(copyText).mock.calls[vi.mocked(copyText).mock.calls.length - 1][0]);
    expect(url.pathname).toBe('/project-space/tasks');
    expect(url.searchParams.get('independentTask')).toBe(item.id);
    expect(url.searchParams.get('spaceId')).toBe(context.spaceId);
    await waitFor(() => expect(showNotification).toHaveBeenCalledWith({ type: success ? 'success' : 'error', message: success ? '链接已复制' : '复制失败，请重试' }));
    expect(runtime.refresh).not.toHaveBeenCalled();
});

test('预估工时输入期间不保存，失焦后保存最终的一位小数', async () => {
    const original = await task();
    const update = vi.spyOn(gateway, 'update');
    await mount(original);
    const input = screen.getByLabelText('预估工时（人天）');
    fireEvent.change(input, { target: { value: '1' } });
    fireEvent.change(input, { target: { value: '1.5' } });
    await new Promise(resolve => setTimeout(resolve, 450));
    expect(update).not.toHaveBeenCalled();
    fireEvent.blur(input);
    await waitFor(async () => expect((await gateway.get(context, original.id)).estimate).toBe(1.5));
    expect(update).toHaveBeenCalledTimes(1);
});

test.each(['completed', 'canceled'] as const)('终态 %s 不提供上传文档或添加链接入口', async status => {
    const original = await task();
    const terminal = await gateway.update(context, original.id, original.version, { ...original, status });
    await mount(terminal);
    expect(screen.queryByRole('button', { name: '添加文档' })).toBeNull();
    expect(screen.queryByLabelText('选择任务文档')).toBeNull();
    expect(screen.queryByRole('button', { name: '添加链接' })).toBeNull();
    expect(screen.queryByLabelText('链接地址')).toBeNull();
});

test('验收任务复用普通详情编辑、状态、工具与删除入口，额外展示验收结果', async () => {
    const source = { ...await task(), creatorId: '', creatorName: '系统', taskType: 'acceptance' as const, version: 1,
        title: '【产品验收复核】REQ-7193 验收示例', description: '<p><a href="https://codrive.test/board/req">需求链接</a></p>',
        acceptance: { requirementId: 'req', role: 'owner' as const, reviewerId: 'me', assignmentState: 'assigned' as const, result: 'passed' as const, resultVersion: 1, canSubmitAcceptance: true, canComplete: true, canManage: false },
        permissions: {edit: true, delete: true},
    };
    const write = vi.spyOn(gateway, 'update').mockImplementation(async (_context, _id, _version, draft) => ({...source, ...draft, version: 2}));
    await mount(source);
    expect(screen.getByText('Codrive')).toBeTruthy();
    expect(screen.getByRole('link', {name:'验收示例 · REQ-7193'}).closest('.mission-acceptance-source-row')).toBeTruthy();
    expect(screen.getByRole('radiogroup', {name: '验收结果'})).toBeTruthy();
    expect((screen.getByLabelText('任务标题') as HTMLInputElement).disabled).toBe(false);
    expect((screen.getByLabelText('经办人 *') as HTMLSelectElement).disabled).toBe(false);
    expect((screen.getByRole('button', {name: '编辑任务排期'}) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getByRole('button', {name: '本地工具'})).toBeTruthy();
    expect(screen.queryByRole('button', {name: '开始任务'})).toBeNull();
    expect(screen.queryByRole('button', {name: '完成任务'})).toBeNull();
    fireEvent.change(screen.getByLabelText('任务标题'), {target: {value: '修改后的任务'}});
    fireEvent.change(screen.getByLabelText('状态'), {target: {value: 'completed'}});
    await waitFor(() => expect(write).toHaveBeenCalled());
    expect(write.mock.calls[write.mock.calls.length - 1]?.[3]).toMatchObject({title: '修改后的任务', status: 'completed', assigneeId: 'me'});
    fireEvent.click(screen.getByRole('button', {name: '更多操作'}));
    expect(await screen.findByRole('button', {name: '删除任务'})).toBeTruthy();
});

test.each(['pending', 'completed', 'canceled'] as const)('验收文档入口沿用普通任务的状态限制 %s', async status => {
    await mount({...await task(), taskType:'acceptance', status,
        acceptance:{requirementId:'req',role:'owner',reviewerId:'me',assignmentState:'assigned',result:null,resultVersion:0,canSubmitAcceptance:false,canComplete:false,canManage:false,canManageDocuments:false},permissions:{edit:true,delete:true}});
    expect(Boolean(screen.queryByRole('button',{name:'添加文档'}))).toBe(status === 'pending');
});

test('验收估分清空和失败重试沿用普通保存入口', async () => {
    const source={...await task(),taskType:'acceptance' as const,version:2,estimate:1.5,
        acceptance:{requirementId:'req',role:'owner' as const,reviewerId:'me',assignmentState:'assigned' as const,result:null,resultVersion:0,canSubmitAcceptance:true,canComplete:true,canManage:false},permissions:{edit:true,delete:true}};
    const write=vi.spyOn(gateway,'update').mockRejectedValueOnce(new Error('网络暂不可用')).mockResolvedValue({...source,estimate:null,version:3});
    await mount(source);
    const estimate=screen.getByLabelText('估分（人天）');
    fireEvent.change(estimate,{target:{value:''}});fireEvent.blur(estimate);
    await screen.findByText('网络暂不可用');
    expect(write.mock.calls[0][3]).toMatchObject({estimate:null});
    fireEvent.click(screen.getByRole('button',{name:'重试保存'}));
    await waitFor(()=>expect(write).toHaveBeenCalledTimes(2));
});

describe('验收详情刷新后的访问控制', () => {
    test.each([403, 404])('已打开的验收任务刷新返回 %s 时移除旧详情和操作', async status => {
        const source = { ...await task(), taskType: 'acceptance' as const, acceptance: { requirementId: 'req', role: 'owner' as const, reviewerId: 'me', assignmentState: 'assigned' as const, result: null, resultVersion: 0, canSubmitAcceptance: true, canComplete: true, canManage: false } };
        const get = vi.spyOn(gateway, 'get').mockResolvedValue(source);
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0, gcTime: Infinity } } });
        render(<MemoryRouter><QueryClientProvider client={client}><TaskDrawer context={context} taskId={source.id} onClose={vi.fn()} /></QueryClientProvider></MemoryRouter>);
        await screen.findByRole('radiogroup', { name: '验收结果' });
        get.mockRejectedValue(Object.assign(new Error('不可访问'), { status }));
        await act(async () => { await client.invalidateQueries({ queryKey: ['independent-tasks', context.spaceId, context.userId, source.id] }); });
        expect(await screen.findByText(status === 403 ? '没有权限查看该任务' : '任务不存在或已删除')).toBeTruthy();
        expect(screen.queryByRole('radiogroup', { name: '验收结果' })).toBeNull();
        expect(screen.queryByRole('link', { name: /需求链接/ })).toBeNull();
        expect(get).toHaveBeenCalledTimes(2);
        get.mockResolvedValue(source);
        await act(async () => { await client.invalidateQueries({ queryKey: ['independent-tasks', context.spaceId, context.userId, source.id] }); });
        expect(await screen.findByRole('radiogroup', { name: '验收结果' })).toBeTruthy();
        expect(screen.queryByText(status === 403 ? '没有权限查看该任务' : '任务不存在或已删除')).toBeNull();
        client.clear();
    });
});


test('已完成的验收任务可以通过状态选择器改为处理中并保存', async () => {
    const source = {...await task(), taskType: 'acceptance' as const, version: 2, status: 'completed' as const,
        acceptance: {requirementId: 'req', role: 'owner' as const, reviewerId: 'me', assignmentState: 'assigned' as const,
            result: 'passed' as const, resultVersion: 1, canSubmitAcceptance: true, canComplete: false, canManage: false},
        permissions: {edit: true, delete: true}};
    const write = vi.spyOn(gateway, 'update').mockImplementation(async (_context, _id, _version, draft) => ({...source, ...draft, version: 3}));
    await mount(source);
    expect((screen.getByLabelText('状态') as HTMLSelectElement).disabled).toBe(false);
    fireEvent.change(screen.getByLabelText('状态'), {target: {value: 'in_progress'}});
    await waitFor(() => expect(write).toHaveBeenCalledWith(context, source.id, 2, expect.objectContaining({status: 'in_progress'})));
});

test('普通任务传递真实 Mission 目标，完成态保留绑定入口', async () => {
    const value = { ...await task(), missionNo: 'MIS-11304', status: 'completed' as const };
    await mount(value);
    const button = screen.getByRole('button', { name: 'Multica' }) as HTMLButtonElement;
    expect(button.dataset.target).toBe(`mission:${value.id}`);
    expect(button.disabled).toBe(true);
    expect(button.title).toBe('任务已完成');
    expect(screen.getByTestId('mission-multica-binding').dataset.target).toBe(`mission:${value.id}`);
    expect(screen.getByTestId('mission-multica-binding').textContent).toBe('[Codrive] MIS-11304 独立任务');
});

test('验收任务不展示普通任务 Multica 入口', async () => {
    await mount({ ...await task(), taskType: 'acceptance' });
    expect(screen.queryByRole('button', { name: 'Multica' })).toBeNull();
    expect(screen.queryByTestId('mission-multica-binding')).toBeNull();
});
