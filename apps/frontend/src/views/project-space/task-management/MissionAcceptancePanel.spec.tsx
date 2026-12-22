import { beforeEach, describe, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
const boundary = vi.hoisted(() => ({ save: vi.fn(), action: vi.fn(), refresh: vi.fn() }));
vi.mock('@/api/taskMissionApi', () => ({ saveMissionAcceptanceResult: boundary.save, applyMissionAcceptanceAction: boundary.action }));
vi.mock('./taskManagementRuntime', () => ({ useRefreshTasks: () => boundary.refresh }));
import { MissionAcceptancePanel } from './MissionAcceptancePanel';
import { missionToTask } from './missionTaskGateway';
import type { MissionData } from '@/api/taskMissionApi';
import type { IndependentTask } from './taskManagementModel';
const context = { spaceId: 'space', userId: 'reviewer', userName: '复核人' };
const mission = (overrides: Partial<MissionData> = {}): MissionData => ({ id: 'mission', missionNo: 'MIS-1', spaceId: 'space', taskType: 'acceptance', title: '验收复核', description: 'https://codrive.test/board/req', priority: 'P2', status: 'pending', iterationId: '', estimateDays: 1.5, plannedStartAt: null, plannedEndAt: null, startedAt: null, completedAt: null, businesses: [], members: [], createdBy: '', creator: {userId: '', memberType: ''}, updatedBy: '', createdAt: '', updatedAt: '', acceptance: { requirementId: 'req', role: 'owner', reviewerId: 'reviewer', assignmentState: 'assigned', result: null, resultVersion: 0, canSubmitAcceptance: true, canComplete: true, canManage: false }, ...overrides });
function mount(task: IndependentTask = missionToTask(mission(), context)) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const view = render(<QueryClientProvider client={client}><MissionAcceptancePanel task={task} context={context} /></QueryClientProvider>);
    return { client, ...view };
}
beforeEach(() => { vi.clearAllMocks(); boundary.save.mockReset(); boundary.action.mockReset(); boundary.refresh.mockReset().mockResolvedValue(undefined); });
describe('验收结果保存后自动完成任务', () => {
    test('保存成功立即结束转圈，不等待慢速列表和动态刷新', async () => {
        let finishRefresh!: () => void;
        boundary.refresh.mockImplementationOnce(() => new Promise<void>(resolve => { finishRefresh = resolve; }));
        boundary.save
            .mockResolvedValueOnce({ result: 'passed', resultVersion: 1, status: 'completed' })
            .mockResolvedValueOnce({ result: 'failed', resultVersion: 2, status: 'completed' });
        mount();
        fireEvent.click(screen.getByRole('radio', { name: '通过' }));
        await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
        expect((screen.getByRole('radio', { name: '通过' }) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByRole('radio', { name: '不通过' }) as HTMLInputElement).disabled).toBe(false);
        fireEvent.click(screen.getByRole('radio', { name: '不通过' }));
        await waitFor(() => expect(boundary.save).toHaveBeenCalledTimes(2));
        expect(boundary.save.mock.calls[1][1].expectedVersion).toBe(1);
        finishRefresh();
    });
    test('后台刷新失败保留已保存结果，并与保存失败区分', async () => {
        let failRefresh!: (error: Error) => void;
        boundary.refresh.mockImplementationOnce(() => new Promise<void>((_resolve, reject) => { failRefresh = reject; }));
        boundary.save.mockResolvedValueOnce({ result: 'passed', resultVersion: 1, status: 'completed' });
        mount();
        fireEvent.click(screen.getByRole('radio', { name: '通过' }));
        await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
        failRefresh(new Error('refresh failed'));
        await screen.findByText('已保存，刷新失败，请重新加载。');
        expect((screen.getByRole('radio', { name: '通过' }) as HTMLInputElement).checked).toBe(true);
    });
    test('上一笔后台刷新失败不能覆盖新一次保存的提示', async () => {
        let failRefresh!: (error: Error) => void;
        boundary.refresh.mockImplementationOnce(() => new Promise<void>((_resolve, reject) => { failRefresh = reject; }));
        boundary.save
            .mockResolvedValueOnce({ result: 'passed', resultVersion: 1, status: 'completed' })
            .mockRejectedValueOnce(new Error('新一次保存失败'));
        mount();
        fireEvent.click(screen.getByRole('radio', { name: '通过' }));
        await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
        fireEvent.click(screen.getByRole('radio', { name: '不通过' }));
        await screen.findByText('新一次保存失败');
        failRefresh(new Error('old refresh failed'));
        await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('新一次保存失败'));
        expect(screen.queryByText('已保存，刷新失败，请重新加载。')).toBeNull();
    });
    test('较早的结果响应不能覆盖刷新收到的新结果版本', async () => {
        let resolve!: (value: unknown) => void;
        boundary.save.mockImplementation(() => new Promise(done => { resolve = done; }));
        const { client, rerender } = mount();
        fireEvent.click(screen.getByRole('radio', { name: '通过' }));
        const newer = mission();
        newer.acceptance = { ...newer.acceptance!, result: 'conditional_passed', resultVersion: 2 };
        rerender(<QueryClientProvider client={client}><MissionAcceptancePanel task={missionToTask(newer, context)} context={context} /></QueryClientProvider>);
        await waitFor(() => expect((screen.getByRole('radio', { name: '条件通过' }) as HTMLInputElement).checked).toBe(true));
        resolve({ result: 'passed', resultVersion: 1, changed: true, status: 'completed' });
        await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
        expect((screen.getByRole('radio', { name: '条件通过' }) as HTMLInputElement).checked).toBe(true);
        expect(boundary.action).not.toHaveBeenCalled();
    });
    test.each(['pending', 'in_progress'] as const)('%s 状态点选结果后自动完成，无需额外状态请求', async status => {
        boundary.save.mockResolvedValue({ result: 'passed', resultVersion: 1, changed: true, status: 'completed' });
        const { container } = mount(missionToTask(mission({ status }), context));
        expect(screen.queryByRole('button', { name: '开始任务' })).toBeNull();
        expect(screen.queryByRole('button', { name: '完成任务' })).toBeNull();
        expect(container.querySelector('.mission-acceptance-actions')).toBeNull();
        fireEvent.click(screen.getByRole('radio', { name: '通过' }));
        await waitFor(() => expect((screen.getByRole('radio', { name: '通过' }) as HTMLInputElement).checked).toBe(true));
        await waitFor(() => expect((screen.getByRole('radio', {name:'通过'}) as HTMLInputElement).disabled).toBe(false));
        expect(boundary.action).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', { name: '完成任务' })).toBeNull();
    });
    test('点选保存结果并刷新动态，不发送任务状态操作', async () => {
        boundary.save.mockResolvedValue({ result: 'passed', resultVersion: 1, changed: true, status: 'completed' });
        boundary.action.mockResolvedValue(mission({status: 'completed', acceptance: {...mission().acceptance!, result: 'passed', resultVersion: 1}}));
        const { client } = mount();
        client.setQueryData(['activity-timeline', 'mission', 'mission'], {});
        client.setQueryData(['activity-timeline', 'requirement', 'req'], {});
        fireEvent.click(screen.getByRole('radio', { name: '通过' }));
        await waitFor(() => expect((screen.getByRole('radio', {name: '通过'}) as HTMLInputElement).checked).toBe(true));
        expect(boundary.save).toHaveBeenCalledWith('mission', { result: 'passed', expectedVersion: 0, idempotencyKey: expect.any(String) });
        expect(boundary.action).not.toHaveBeenCalled();
        expect(client.getQueryState(['activity-timeline', 'requirement', 'req'])?.isInvalidated).toBe(true);
        expect(screen.queryByRole('button', {name: '完成任务'})).toBeNull();
    });
    test('网络失败不改变结果，重试复用原幂等键；同值不写第二次', async () => {
        boundary.save.mockRejectedValueOnce(new Error('网络暂不可用')).mockResolvedValue({result: 'passed', resultVersion: 1, changed: true, status: 'completed'});
        mount();
        fireEvent.click(screen.getByRole('radio', {name: '通过'}));
        await screen.findByText('网络暂不可用');
        expect((screen.getByRole('radio', {name: '通过'}) as HTMLInputElement).checked).toBe(false);
        fireEvent.click(screen.getByRole('radio', {name: '通过'}));
        await waitFor(() => expect(boundary.save).toHaveBeenCalledTimes(2));
        expect(boundary.save.mock.calls[0][1].idempotencyKey).toBe(boundary.save.mock.calls[1][1].idempotencyKey);
        await waitFor(() => expect((screen.getByRole('radio', {name: '通过'}) as HTMLInputElement).checked).toBe(true));
        fireEvent.click(screen.getByRole('radio', {name: '通过'}));
        expect(boundary.save).toHaveBeenCalledTimes(2);
    });
    test('版本冲突保留原结果并显示重新加载提示', async () => {
        boundary.save.mockRejectedValue(Object.assign(new Error('conflict'), {status: 409}));
        mount();
        fireEvent.click(screen.getByRole('radio', {name: '不通过'}));
        await screen.findByText('任务已被更新，请重新加载后再操作。');
        expect((screen.getByRole('radio', {name: '不通过'}) as HTMLInputElement).checked).toBe(false);
        fireEvent.click(screen.getByRole('button', {name: '重新加载'}));
        await waitFor(() => expect(boundary.refresh).toHaveBeenCalled());
    });
    test('保存中防止重复点选和完成', async () => {
        let resolve!: (value: unknown) => void;
        boundary.save.mockImplementation(() => new Promise(done => {resolve = done;}));
        mount();
        fireEvent.click(screen.getByRole('radio', {name: '通过'}));
        const feedback = screen.getByRole('status');
        expect(feedback.classList.contains('mission-acceptance-hint')).toBe(true);
        expect(feedback.textContent).toContain('正在保存验收结果…');
        expect(screen.queryByText('选择后自动保存，完成任务请修改任务状态。')).toBeNull();
        fireEvent.click(screen.getByRole('radio', {name: '条件通过'}));
        expect(screen.queryByRole('button', {name: '完成任务'})).toBeNull();
        expect(boundary.save).toHaveBeenCalledTimes(1);
        expect(boundary.action).not.toHaveBeenCalled();
        resolve({result: 'passed', resultVersion: 1, changed: true, status: 'completed'});
        await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
    });
});
describe('后端能力与管理操作', () => {
    test.each(['pending_pmo', 'readonly', 'canceled'] as const)('%s 不允许结果和完成', state => {
        const data = mission();
        if (state === 'pending_pmo') data.acceptance!.assignmentState = 'pending_pmo';
        if (state === 'readonly') {data.acceptance!.canSubmitAcceptance = false;data.acceptance!.canComplete = false;}
        if (state === 'canceled') data.status = state;
        mount(missionToTask(data, context));
        expect((screen.getByRole('radio', {name: '通过'}) as HTMLInputElement).disabled).toBe(true);
        expect(screen.queryByRole('button', {name: '完成任务'})).toBeNull();
        expect(screen.queryByRole('button', {name: '指派复核人'})).toBeNull();
    });
    test.each(['completed', 'canceled'] as const)('管理员查看 %s 也只展示结果模块，不添加状态操作', status => {
        const data = mission({status});
        data.acceptance = {...data.acceptance!, result: 'conditional_passed', resultVersion: 3, canManage: true};
        mount(missionToTask(data, context));
        expect(screen.queryByRole('button', {name: '重新打开'})).toBeNull();
        expect(screen.queryByRole('button', {name: '恢复任务'})).toBeNull();
        expect((screen.getByRole('radio', {name: '条件通过'}) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByRole('radio', {name: '条件通过'}) as HTMLInputElement).disabled).toBe(status === 'canceled');
    });
    test('普通任务没有验收区；验收信息缺失不推导写权限', () => {
        const {unmount} = mount(missionToTask(mission({taskType: 'normal'}), context));
        expect(screen.queryByRole('radiogroup')).toBeNull();
        unmount();
        mount(missionToTask(mission({acceptance: null}), context));
        expect(screen.getByRole('alert').textContent).toContain('验收信息暂不可用');
        expect(screen.queryByRole('button', {name: '完成任务'})).toBeNull();
    });
});


