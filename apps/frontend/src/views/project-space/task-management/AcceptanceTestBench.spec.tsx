import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AcceptanceTestBench } from './AcceptanceTestBench';
import { actTestBench, getTestBenchPage, getTestBenchSettings } from '@/api/acceptanceTestBenchApi';
vi.mock('@/api/acceptanceTestBenchApi', () => ({actTestBench: vi.fn(), getTestBenchPage: vi.fn(), getTestBenchSettings: vi.fn()}));
const runId = '11111111-1111-4111-8111-111111111111';
let runState = 'snapshotting';
function setup(onForbidden = vi.fn()) {
    const client = new QueryClient({defaultOptions: {queries: {retry: false}, mutations: {retry: false}}});
    render(<QueryClientProvider client={client}><AcceptanceTestBench userId="pmo" onForbidden={onForbidden} /></QueryClientProvider>);
    return client;
}
beforeEach(() => {
    vi.resetAllMocks(); runState = 'snapshotting';
    vi.mocked(getTestBenchSettings).mockResolvedValue({initialWeekStart: '2026-11-02', schedule: '17:00', ready: true, automaticEnabled: false});
    vi.mocked(getTestBenchPage).mockImplementation(async params => params.kind === 'runs' ? {entries: [{id: runId, title: 'testbench-v1/qa-flow', state: runState}], hasMore: false} : {entries: [{id: 'req-1', requirementId: 'req-1', title: '完整验收需求', requirementNo: 'REQ-1', spaceId: 'space-1', state: 'eligible', missionId: 'task-1', missionNo: 'MIS-1'}], hasMore: false});
    vi.mocked(actTestBench).mockImplementation(async input => {
        runState = input.action === 'establish' ? 'snapshotting' : input.action === 'sample' ? 'sampled' : 'completed';
        return {runId, state: runState, created: input.action === 'generate' ? 1 : 0, failed: 0};
    });
});
describe('验收测试台', () => {
    it('显示真实列表链接，保留分步执行和同一批次身份', async () => {
        setup();
        const link = await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        expect(link.getAttribute('href')).toBe('/board/req-1?spaceId=space-1');
        fireEvent.click(screen.getByRole('button', {name: '2. 冻结测试批次'}));
        fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
        await waitFor(() => expect(actTestBench).toHaveBeenCalledWith(expect.objectContaining({action: 'establish', scenario: 'qa-flow'})));
        await waitFor(() => expect((screen.getByRole('button', {name: '3. 执行抽样'}) as HTMLButtonElement).disabled).toBe(false));
        fireEvent.click(screen.getByRole('button', {name: '3. 执行抽样'}));fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
        await waitFor(() => expect(actTestBench).toHaveBeenCalledWith({action: 'sample', runId}));
        await waitFor(() => expect((screen.getByRole('button', {name: '4. 创建临时任务'}) as HTMLButtonElement).disabled).toBe(false));
        fireEvent.click(screen.getByRole('button', {name: '4. 创建临时任务'}));fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
        await screen.findByText('批次状态：已完成；本次建单 1 条，失败 0 条。');
        expect(actTestBench).toHaveBeenCalledTimes(3);
        expect(actTestBench).toHaveBeenLastCalledWith({action: 'generate', runId});
        fireEvent.click(screen.getByRole('button', {name: '生成任务'}));
        expect((await screen.findByRole('link', {name: 'MIS-1'})).getAttribute('href')).toContain('independentTask=task-1');
    });
    it('按游标加载全部数据，不静默截断', async () => {
        vi.mocked(getTestBenchPage).mockImplementation(async params => params.kind === 'runs' ? {entries: [], hasMore: false} : params.cursor ? {entries: [{id: 'req-2', title: '第二页需求', state: 'eligible'}], hasMore: false} : {entries: [{id: 'req-1', title: '第一页需求', state: 'eligible'}], hasMore: true, nextCursor: 'next-1'});
        setup();await screen.findByText('第一页需求');fireEvent.click(screen.getByRole('button', {name: '加载更多数据'}));
        await screen.findByText('第二页需求');expect(getTestBenchPage).toHaveBeenCalledWith(expect.objectContaining({cursor: 'next-1'}), expect.any(AbortSignal));
        expect(screen.queryByRole('button', {name: '加载更多数据'})).toBeNull();
    });
    it('关闭或权限撤销后清除私有数据', async () => {
        const forbidden = vi.fn();const client = setup(forbidden);await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        vi.mocked(getTestBenchPage).mockRejectedValue({response: {status: 404}});
        fireEvent.click(screen.getByRole('button', {name: '刷新列表'}));
        await screen.findByRole('alert');await waitFor(() => expect(forbidden).toHaveBeenCalled());
        expect(screen.queryByRole('link', {name: 'REQ-1 完整验收需求'})).toBeNull();
        expect(client.getQueryData(['acceptance-testbench', 'pmo', 'runs'])).toBeUndefined();
    });
    it('操作失败不偷偷建立另一个批次', async () => {
        vi.mocked(actTestBench).mockRejectedValue(new Error('timeout'));setup();await screen.findByText('完整验收需求', {exact: false});
        fireEvent.change(screen.getByLabelText('测试批次'), {target: {value: runId}});
        fireEvent.click(screen.getByRole('button', {name: '恢复原批次至建单完成'}));fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
        await screen.findByText('操作未确认成功，请刷新查看原批次状态；已有批次请恢复执行。');
        expect(actTestBench).toHaveBeenCalledExactlyOnceWith({action: 'resume', runId});
    });
});

