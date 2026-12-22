import { describe, expect, it, vi } from 'vitest';
import { CaseSetSaveTool } from './case-set-save.tool';

/**
 * 用例管理（§8）写入口。backend 端点收原始载荷、回业务 DTO（幂等靠 request_id），
 * 不走 {arguments, mcp_context} 写信封，所以确认门禁在工具体内走 WriteConfirmationService
 * （与 codrive.bug.batch_grant 同款），结果按读契约校验并比对 request_id。
 */
describe('CaseSetSaveTool', () => {
    const saveArgs = {
        request_id: 'atk-task-1',
        business_id: 'business-1',
        requirement_id: 'req-1',
        set_name: '登录用例集',
        cases: [
            { external_id: 'c-1', group_path: ['登录'], title: '密码登录成功', steps: [{ step: '输入密码', expected: '登录成功' }] },
            { external_id: 'c-2', title: '密码错误被拒' },
        ],
    };
    const doneResp = {
        request_id: 'atk-task-1',
        status: 'DONE',
        set: {
            id: 'set-1', space_id: 'space-1', business_id: 'business-1', module_id: 'module-1',
            catalog_type: 'REQUIREMENT', requirement_id: 'req-1', name: '登录用例集', owner_id: 'user-1',
            status: 'DRAFT', effective_review_status: 'NONE', active_case_count: 2,
            approved_effective_count: 0, head_version: 0, commit_seq: 1, last_published_commit_seq: 0,
            has_unpublished_changes: true, version: 1, created_by: 'user-1', updated_at: '2026-10-21T00:00:00Z',
        },
        summary: {
            groups: [{ path: ['登录'], case_count: 1 }, { path: null, case_count: 1 }],
            case_count: 2, display_no: { 'c-1': 1, 'c-2': 2 }, incomplete: [],
            mindmap_url: '/test-cases/sets/set-1',
        },
    };
    const passthroughGate = () => ({ inspect: vi.fn().mockReturnValue(undefined) });

    it('先过确认门禁：被拦截时原样返回确认卡，一个字节都不发往后端', async () => {
        const blocked = {
            ok: false as const, status: 'failed' as const, result: null,
            error: { code: 'CONFIRM_REQUIRED', message: '待确认', details: null },
        };
        const confirmation = { inspect: vi.fn().mockReturnValue(blocked) };
        const agentApi = { request: vi.fn() };

        const result = await new CaseSetSaveTool(confirmation as never, agentApi as never).handle(saveArgs);

        expect(result.isError).toBe(true);
        expect(String(result.content?.[0]?.text)).toContain('CONFIRM_REQUIRED');
        expect(agentApi.request).not.toHaveBeenCalled();
        // 确认卡要逐条列出真正会写入的内容：动作、集合字段与每条用例标题。
        const summary = confirmation.inspect.mock.calls[0][0].summary;
        expect(confirmation.inspect.mock.calls[0][0].tool).toBe('codrive.case_set.save');
        expect(summary.action).toBe('新建用例集并写入用例');
        const values = summary.fields.map((field: { value: string }) => field.value);
        expect(values).toContain('登录用例集');
        expect(values).toContain('密码登录成功');
        expect(values).toContain('密码错误被拒');
    });

    it('放行后把原始载荷 POST 到 /api/agent/case-sets/save', async () => {
        const confirmation = passthroughGate();
        const agentApi = { request: vi.fn().mockResolvedValue(doneResp) };

        const result = await new CaseSetSaveTool(confirmation as never, agentApi as never).handle(saveArgs);

        expect(result.isError).toBeUndefined();
        expect(agentApi.request).toHaveBeenCalledWith('POST', '/api/agent/case-sets/save', saveArgs);
        expect(String(result.content?.[0]?.text)).toContain('mindmap_url');
    });

    it('set_id 给定时走更新路径，确认卡动作要说清是生成提案而不是直接改库', async () => {
        const confirmation = passthroughGate();
        const agentApi = {
            request: vi.fn().mockResolvedValue({
                request_id: 'atk-task-1', status: 'PROPOSAL_PENDING', proposal_id: 'proposal-1',
            }),
        };

        const result = await new CaseSetSaveTool(confirmation as never, agentApi as never)
            .handle({ ...saveArgs, set_id: 'set-1' });

        expect(result.isError).toBeUndefined();
        expect(confirmation.inspect.mock.calls[0][0].summary.action).toBe('更新用例集（生成变更提案）');
        expect(String(result.content?.[0]?.text)).toContain('PROPOSAL_PENDING');
    });

    it('dry_run 仅校验不落库，不过确认门禁', async () => {
        const confirmation = { inspect: vi.fn() };
        const agentApi = {
            request: vi.fn().mockResolvedValue({
                request_id: 'atk-task-1', status: 'DRY_RUN_REJECTED',
                summary: { case_count: 2, display_no: {}, incomplete: ['c-2'], mindmap_url: '' },
                violations: [{ key: 'c-2', violations: [{ field_key: 'level', reason: 'required' }] }],
            }),
        };

        const result = await new CaseSetSaveTool(confirmation as never, agentApi as never)
            .handle({ ...saveArgs, dry_run: true });

        expect(result.isError).toBeUndefined();
        expect(confirmation.inspect).not.toHaveBeenCalled();
        expect(agentApi.request).toHaveBeenCalledWith(
            'POST', '/api/agent/case-sets/save', expect.objectContaining({ dry_run: true }),
        );
        expect(String(result.content?.[0]?.text)).toContain('DRY_RUN_REJECTED');
    });

    it('返回的 request_id 不是本次的要判错，不能当成本次结果', async () => {
        const confirmation = passthroughGate();
        const agentApi = { request: vi.fn().mockResolvedValue({ ...doneResp, request_id: 'another-task' }) };

        const result = await new CaseSetSaveTool(confirmation as never, agentApi as never).handle(saveArgs);

        expect(result.isError).toBe(true);
    });

    it('缺 request_id 在打后端前就被拒', async () => {
        const confirmation = { inspect: vi.fn() };
        const agentApi = { request: vi.fn() };
        const { request_id: _omit, ...withoutRequestId } = saveArgs;

        const result = await new CaseSetSaveTool(confirmation as never, agentApi as never).handle(withoutRequestId);

        expect(result.isError).toBe(true);
        expect(confirmation.inspect).not.toHaveBeenCalled();
        expect(agentApi.request).not.toHaveBeenCalled();
    });

    it('describe 与入参说明要把幂等（task_id）与 dry_run 的语义说清', () => {
        const tool = new CaseSetSaveTool({ inspect: vi.fn() } as never, { request: vi.fn() } as never);

        expect(tool.description).toContain('request_id');
        expect(tool.description).toContain('task_id');
        expect(tool.description).toContain('dry_run');
        expect(tool.inputSchema.request_id.description).toContain('task_id');
        expect(tool.inputSchema.request_id.description).toContain('原结果');
        expect(tool.inputSchema.dry_run.description).toContain('仅校验不落库');
        // 与所有写工具同款：对外声明 confirm_token，调用入口摘走。
        expect(tool.inputSchema.confirm_token).toBeDefined();
    });
});