test.each(['pending', 'in_progress', 'completed', 'canceled'] as const)('管理员查看%s验收任务也不显示指派与取消入口', status => {
    const data = mission({ status });
    data.acceptance = { ...data.acceptance!, canManage: true };
    mount(missionToTask(data, context));
    expect(screen.queryByRole('button', { name: '指派复核人' })).toBeNull();
    expect(screen.queryByRole('button', { name: '取消任务' })).toBeNull();
    expect(screen.queryByLabelText('实际复核人')).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('radiogroup', { name: '验收结果' })).toBeTruthy();
    expect(boundary.action).not.toHaveBeenCalled();
});

test.each(['pending', 'in_progress', 'completed', 'canceled'] as const)('%s 状态不展示常驻说明，保留验收结果选项', status => {
    const {container} = mount(missionToTask(mission({status}), context));
    expect(screen.getByRole('radiogroup', {name:'验收结果'})).toBeTruthy();
    expect(container.querySelector('.mission-acceptance-hint')).toBeNull();
    expect(screen.queryByText('选择后自动保存，完成任务请修改任务状态。')).toBeNull();
});

test('未完成的旧任务再次点击已选结果，也自动完成且不重复提交',async()=>{
    boundary.save.mockResolvedValue({result:'passed',resultVersion:1,changed:false,status:'completed'});
    const data=mission();data.acceptance={...data.acceptance!,result:'passed',resultVersion:1};
    mount(missionToTask(data,context));
    fireEvent.click(screen.getByRole('radio',{name:'通过'}));
    await waitFor(()=>expect(screen.queryByRole('status')).toBeNull());
    expect((screen.getByRole('radio',{name:'通过'}) as HTMLInputElement).disabled).toBe(false);
    expect(boundary.save).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('radio',{name:'通过'}));
    expect(boundary.save).toHaveBeenCalledTimes(1);
});
test('旧保存响应不能把已重新打开的新版本任务改回完成',async()=>{
    let resolve!:(value:unknown)=>void;
    boundary.save.mockImplementation(()=>new Promise(done=>{resolve=done;}));
    const {client,rerender}=mount();
    fireEvent.click(screen.getByRole('radio',{name:'通过'}));
    const reopened=mission({updatedAt:'2026-11-06T09:01:00Z'});reopened.acceptance={...reopened.acceptance!,result:'passed',resultVersion:1};
    rerender(<QueryClientProvider client={client}><MissionAcceptancePanel task={missionToTask(reopened,context)} context={context}/></QueryClientProvider>);
    resolve({result:'passed',resultVersion:1,changed:true,status:'completed'});
    await waitFor(()=>expect(screen.queryByRole('status')).toBeNull());
    expect((screen.getByRole('radio',{name:'通过'}) as HTMLInputElement).disabled).toBe(false);
});