describe('测试台操作提示', () => {
    it('未选批次时解释禁用原因，不触发抽样', async () => {
        setup();await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        const button = screen.getByRole('button', {name: '3. 执行抽样'}) as HTMLButtonElement;
        expect(button.disabled).toBe(true);
        expect(button.title).toBe('请先冻结并选择测试批次。');
        expect(document.getElementById(button.getAttribute('aria-describedby')!)?.textContent).toBe('执行抽样：请先冻结并选择测试批次。');
        expect(screen.getByText('下一步：先检查抽选配置，再冻结测试批次；已有批次可直接在下拉框选择。')).toBeTruthy();
        fireEvent.click(button);expect(actTestBench).not.toHaveBeenCalled();
    });
    it.each([
        ['snapshotting', '批次已冻结，下一步点击「3. 执行抽样」。', false, true, '请先执行「3. 执行抽样」。'],
        ['sampled', '抽选已完成，仅验证抽选可在此停止；需要建单时，再点击「4. 创建临时任务」。', true, false, '该批次已抽样，不能重抽；请继续创建临时任务或恢复原批次。'],
        ['completed_with_errors', '下一步点击「4. 创建临时任务」；中断或失败时可恢复原批次。', true, false, '该批次已抽样，不能重抽；请继续创建临时任务或恢复原批次。'],
        ['completed', '批次已完成，可查看抽选结果和生成任务；下一轮请使用新的测试需求。', true, true, '该批次已完成，不能重复抽样；请查看抽选结果或生成任务。'],
    ])('根据 %s 状态显示下一步和禁用原因', async (state, next, sampleDisabled, generateDisabled, reason) => {
        runState = state;setup();await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        fireEvent.change(screen.getByLabelText('测试批次'), {target: {value: runId}});
        expect(await screen.findByText(`下一步：${next}`)).toBeTruthy();
        expect((screen.getByRole('button', {name: '3. 执行抽样'}) as HTMLButtonElement).disabled).toBe(sampleDisabled);
        expect((screen.getByRole('button', {name: '4. 创建临时任务'}) as HTMLButtonElement).disabled).toBe(generateDisabled);
        expect(screen.getByText(`${state === 'snapshotting' ? '创建临时任务' : '执行抽样'}：${reason}`)).toBeTruthy();
        if (state === 'completed') expect(screen.getByText('恢复原批次：该批次已完成，无需恢复。')).toBeTruthy();
    });
    it('配置和输入未就绪时解释冻结禁用原因', async () => {
        vi.mocked(getTestBenchSettings).mockResolvedValue({initialWeekStart: '', schedule: '17:00', ready: false, automaticEnabled: false, problem: '缺少 PMO'});
        const client = setup();await screen.findByText('配置未就绪：缺少 PMO');
        expect(screen.getByText('冻结测试批次：请先补齐上方提示的执行配置。')).toBeTruthy();
        vi.mocked(getTestBenchSettings).mockResolvedValue({initialWeekStart: '2026-11-02', schedule: '17:00', ready: true, automaticEnabled: false});
        await client.invalidateQueries({queryKey: ['acceptance-testbench', 'pmo', 'settings']});
        fireEvent.change(screen.getByLabelText('场景名'), {target: {value: '空 格'}});
        expect(await screen.findByText('冻结测试批次：场景名须为 1–32 位字母、数字、下划线或短横线，并以字母或数字开头。')).toBeTruthy();
        fireEvent.change(screen.getByLabelText('场景名'), {target: {value: 'qa-flow'}});
        fireEvent.change(screen.getByLabelText('模拟抽选日期'), {target: {value: ''}});
        expect(screen.getByText('冻结测试批次：请先选择模拟抽选日期。')).toBeTruthy();
    });
    it('执行期间说明正在处理并阻止重复执行', async () => {
        let finish!: (value: {state: string; created: number; failed: number}) => void;
        vi.mocked(actTestBench).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
        setup();await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        fireEvent.click(screen.getByRole('button', {name: '1. 检查抽选配置'}));fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
        expect(await screen.findByText('执行抽样：正在执行操作，请等待完成。')).toBeTruthy();
        expect((screen.getByRole('button', {name: '3. 执行抽样'}) as HTMLButtonElement).disabled).toBe(true);
        finish({state: 'refreshed', created: 0, failed: 0});await screen.findByText('抽选配置检查通过；资格将在冻结测试批次时判断。');
    });
});

