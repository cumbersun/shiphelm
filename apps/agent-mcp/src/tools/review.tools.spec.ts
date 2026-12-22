import { describe, expect, it, vi } from 'vitest';
import { ReviewActTool } from './review-act.tool';
import { ReviewGetTool } from './review-get.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

const qualityView = {
    kind: 'quality',
    work_item_id: 'wi-1',
    round: { round_no: 2, status: 'pending_actions', status_label: '待处理问题', score: 62 },
    findings: [{
        finding_id: 'f-1',
        title: '验收标准缺失',
        severity: 'major',
        write_mode: 'structured',
        status: 'pending',
    }],
    items: [],
};

const collaborationView = {
    kind: 'collaboration',
    work_item_id: 'wi-c',
    round: { round_no: 1, status: 'completed' },
    findings: [],
    items: [],
    collaboration: {
        requirement_id: 'req-1',
        status: 'pending_confirmation',
        quality_status: 'passed',
        ai_prediction: {
            promotion: { value: 'yes', tag_code: 'promo' },
            ts_notification_forms: { values: ['none'], tag_codes: [] },
            seo_acceptance: { value: 'no' },
            risk_acceptance: { value: 'pending' },
            security_acceptance: { value: 'no' },
            gatepay_contract_change: { value: 'not_involved' },
        },
        needs_decision: ['risk_acceptance'],
        can_confirm: true,
        can_edit: true,
        can_retry: false,
        confirm_handle: 'cch1_abc',
    },
};

describe('ReviewGetTool', () => {
    it('按工作项 ID 直读，不需要模型分辨是哪一种审查', async () => {
        const api = { request: vi.fn().mockResolvedValue(qualityView) };
        const tool = new ReviewGetTool(api as never);

        const result = await tool.handle({ work_item: 'wi-1' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/reviews/wi-1');
        const payload = JSON.parse((result.content[0] as { text: string }).text);
        expect(payload.result.kind).toBe('quality');
        expect(payload.result.findings[0].finding_id).toBe('f-1');
    });

    // 2026-09-11 test 实测：传 WI- 编号时后端回的 work_item_id 是 uuid，直接比字符串必然判成
    // "对不上号"——两个真实审查工作项 100% 复现 INTERNAL_ERROR，只有传原始 uuid 才通。
    it('用 WI- 编号请求、后端回 uuid + work_item_no 时视为同一条（REQ-3774 A 的坑）', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            ...qualityView,
            work_item_id: 'd4928105-11fb-4bf0-85e3-04c92cba4f26',
            work_item_no: 'WI-14276',
        }) };
        const tool = new ReviewGetTool(api as never);

        const result = await tool.handle({ work_item: 'WI-14276' });

        expect(result.isError).not.toBe(true);
        expect(JSON.parse((result.content[0] as { text: string }).text).result.work_item_no).toBe('WI-14276');
        // 纯数字写法同样命中。
        expect((await tool.handle({ work_item: '14276' })).isError).not.toBe(true);
    });

    it('返回的不是请求指名的那个工作项时拒绝', async () => {
        const api = { request: vi.fn().mockResolvedValue({ ...qualityView, work_item_id: 'wi-other' }) };
        const tool = new ReviewGetTool(api as never);

        expect((await tool.handle({ work_item: 'wi-1' })).isError).toBe(true);
    });

    it('describe 必须禁止缓存 finding_id', () => {
        const tool = new ReviewGetTool({ request: vi.fn() } as never);
        // finding_id 是轮次内 id，重新审查一轮就全变了，缓存必然错配。
        expect(tool.description).toContain('不要缓存');
        expect(tool.description).toContain('finding_id');
    });
});

    // 2026-09-22 第三轮 P0：角色协同确认过去在这里只能吃一句"本版没有 Agent 侧读写"。
    it('角色协同确认也能读，并且把确认要用的东西一次给全', async () => {
        const api = { request: vi.fn().mockResolvedValue(collaborationView) };
        const result = await new ReviewGetTool(api as never).handle({ work_item: 'wi-c' });

        const payload = JSON.parse((result.content[0] as { text: string }).text);
        expect(payload.result.kind).toBe('collaboration');
        // 句柄是拿去写的凭据，掉了就只能回页面处理。
        expect(payload.result.collaboration.confirm_handle).toBe('cch1_abc');
        // AI 没定的项要点名：确认不接受 pending，不提前说模型必然撞一次 409。
        expect(payload.result.collaboration.needs_decision).toEqual(['risk_acceptance']);
        expect(payload.result.collaboration.ai_prediction.promotion.value).toBe('yes');
        expect(payload.result.collaboration.quality_status).toBe('passed');
    });

    it('describe 里点明三种审查都覆盖，别再让模型以为协同确认读不了', () => {
        const tool = new ReviewGetTool({ request: vi.fn() } as never);
        expect(tool.description).toContain('kind=collaboration');
        expect(tool.description).toContain('confirm_handle');
        expect(tool.description).not.toContain('本版没有 Agent 侧读写');
    });