test('已完成的验收任务可以连续改选结果，并使用最新结果版本保存', async () => {
    const data = mission({status: 'completed'});
    data.acceptance = {...data.acceptance!, result: 'passed', resultVersion: 1, canComplete: false};
    boundary.save
        .mockResolvedValueOnce({result: 'conditional_passed', resultVersion: 2, changed: true, status: 'completed'})
        .mockResolvedValueOnce({result: 'failed', resultVersion: 3, changed: true, status: 'completed'});
    mount(missionToTask(data, context));
    fireEvent.click(screen.getByRole('radio', {name: '条件通过'}));
    await waitFor(() => expect((screen.getByRole('radio', {name: '条件通过'}) as HTMLInputElement).checked).toBe(true));
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
    fireEvent.click(screen.getByRole('radio', {name: '不通过'}));
    await waitFor(() => expect((screen.getByRole('radio', {name: '不通过'}) as HTMLInputElement).checked).toBe(true));
    expect(boundary.save).toHaveBeenNthCalledWith(1, 'mission', expect.objectContaining({result: 'conditional_passed', expectedVersion: 1}));
    expect(boundary.save).toHaveBeenNthCalledWith(2, 'mission', expect.objectContaining({result: 'failed', expectedVersion: 2}));
    expect(boundary.action).not.toHaveBeenCalled();
});