describe('一键执行复验', () => {
    function confirmRun() {
        fireEvent.click(screen.getByRole('button', {name: '一键执行复验'}));
        fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
    }

    it('刷新资格后冻结所选周五，执行原批次至建单并展示结果', async () => {
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'snapshotting', created: 0, failed: 0})
            .mockImplementationOnce(async () => {
                runState = 'completed';
                return {runId, state: 'completed', created: 1, failed: 0};
            });

        setup();
        await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        fireEvent.change(screen.getByLabelText('模拟抽选日期'), {target: {value: '2026-11-06'}});
        confirmRun();

        await screen.findByText('批次状态：已完成；本次建单 1 条，失败 0 条。');
        expect(vi.mocked(actTestBench).mock.calls.map(([input]) => input)).toEqual([
            {action: 'refresh'},
            {action: 'establish', scenario: 'qa-flow', runDate: '2026-11-06'},
            {action: 'resume', runId},
        ]);
        expect(await screen.findByRole('link', {name: 'MIS-1'})).toBeTruthy();
    });

    it('按本批次的全部分页记录区分入池、抽中、已建单与未建单', async () => {
        const defaultPage = vi.mocked(getTestBenchPage).getMockImplementation()!;
        const first = {id: 'decision-1', requirementId: 'req-1', requirementNo: 'REQ-1', title: '第一条需求', business: '业务线 A', grade: 3, spaceId: 'space-1', role: 'owner', mode: 'mandatory', state: 'created', missionId: 'task-1', missionNo: '12', reviewer: '复核人甲'};
        vi.mocked(getTestBenchPage).mockImplementation((params, signal) => {
            if (params.kind !== 'selections') return defaultPage(params, signal);
            if (!params.cursor) return Promise.resolve({entries: [first], hasMore: true, nextCursor: 'decision-1'});
            return Promise.resolve({entries: [
                {...first, id: 'decision-2', role: 'leader', mode: 'random', state: 'error', missionId: undefined, missionNo: undefined, reason: 'generation_failed'},
                {id: 'decision-3', requirementId: 'req-2', requirementNo: 'REQ-2', title: '未抽中需求', business: '业务线 A', grade: 2, mode: 'not_selected', state: 'not_selected'},
            ], hasMore: false});
        });
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'snapshotting', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'completed_with_errors', created: 1, failed: 1});

        setup();
        await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        confirmRun();

        expect(await screen.findByText('进入抽检池（2）')).toBeTruthy();
        expect(screen.getByText('REQ-2 未抽中需求 · 业务线 A · L2')).toBeTruthy();
        expect(screen.getByText('抽中记录（2）')).toBeTruthy();
        expect(screen.getByText('已创建任务（1）').closest('details')?.open).toBe(true);
        expect(screen.getByRole('link', {name: '打开任务 MIS-0012'}).getAttribute('href')).toBe('/project-space/tasks?spaceId=space-1&independentTask=task-1');
        expect(screen.getByText('MIS-0012 · REQ-1 第一条需求 · Owner · 必检 · 复核人 复核人甲')).toBeTruthy();
        expect(screen.getByText('未建单记录（1）').closest('details')?.open).toBe(true);
        expect(screen.getByText(/REQ-1 第一条需求 · Leader · 随机抽检 · 处理失败/)).toBeTruthy();
        expect(getTestBenchPage).toHaveBeenCalledWith({kind: 'selections', runId, cursor: 'decision-1'}, expect.any(AbortSignal));
    });

    it('同一场景的批次已经完成时提示更换场景，不重抽', async () => {
        runState = 'completed';
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'completed', created: 0, failed: 0});

        setup();
        await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        confirmRun();

        await screen.findByText('该场景本周的批次已完成。验证新需求时，请更换场景名后再执行。');
        expect(actTestBench).toHaveBeenCalledTimes(2);
    });

    it('建单请求失败后可恢复已冻结的原批次', async () => {
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'snapshotting', created: 0, failed: 0})
            .mockRejectedValueOnce(new Error('timeout'));

        setup();
        await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        confirmRun();
        await screen.findByText('操作未确认成功，请刷新查看原批次状态；已有批次请恢复执行。');
        await waitFor(() => expect((screen.getByRole('button', {name: '恢复原批次至建单完成'}) as HTMLButtonElement).disabled).toBe(false));
        fireEvent.click(screen.getByRole('button', {name: '恢复原批次至建单完成'}));
        fireEvent.click(screen.getByRole('button', {name: '确认执行'}));

        await waitFor(() => expect(actTestBench).toHaveBeenNthCalledWith(4, {action: 'resume', runId}));
        expect(actTestBench).toHaveBeenCalledTimes(4);
    });
});