describe('ReviewActTool', () => {
    function toolWith(executor: { execute: ReturnType<typeof vi.fn> }) {
        return new ReviewActTool(executor as never);
    }

    it('apply_finding 只传工作项与问题项，入参里没有乐观锁四字段', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await toolWith(executor).handle({ work_item: 'wi-1', action: 'apply_finding', finding_id: 'f-1' });

        const request = executor.execute.mock.calls[0][0];
        expect(request.path).toBe('/api/agent/reviews/wi-1:act');
        expect(request.arguments).toEqual({
            work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-1',
        });
        // 这四个是人工前端用的乐观锁，模型猜不出也不该拿——服务端自己现算。
        for (const forbidden of ['cycle_id', 'round_id', 'expected_artifact_id', 'expected_checksum']) {
            expect(Object.keys(request.arguments)).not.toContain(forbidden);
        }
    });

    it('mark_not_applicable 带上原因', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await toolWith(executor).handle({
            work_item: 'wi-1', action: 'mark_not_applicable', finding_id: 'f-1', reason: '这段是外部依赖，不归本需求管',
        });

        expect(executor.execute.mock.calls[0][0].arguments).toEqual({
            work_item_id: 'wi-1', action: 'mark_not_applicable', finding_id: 'f-1',
            reason: '这段是外部依赖，不归本需求管',
        });
    });

    it.each([
        // PRD 验收 19：apply_finding 缺 finding_id 必须当场报错，不能打到后端才发现。
        { work_item: 'wi-1', action: 'apply_finding' },
        // mark_not_applicable 缺原因同理。
        { work_item: 'wi-1', action: 'mark_not_applicable', finding_id: 'f-1' },
        // confirm_all / retry 不接受 finding_id：传了说明模型把动作理解错了。
        { work_item: 'wi-1', action: 'confirm_all', finding_id: 'f-1' },
        { work_item: 'wi-1', action: 'retry', reason: '再来一次' },
        { work_item: 'wi-1', action: 'save_manual', content: '正文' },
        // 乐观锁字段不是本工具的入参，传了就是理解错了。
        { work_item: 'wi-1', action: 'confirm_all', cycle_id: 'c-1' },
        // 协同确认的 decisions 只跟 confirm 走；挂到别的动作上说明模型理解错了。
        { work_item: 'wi-1', action: 'confirm_all', decisions: { promotion: 'yes' } },
        { work_item: 'wi-1', action: 'retry', decisions: { promotion: 'yes' } },
        // 句柄是不透明串，不接受把它拆开重填。
        { work_item: 'wi-c', action: 'confirm', confirm_handle: 'cch1_abc', cycle_id: 'c-1' },
        // 六项之外的字段不存在，静默吞掉等于把模型的误解藏起来。
        { work_item: 'wi-c', action: 'confirm', confirm_handle: 'cch1_abc', decisions: { unknown_field: 'yes' } },
    ])('拒绝不合契约的动作组合：%o', async (input) => {
        const executor = { execute: vi.fn() };
        const result = await toolWith(executor).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('确认卡把"会改写需求正文"和"不可逆"说在明处', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const tool = toolWith(executor);

        await tool.handle({ work_item: 'wi-1', action: 'apply_finding', finding_id: 'f-1' });
        expect(executor.execute.mock.calls[0][0].confirmSummary.action).toContain('改写需求正文');

        await tool.handle({ work_item: 'wi-1', action: 'confirm_all' });
        expect(executor.execute.mock.calls[1][0].confirmSummary.action).toContain('不可逆');

        await tool.handle({ work_item: 'wi-1', action: 'retry' });
        expect(executor.execute.mock.calls[2][0].confirmSummary.action).toContain('有成本');
    });

    it('协同确认：句柄原样带上，只传要改的那几项', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await toolWith(executor).handle({
            work_item: 'wi-c', action: 'confirm', confirm_handle: 'cch1_abc',
            decisions: { risk_acceptance: 'no', ts_notification_forms: ['announcement'] },
        });

        const request = executor.execute.mock.calls[0][0];
        expect(request.arguments).toEqual({
            work_item_id: 'wi-c', action: 'confirm', confirm_handle: 'cch1_abc',
            decisions: { risk_acceptance: 'no', ts_notification_forms: ['announcement'] },
        });
        // 人工那五个 guard 字段仍然不是本工具的入参——它们被收进句柄里了。
        for (const forbidden of ['cycle_id', 'round_id', 'source_artifact_id', 'source_content_hash']) {
            expect(Object.keys(request.arguments)).not.toContain(forbidden);
        }
        // 确认卡要让人看见改了什么，而不是只看见一串不透明句柄。
        const labels = request.confirmSummary.fields.map((f: { label: string }) => f.label);
        expect(labels).toContain('改为 risk_acceptance');
        expect(request.confirmSummary.action).toContain('不可逆');
    });

    it('协同确认：retry 可以带句柄，confirm 不带句柄当场拒', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const tool = toolWith(executor);

        await tool.handle({ work_item: 'wi-c', action: 'retry', confirm_handle: 'cch1_abc' });
        expect(executor.execute.mock.calls[0][0].arguments.confirm_handle).toBe('cch1_abc');

        // confirm 没有句柄就没有 guard，必须在工具这层拦掉，不能打到后端再说。
        const result = await tool.handle({ work_item: 'wi-c', action: 'confirm' });
        expect(result.isError).toBe(true);
        expect(executor.execute).toHaveBeenCalledTimes(1);
    });

    it('describe 把三件最容易出事的语义说清楚', () => {
        const tool = toolWith({ execute: vi.fn() });
        // 1) 先 get 再 act；2) accepted 不等于完成；3) 补丁不由模型构造。
        expect(tool.description).toContain('codrive.review.get');
        expect(tool.description).toContain('accepted');
        expect(tool.description).toContain('不需要（也不能）自己构造改动内容');
    });

    it('对外声明可选的 confirm_token', () => {
        const tool = toolWith({ execute: vi.fn() });
        const field = (tool.inputSchema as Record<string, { isOptional?: () => boolean }>).confirm_token;
        expect(field?.isOptional?.()).toBe(true);
    });

    it('目录登记：get 是读工具，act 是写工具', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.review.get');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.review.act');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).toContain('codrive.review.act');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.review.get');
    });
});