test('不需要复验必须先填写说明，保存后显示持久化结果', async () => {
    boundary.save.mockResolvedValue({ result: 'not_required', explanation: '无需产品设计方案', resultVersion: 1, status: 'completed' });
    mount();
    fireEvent.click(screen.getByRole('radio', {name: '不需要复验'}));
    expect(boundary.save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', {name: '保存说明并完成'}));
    expect((screen.getByRole('button', {name: '保存说明并完成'}) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(boundary.save).not.toHaveBeenCalled();
    fireEvent.change(screen.getByRole('textbox', {name: '不需要复验说明（必填）'}), {target: {value: '  无需产品设计方案  '}});
    fireEvent.click(screen.getByRole('button', {name: '保存说明并完成'}));
    await waitFor(() => expect(boundary.save).toHaveBeenCalledWith('mission', expect.objectContaining({result: 'not_required', explanation: '无需产品设计方案', expectedVersion: 0})));
    await waitFor(() => expect((screen.getByRole('radio', {name: '不需要复验'}) as HTMLInputElement).checked).toBe(true));
});
test('非经办人可以读取已保存的不复验说明', () => {
    const value = mission(); value.acceptance = {...value.acceptance!, result: 'not_required', explanation: '无需设计', canSubmitAcceptance: false};
    mount(missionToTask(value, context));
    expect(screen.getByText('无需设计')).toBeTruthy();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.queryByRole('button', {name: '编辑说明'})).toBeNull();
    expect(screen.queryByRole('button', {name: '保存说明并完成'})).toBeNull();
});

test('不复验说明保存失败保留输入，重试沿用相同幂等键', async () => {
    boundary.save.mockRejectedValueOnce(new Error('网络失败')).mockResolvedValueOnce({result:'not_required', explanation:'无需方案', resultVersion:1, status:'completed'});
    mount();
    fireEvent.click(screen.getByRole('radio', {name:'不需要复验'}));
    fireEvent.change(screen.getByRole('textbox', {name:'不需要复验说明（必填）'}), {target:{value:'无需方案'}});
    fireEvent.click(screen.getByRole('button', {name:'保存说明并完成'}));
    await screen.findByText('网络失败');
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('无需方案');
    fireEvent.click(screen.getByRole('button', {name:'保存说明并完成'}));
    await waitFor(() => expect(boundary.save).toHaveBeenCalledTimes(2));
    expect(boundary.save.mock.calls[1][1]).toEqual(boundary.save.mock.calls[0][1]);
});

test('不复验说明保存后展示正文和编辑入口，不保留保存按钮', async () => {
    boundary.save.mockResolvedValue({result: 'not_required', explanation: '无需设计', resultVersion: 1, status: 'completed'});
    mount();
    fireEvent.click(screen.getByRole('radio', {name: '不需要复验'}));
    fireEvent.change(screen.getByRole('textbox'), {target: {value: '无需设计'}});
    fireEvent.click(screen.getByRole('button', {name: '保存说明并完成'}));
    await screen.findByRole('button', {name: '编辑说明'});
    expect(screen.queryByText('说明已保存，任务已完成')).toBeNull();
    expect(screen.queryByRole('button', {name: '保存说明并完成'})).toBeNull();
    expect(screen.queryByRole('button', {name: '保存说明'})).toBeNull();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.getByText('无需设计')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', {name: '编辑说明'}));
    fireEvent.change(screen.getByRole('textbox'), {target: {value: '更正说明'}});
    expect(screen.queryByText('说明已保存，任务已完成')).toBeNull();
    expect(screen.getByRole('button', {name: '保存说明'})).toBeTruthy();
});

test('重新打开已保存的不复验任务时展示正文', () => {
    const value = mission({status: 'completed'});
    value.acceptance = {...value.acceptance!, result: 'not_required', explanation: '无需设计', canComplete: false};
    mount(missionToTask(value, context));
    expect(screen.getByText('无需设计')).toBeTruthy();
    expect(screen.queryByText('说明已保存，任务已完成')).toBeNull();
    expect(screen.queryByRole('button', {name: '保存说明并完成'})).toBeNull();
    expect(boundary.save).not.toHaveBeenCalled();
});


test('取消编辑还原已保存正文，不发起保存请求', () => {
    const value = mission({status: 'completed'});
    value.acceptance = {...value.acceptance!, result: 'not_required', explanation: '原始说明'};
    mount(missionToTask(value, context));
    expect(screen.queryByRole('textbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', {name: '编辑说明'}));
    fireEvent.change(screen.getByRole('textbox'), {target: {value: '未保存修改'}});
    fireEvent.click(screen.getByRole('button', {name: '取消'}));
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.getByText('原始说明')).toBeTruthy();
    expect(boundary.save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', {name: '编辑说明'}));
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('原始说明');
});


test('空白说明禁用保存，不显示红色提示或重新加载', () => {
    mount();
    fireEvent.click(screen.getByRole('radio', {name: '不需要复验'}));
    const input = screen.getByRole('textbox', {name: '不需要复验说明（必填）'});
    const save = screen.getByRole('button', {name: '保存说明并完成'}) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    fireEvent.change(input, {target: {value: '   '}});
    expect(save.disabled).toBe(true);
    fireEvent.click(save);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByRole('button', {name: '重新加载'})).toBeNull();
    expect(boundary.save).not.toHaveBeenCalled();
    fireEvent.change(input, {target: {value: '无需复验'}});
    expect(save.disabled).toBe(false);
    fireEvent.change(input, {target: {value: ''}});
    expect(save.disabled).toBe(true);
});