describe('清理测试批次', () => {
    it('无需选择批次即可确认清空，并回到需求池', async () => {
        vi.mocked(getTestBenchSettings).mockResolvedValue({initialWeekStart: '2026-11-02', schedule: '17:00', ready: false, automaticEnabled: false, canDelete: true});
        vi.mocked(actTestBench).mockResolvedValue({state: 'cleared', created: 0, failed: 0, cleared: 2});
        setup();
        const button = await screen.findByRole('button', {name: '一键清空测试数据'}) as HTMLButtonElement;
        expect(button.disabled).toBe(false);
        fireEvent.click(screen.getByRole('button', {name: '生成任务'}));
        fireEvent.click(button);
        expect(await screen.findByText(/将清空当前测试环境中所有测试批次/)).toBeTruthy();
        expect(actTestBench).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', {name: '确认清空'}));
        await screen.findByText('已清空 2 个测试批次，原需求可重新参与抽选。');
        expect(actTestBench).toHaveBeenCalledExactlyOnceWith({action: 'clear'});
        expect(screen.getByRole('button', {name: '需求池'}).getAttribute('aria-pressed')).toBe('true');
    });

    it('无清理能力时隐藏入口', async () => {
        setup();
        await screen.findByText(/首批范围起始/);
        expect(screen.queryByRole('button', {name: '一键清空测试数据'})).toBeNull();
    });
});

describe('一键模拟复验抽选', () => {
    function confirmDraw() {
        fireEvent.click(screen.getByRole('button', {name: '一键模拟复验抽选'}));
        expect(screen.getByText(/仅检查配置、冻结批次并抽选/)).toBeTruthy();
        fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
    }

    it('完成抽选后停止，展示抽选结果，不请求建单或恢复', async () => {
        const defaultPage = vi.mocked(getTestBenchPage).getMockImplementation()!;
        vi.mocked(getTestBenchPage).mockImplementation(async (params, signal) => {
            const page = await defaultPage(params, signal);
            return params.kind === 'selections' || params.kind === 'tasks'
                ? {...page, entries: page.entries.map(row => ({...row, mode: 'mandatory', state: 'selected', missionId: undefined, missionNo: undefined}))}
                : page;
        });
        setup();
        await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        fireEvent.change(screen.getByLabelText('模拟抽选日期'), {target: {value: '2026-11-06'}});
        confirmDraw();
        await screen.findByText('抽选已完成，已停在创建任务前。本次未创建任务或发送通知。');
        expect(vi.mocked(actTestBench).mock.calls.map(([input]) => input)).toEqual([
            {action: 'refresh'},
            {action: 'establish', scenario: 'qa-flow', runDate: '2026-11-06'},
            {action: 'sample', runId},
        ]);
        expect(screen.getByRole('button', {name: '抽选结果'}).getAttribute('aria-pressed')).toBe('true');
        expect(await screen.findByRole('heading', {name: '复验执行日志'})).toBeTruthy();
        expect(screen.queryByRole('link', {name: 'MIS-1'})).toBeNull();
    });

    it('复用已抽选的原批次，不重抽也不自动建单', async () => {
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'sampled', created: 0, failed: 0});
        setup(); await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        confirmDraw();
        await screen.findByText('抽选已完成，已停在创建任务前。本次未创建任务或发送通知。');
        expect(actTestBench).toHaveBeenCalledTimes(2);
    });

    it.each(['generating', 'completed_with_errors', 'completed'])('已有 %s 批次时显示真实状态，不误报尚未建单', async state => {
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state, created: 0, failed: 0});
        setup(); await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        confirmDraw();
        await screen.findByText('该场景本周的批次已进入建单阶段，以下展示原批次结果。本次未执行建单；如需仅验证抽选，请使用新的场景名。');
        expect(actTestBench).toHaveBeenCalledTimes(2);
        expect(screen.queryByText('抽选已完成，已停在创建任务前。本次未创建任务或发送通知。')).toBeNull();
    });

    it('抽选超时保留批次身份，不提示自动恢复至建单', async () => {
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'snapshotting', created: 0, failed: 0})
            .mockRejectedValueOnce(new Error('timeout'));
        setup(); await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        confirmDraw();
        await screen.findByText('抽选结果尚未确认，请刷新查看原批次，或用相同场景和日期重试「一键模拟复验抽选」。本操作不会自动继续建单。');
        expect(actTestBench).toHaveBeenLastCalledWith({action: 'sample', runId});
        expect(actTestBench).toHaveBeenCalledTimes(3);
    });
});


describe('仅抽选的并发状态保护', () => {
    it('抽选响应已进入建单时不误报无任务，也不追加建单请求', async () => {
        vi.mocked(actTestBench)
            .mockResolvedValueOnce({state: 'refreshed', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'snapshotting', created: 0, failed: 0})
            .mockResolvedValueOnce({runId, state: 'generating', created: 0, failed: 0});
        setup(); await screen.findByRole('link', {name: 'REQ-1 完整验收需求'});
        fireEvent.click(screen.getByRole('button', {name: '一键模拟复验抽选'}));
        fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
        await screen.findByText('该场景本周的批次已进入建单阶段，以下展示原批次结果。本次未执行建单；如需仅验证抽选，请使用新的场景名。');
        expect(actTestBench).toHaveBeenCalledTimes(3);
        expect(actTestBench).toHaveBeenLastCalledWith({action: 'sample', runId});
    });
});

describe('每周 Cron 测试日期', () => {
    it('使用服务端返回的上海日期并按该日期冻结批次', async () => {
        vi.mocked(getTestBenchSettings).mockResolvedValue({initialWeekStart: '2026-11-02', schedule: '30 18 * * 1', nextScheduledDate: '2026-11-09', ready: true, automaticEnabled: false});
        setup();
        await waitFor(() => expect((screen.getByLabelText('模拟抽选日期') as HTMLInputElement).value).toBe('2026-11-09'));
        expect(screen.getByText(/调度规则（上海时间）：30 18/)).toBeTruthy();
        fireEvent.click(screen.getByRole('button', {name: '2. 冻结测试批次'}));
        fireEvent.click(screen.getByRole('button', {name: '确认执行'}));
        await waitFor(() => expect(actTestBench).toHaveBeenCalledWith({action: 'establish', scenario: 'qa-flow', runDate: '2026-11-09'}));
    });
    it('配置刷新不覆盖用户已选日期', async () => {
        vi.mocked(getTestBenchSettings).mockResolvedValue({initialWeekStart: '2026-11-02', schedule: '0 0 * * 0', nextScheduledDate: '2026-11-08', ready: true, automaticEnabled: false});
        const client = setup();
        await waitFor(() => expect((screen.getByLabelText('模拟抽选日期') as HTMLInputElement).value).toBe('2026-11-08'));
        fireEvent.change(screen.getByLabelText('模拟抽选日期'), {target: {value: '2026-11-15'}});
        vi.mocked(getTestBenchSettings).mockResolvedValue({initialWeekStart: '2026-11-02', schedule: '0 0 * * 0', nextScheduledDate: '2026-11-22', ready: true, automaticEnabled: false});
        await client.invalidateQueries({queryKey: ['acceptance-testbench', 'pmo', 'settings']});
        await waitFor(() => expect(getTestBenchSettings).toHaveBeenCalledTimes(2));
        expect((screen.getByLabelText('模拟抽选日期') as HTMLInputElement).value).toBe('2026-11-15');
    });
});
