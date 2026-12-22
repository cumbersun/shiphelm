import { describe, expect, it, vi } from 'vitest';
import { AGENT_MCP_TOOL_NAMES } from './tool-catalog';
import { SaveBugTool } from './save-bug.tool';

const resolved = (entity_type: string, id: string, display_name: string) => ({ resolution: 'resolved', entity: { entity_type, id, display_name }, candidates: [] });

const CREATE_ARGS = {
    title: '保存按钮点击无反应',
    bug_info: '在需求详情页点击保存，页面无任何响应，控制台无报错。',
    severity: 'critical',
    bug_type: 'functional',
    client_types: ['web'],
    discovery_method: 'testing',
    discovery_phase: 'qa',
    primary_business_id: 'biz-1',
    reproducible: 'consistent' as const,
};

describe('SaveBugTool', () => {
    it('forwards managed screenshot IDs on both create and attachment-only update', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const tool = new SaveBugTool(executor as never);
        const attachment_upload_ids = ['11111111-1111-4111-8111-111111111111'];

        await tool.handle({ ...CREATE_ARGS, attachment_upload_ids });
        await tool.handle({ id: 'BUG-28553', attachment_upload_ids });

        expect(executor.execute).toHaveBeenNthCalledWith(1, expect.objectContaining({
            path: '/api/agent/bugs',
            arguments: expect.objectContaining({ attachment_upload_ids }),
        }));
        expect(executor.execute).toHaveBeenNthCalledWith(2, expect.objectContaining({
            path: '/api/agent/bugs/BUG-28553',
            arguments: { bug_id: 'BUG-28553', patch: { attachment_upload_ids } },
        }));
    });

    it('shows verified space and assignee names while preserving write IDs', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const names: Record<string, string> = { 'space-1': '生产空间', 'user-1': '张三', 'biz-1': '业务线' };
        const api = { request: vi.fn(async (_method: string, _path: string, body: { query: string; entity_types: string[] }) =>
            resolved(body.entity_types[0], body.query, names[body.query])) };
        await new SaveBugTool(executor as never, undefined, api as never).handle({
            ...CREATE_ARGS, space_id: 'space-1', assignee_user_ids: ['user-1'],
        });
        const call = executor.execute.mock.calls[0][0];
        expect(call.arguments).toMatchObject({ space_id: 'space-1', assignee_user_ids: ['user-1'] });
        expect(call.confirmSummary.fields).toEqual(expect.arrayContaining([
            { label: '所属空间', value: '生产空间' }, { label: '经办人', value: '张三' },
        ]));
    });

    it('shows the linked requirement name while writing its original ID', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const api = { request: vi.fn(async (_method: string, _path: string, body: { query: string; entity_types: string[] }) =>
            resolved(body.entity_types[0], body.query, body.query === 'req-1' ? 'REQ-3486 议题提报管理' : '业务线')),
            validateCurrentSession: vi.fn().mockResolvedValue({ userId: 'user-me' }) };
        await new SaveBugTool(executor as never, undefined, api as never).handle({ ...CREATE_ARGS, requirement_id: 'req-1' });
        const call = executor.execute.mock.calls[0][0];
        expect(call.arguments.requirement_id).toBe('req-1');
        expect(call.confirmSummary.fields).toContainEqual({ label: '关联需求', value: 'REQ-3486 议题提报管理' });
    });

    it('does not issue a confirmation when a name cannot be verified', async () => {
        const executor = { execute: vi.fn() };
        const api = { request: vi.fn().mockResolvedValue({ resolution: 'not_found', candidates: [] }) };
        const result = await new SaveBugTool(executor as never, undefined, api as never).handle({ ...CREATE_ARGS, space_id: 'space-1' });
        expect(executor.execute).not.toHaveBeenCalled();
        expect(result.structuredContent?.ok).toBe(false);
    });

    it('rejects a resolved name for a different ID', async () => {
        const executor = { execute: vi.fn() };
        const api = { request: vi.fn().mockResolvedValue(resolved('space', 'space-other', '其他空间')) };
        const result = await new SaveBugTool(executor as never, undefined, api as never).handle({ ...CREATE_ARGS, space_id: 'space-1' });
        expect(executor.execute).not.toHaveBeenCalled();
        expect(result.structuredContent?.ok).toBe(false);
    });

    it('shows the authenticated creator name for the default assignee', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const api = { request: vi.fn(async (_method: string, _path: string, body: { query: string; entity_types: string[] }) =>
            resolved(body.entity_types[0], body.query, body.query === 'user-me' ? '李四' : '业务线')),
            validateCurrentSession: vi.fn().mockResolvedValue({ userId: 'user-me' }) };
        await new SaveBugTool(executor as never, undefined, api as never).handle(CREATE_ARGS);
        expect(executor.execute.mock.calls[0][0].confirmSummary.fields).toContainEqual({ label: '经办人', value: '李四' });
        expect(executor.execute.mock.calls[0][0].arguments).not.toHaveProperty('assignee_user_ids');
    });
    // T27：意图测试 A6——"开一条 P0 的 {功能性标题}" 被误路由到建 Bug（PRD 字样库里这是建需求正例）。
    // 消歧规则必须在 save-bug / save-requirement 两侧对称声明，只写一边就会退回"默认选一个"的老行为；
    // 同时要保留"已明说类型/标题自带缺陷信号/在详情页上下文"的免问出口，避免过度追问。
    it('declares the create-target disambiguation rule with an opt-out', () => {
        const { description } = new SaveBugTool({ execute: vi.fn() } as never);

        expect(description).toContain('新建前先定对象类型');
        expect(description).toContain('先向用户问清楚');
        expect(description).not.toContain('ask_user_input');
        expect(description).toContain('不要多此一问');
    });

    it('registers under the merged tool name', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.bug.save');
    });

    // ---- create branch (id omitted) ----

    it('creates via legacy wire name, flat arguments and POST when id is omitted', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        const result = await new SaveBugTool(executor as never).handle(CREATE_ARGS);

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.bug.create',
            target: { type: 'business', id: 'biz-1' },
            // 模型侧 bug_info 在 wire 层落回 description（2026-09-07 改名）。
            arguments: (({ bug_info: info, ...rest }) => ({ ...rest, description: info }))(CREATE_ARGS),
            method: 'POST',
            path: '/api/agent/bugs',
        }));
        expect(result).toBe(toolResult);
    });

    it('targets the requirement when creating with requirement_id', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveBugTool(executor as never).handle({ ...CREATE_ARGS, requirement_id: 'req-1' });

        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ target: { type: 'requirement', id: 'req-1' } }),
        );
    });

    it('creates without assignee_user_ids (unassigned, per 2026-08-14 拍板)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveBugTool(executor as never).handle(CREATE_ARGS);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: expect.not.objectContaining({ assignee_user_ids: expect.anything() }),
            }),
        );
    });

    it('passes assignee_user_ids through when explicitly provided on create', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveBugTool(executor as never).handle({ ...CREATE_ARGS, assignee_user_ids: ['user-1'] });

        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: expect.objectContaining({ assignee_user_ids: ['user-1'] }) }),
        );
    });

    // 2026-09-22：分类字段从这张"必填"清单里移出去了（见下一条用例）。
    // 只剩标题和描述——它们是这条 Bug 的全部信息来源，缺了建出来也没意义。
    it.each([
        ['title', 'title'],
        ['bug_info', 'bug_info'],
    ])('still enforces create-required %s', async (_name, field) => {
        const executor = { execute: vi.fn() };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input[field];

        const result = await new SaveBugTool(executor as never).handle(input);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // 2026-09-22：AI 建 Bug 的第一性原理是**给人省事**——只要有标题和描述就必须建得成，
    // 不能因为四个分类字段把自动化卡死。原设计把"推不出就取 is_default"这条规则只写在
    // Abee 的系统提示词里，schema 仍标必填；对没有系统提示词的通用 MCP 客户端
    // （Claude Code / Codex / Cursor）就是一堵墙，test 上实测四个字段全报 Required。
    //
    // 放开的前提是服务端真的会补：validateAgentBugCreate 只要求 title+description，
    // applyAgentBugEnumDefaults 按 enum_configs.is_default 补值，且 test 与 prod
    // 实测默认项一致且均为启用态。所以这里守的是"省略也放行到后端"。
    it.each([
        ['bug_type', 'bug_type'],
        ['client_types', 'client_types'],
        ['discovery_method', 'discovery_method'],
        ['discovery_phase', 'discovery_phase'],
    ])('accepts create with %s omitted (server fills the platform default)', async (_name, field) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input[field];

        const result = await new SaveBugTool(executor as never).handle(input);

        expect(result.isError).toBeFalsy();
        expect(executor.execute).toHaveBeenCalled();
        // 关键：不能在工具层悄悄替模型编一个值——必须原样缺着交给后端，
        // 否则后端的 applyAgentBugEnumDefaults 永远不会被执行。
        expect(Object.keys(executor.execute.mock.calls[0][0].arguments)).not.toContain(field);
    });

    // 四个一起省略 = 「只给标题和描述建一条 Bug」这条最基本的路径，必须通。
    it('accepts create with only title and description (the whole point of AI bug filing)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const result = await new SaveBugTool(executor as never).handle({
            title: CREATE_ARGS.title, bug_info: CREATE_ARGS.bug_info,
            primary_business_id: CREATE_ARGS.primary_business_id,
        });

        expect(result.isError).toBeFalsy();
        expect(executor.execute).toHaveBeenCalled();
    });

    // T126（PD 2026-08-27 拍板"业务线选填，空缺也直接建"）：primary_business_id 省略必须
    // 放行到后端，由后端落该空间的"无归属"占位业务线（对齐建需求 T30/T123 的占位机制）。
    // 此前的 schema 必填正是"用户明说业务线先空着仍被反复追问"的拦截点。
    // F11（2026-08-30）推翻 T131：primary_business_id 改为选填，留空即建，显示「无」。
    // 留空时 Bug 靠自己的 space_id 定位空间（bugs.space_id，F8），不会成为孤儿数据。
    it('accepts create with primary_business_id omitted (F11: business optional)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input.primary_business_id;

        const result = await new SaveBugTool(executor as never).handle(input);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // T113（PD 拍板 2026-08-26，推翻 T71.1）：severity 放开为可选——留空由后端按 major 兜底，
    // 不必为它单独打断用户问 ask_user_input。
    it('accepts create with severity omitted', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input.severity;

        const result = await new SaveBugTool(executor as never).handle(input);

        expect(result.isError).toBeFalsy();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: expect.not.objectContaining({ severity: expect.anything() }) }),
        );
    });

    it.each([
        ['status', { ...CREATE_ARGS, status: 'resolved' }],
        ['resolution', { ...CREATE_ARGS, resolution: { reason: 'fixed' } }],
        ['assignee_change', { ...CREATE_ARGS, assignee_change: { operation: 'add', user_ids: ['u1'] } }],
        ['expected_result', { ...CREATE_ARGS, expected_result: 'should save' }],
    ])('rejects update-only %s on the create branch', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveBugTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // ---- update branch (id provided) ----

    it('updates via legacy wire name, repacked patch and PATCH when id is provided', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        const result = await new SaveBugTool(executor as never).handle({
            id: 'bug/1',
            status: 'resolved',
            resolution: { reason: 'fixed', version: '1.2.0' },
        });

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.bug.update',
            target: { type: 'bug', id: 'bug/1' },
            arguments: {
                bug_id: 'bug/1',
                patch: { status: 'resolved', resolution: { reason: 'fixed', version: '1.2.0' } },
            },
            method: 'PATCH',
            path: '/api/agent/bugs/bug%2F1',
        }));
        expect(result).toBe(toolResult);
    });

    it('supports incremental assignee and watcher changes on update', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveBugTool(executor as never).handle({
            id: 'bug-1',
            assignee_change: { operation: 'replace', remove_user_ids: ['u1'], add_user_ids: ['u2'] },
            watcher_change: { operation: 'add', user_ids: ['u3'] },
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: expect.objectContaining({
                    patch: expect.objectContaining({
                        assignee_change: { operation: 'replace', remove_user_ids: ['u1'], add_user_ids: ['u2'] },
                    }),
                }),
            }),
        );
    });

    it('rejects create-only assignee_user_ids on the update branch', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveBugTool(executor as never)
            .handle({ id: 'bug-1', assignee_user_ids: ['user-1'] });

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('allows clearing the requirement link with an empty string on update', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveBugTool(executor as never).handle({ id: 'bug-1', requirement_id: '' });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: { bug_id: 'bug-1', patch: { requirement_id: '' } } }),
        );
    });

    it.each([
        ['empty patch', { id: 'bug-1' }],
        ['backend-owned status value', { id: 'bug-1', status: 'in_progress' }],
    ])('still delegates backend-owned update-side %s validation', async (_name, input) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveBugTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // ---- shared ----

    it('rejects unknown and camelCase transport fields on both branches', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveBugTool(executor as never);

        const camel = await tool.handle({ ...CREATE_ARGS, bugType: 'functional' });
        const unknown = await tool.handle({ id: 'bug-1', not_a_field: 1 });

        expect(camel.isError).toBe(true);
        expect(unknown.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T26.1：T26 验收实测暴露的残差——describe 原来写成 "fixed=已修复" 这种释义式，
    // 模型要么直接传中文（BUG-1307 落库 reason="已修复"），要么绕开 reason 改填 note
    // （BUG-1301 把"设计如此"塞进 note）。全库历史数据存的都是英文 item_key，这两条是异类。
    // 取值口径必须是强制式表述，且要说清 note 不能替代 reason。
    it('states that reason only accepts english item_keys and that note cannot replace it', () => {
        const { inputSchema } = new SaveBugTool({ execute: vi.fn() } as never);
        const resolution = (inputSchema as Record<string, { _def?: { innerType?: unknown } }>).resolution;
        const shape = (resolution?._def?.innerType as { shape: Record<string, { description?: string }> }).shape;

        expect(shape.reason.description).toContain('只接受下列英文 item_key');
        expect(shape.reason.description).toContain('中文一律不要传');
        expect(shape.reason.description).toContain('不要改填 note 绕过去');
        expect(shape.note.description).toContain('不能替代 reason');
    });

    // T26：resolveResult 是 enum.list 的字段名，不是参数名。模型据此猜键时，
    // 报错必须带上这一层的合法键，否则只能继续猜（BUG-1307/1301 三次猜键失败的根因）。
    it('reports the allowed resolution keys when the model guesses resolveResult as a key', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveBugTool(executor as never)
            .handle({ id: 'bug-1', status: 'resolved', resolution: { resolveResult: 'fixed' } });

        expect(result.isError).toBe(true);
        const envelope = result.structuredContent as {
            error: { details: Array<{ code: string; path: unknown[]; allowed_keys?: string[] }> };
        };
        const issue = envelope.error.details.find((item) => item.code === 'unrecognized_keys');
        expect(issue?.path).toEqual(['resolution']);
        expect(issue?.allowed_keys).toEqual(['reason', 'version', 'note']);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T56-P1-2：assignee_change/watcher_change 是 discriminatedUnion（userIdChange），不是普通
    // .strict() 对象——修 T26 时没覆盖到这类字段，模型在这里传错键名同样只能瞎猜。这里钉死两点：
    // (1) 报错要精确落在提交时选中的那个 operation 分支的合法键上（不是四个分支键名混在一起）；
    // (2) 不同 operation 分支（add 用 user_ids，replace 用 remove_user_ids/add_user_ids）分支识别正确。
    it('reports the exact operation-branch allowed keys when assignee_change has an unknown key', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveBugTool(executor as never).handle({
            id: 'bug-1',
            assignee_change: { operation: 'add', user_ids: ['u1'], member_id: 'u1' },
        });

        expect(result.isError).toBe(true);
        const envelope = result.structuredContent as {
            error: { details: Array<{ code: string; path: unknown[]; allowed_keys?: string[] }> };
        };
        const issue = envelope.error.details.find((item) => item.code === 'unrecognized_keys');
        expect(issue?.path).toEqual(['assignee_change']);
        expect(issue?.allowed_keys).toEqual(['operation', 'user_ids']);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('reports the replace-branch allowed keys (remove_user_ids/add_user_ids, not user_ids) for watcher_change', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveBugTool(executor as never).handle({
            id: 'bug-1',
            watcher_change: { operation: 'replace', remove_user_ids: ['u1'], add_user_ids: ['u2'], user_ids: ['u3'] },
        });

        expect(result.isError).toBe(true);
        const envelope = result.structuredContent as {
            error: { details: Array<{ code: string; path: unknown[]; allowed_keys?: string[] }> };
        };
        const issue = envelope.error.details.find((item) => item.code === 'unrecognized_keys');
        expect(issue?.path).toEqual(['watcher_change']);
        expect(issue?.allowed_keys).toEqual(['operation', 'remove_user_ids', 'add_user_ids']);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T26：合法键要按"当前校验的那一层"给——创建分支不能列出 update-only 字段。
    it('scopes allowed keys to the create branch when an update-only field is sent on create', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveBugTool(executor as never)
            .handle({ ...CREATE_ARGS, expected_result: 'should not be accepted on create' });

        expect(result.isError).toBe(true);
        const envelope = result.structuredContent as {
            error: { details: Array<{ code: string; allowed_keys?: string[] }> };
        };
        const issue = envelope.error.details.find((item) => item.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toContain('title');
        expect(issue?.allowed_keys).not.toContain('expected_result');
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('rejects an invalid reproducible enum value', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveBugTool(executor as never)
            .handle({ ...CREATE_ARGS, reproducible: 'sometimes' });

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T17-1（2026-08-17）：reproducible 对齐手工建 Bug 表单，不再强制必填。
    it('allows creating without reproducible (aligned with the manual create form)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input.reproducible;

        const result = await new SaveBugTool(executor as never).handle(input);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: expect.not.objectContaining({ reproducible: expect.anything() }),
            }),
        );
    });

    // ---- T16 事后加固：description 里 <img src> 域名白名单 ----

    it('strips a fabricated/untrusted <img> host out of description before it reaches the backend', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const description = '<p>现场截图：</p><img src="https://codrive-platform-url/a.png">';

        await new SaveBugTool(executor as never).handle({ ...CREATE_ARGS, bug_info: description });

        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: expect.objectContaining({ description: '<p>现场截图：</p>' }) }),
        );
    });

    it('keeps an <img> whose host is in the injected config allowlist', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const description = '<img src="https://cdn.example.com/a.png">';
        const config = { trustedMaterialImageHosts: ['cdn.example.com'] };

        await new SaveBugTool(executor as never, config as never).handle({ ...CREATE_ARGS, bug_info: description });

        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: expect.objectContaining({ description }) }),
        );
    });
});

// 2026-09-04 work_item 事故同款加固：description 补"绝不当备注" + 确认卡服务端逐字段下发。
describe('SaveBugTool description misuse guard + server confirm summary', () => {
    const tool = new SaveBugTool({ execute: vi.fn() } as never);
    const schema = tool.inputSchema as Record<string, { description?: string } | undefined>;
    const describeText = schema.bug_info?.description ?? '';

    // 2026-09-07：模型可见字段改名 bug_info（理由见 input-schema.ts），wire 层仍是 description。
    it('exposes bug_info instead of description, keeps the rich-text guidance and the not-a-note rule', () => {
        expect(schema.description).toBeUndefined();
        expect(describeText).toMatch(/platform rich-text HTML/i);
        expect(describeText).toContain('Not a note, reason or summary of the current call');
        expect(tool.description).toContain('title 和 bug_info');
        expect(tool.description).not.toContain('【必填只有 title 和 description】');
    });

    // 2026-09-22：这条口径同时写在三处——工具 description、schema、Abee 系统提示词。
    // 只写一处是不够的：没有系统提示词的通用 MCP 客户端只看 description 与 schema，
    // 而三处一旦漂移就会重演 T131 的死循环（提示词说可选、schema 说必填）。
    // 这里守 description 这一份，同批的 schema 由上面的 "accepts create with %s omitted" 守。
    it('description 与 schema 口径一致：只有标题和描述是必须的，分类字段不要追问用户', () => {
        // 必填清单只有两项，且明说其余不要问用户。
        expect(tool.description).toMatch(/只有 title 和 bug_info（Bug 描述正文）是必须的/);
        expect(tool.description).toContain('不要追问用户');
        // 四个分类字段要点名，并说清"推不出留空、服务端补默认项"——否则通用客户端
        // 会以为留空是错的，退回去问用户。
        for (const field of ['bug_type', 'client_types', 'discovery_method', 'discovery_phase']) {
            expect(tool.description).toContain(field);
        }
        expect(tool.description).toContain('推断不出就留空');
        // 兜底项的字面值要与后端 enum_configs.is_default 对得上（test 与 prod 实测一致）。
        expect(tool.description).toContain('functional / fe / qc_test / test');
        // 反证：不能再出现把这四个说成必填的措辞。
        expect(tool.description).not.toMatch(/分类字段[^。]*必填/);
    });

    it('rejects the old description key and reports bug_info in allowed_keys, on create and on update', async () => {
        const executor = { execute: vi.fn() };
        const t = new SaveBugTool(executor as never);
        // 不断言 hint：见 save-work-item.tool.spec.ts 同名注释——这条路径走不到 fromValidationError。
        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const { bug_info: _body, ...createWithoutBody } = CREATE_ARGS;
        for (const args of [{ ...createWithoutBody, description: '正文' }, { id: 'bug-1', description: '用户已确认' }]) {
            const result = await t.handle(args);
            const issue = (result.structuredContent as Envelope).error.details.find((d) => d.code === 'unrecognized_keys');
            expect(result.isError).toBe(true);
            expect(issue?.allowed_keys).toContain('bug_info');
            expect(issue?.allowed_keys).not.toContain('description');
        }
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('reports a missing create body under bug_info, never under the wire name description', async () => {
        const { bug_info: _body, ...withoutBody } = CREATE_ARGS;
        const result = await new SaveBugTool({ execute: vi.fn() } as never).handle(withoutBody);
        type Envelope = { error: { details: Array<{ path: unknown[] }> } };
        const paths = (result.structuredContent as Envelope).error.details.map((d) => d.path.join('.'));
        expect(paths).toContain('bug_info');
        expect(paths).not.toContain('description');
    });

    it('sends a server-built summary on update, with nested resolution rendered and description truncated', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new SaveBugTool(executor as never).handle({
            id: 'bug-1',
            status: 'resolved',
            resolution: { reason: 'fixed', version: '1.2.0' },
            bug_info: 'x'.repeat(200),
        });
        const call = executor.execute.mock.calls[0][0] as { confirmSummary: { action: string; fields: Array<{ label: string; value: string }> } };
        expect(call.confirmSummary.action).toBe('更新 Bug');
        const byLabel = Object.fromEntries(call.confirmSummary.fields.map((f) => [f.label, f.value]));
        expect(byLabel['Bug']).toBe('bug-1');
        expect(byLabel['状态']).toBe('resolved');
        expect(byLabel['解决信息']).toBe('{"reason":"fixed","version":"1.2.0"}');
        expect(byLabel['描述']).toBe(`${'x'.repeat(80)}…`);
    });

    it('sends a server-built summary on create', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new SaveBugTool(executor as never).handle(CREATE_ARGS);
        const call = executor.execute.mock.calls[0][0] as { confirmSummary: { action: string; fields: Array<{ label: string; value: string }> } };
        expect(call.confirmSummary.action).toBe('新建 Bug');
        expect(call.confirmSummary.fields.map((f) => f.label)).toEqual(expect.arrayContaining(['标题', '描述']));
    });

    /**
     * 2026-09-21 的 MCP 审查：需求能打标签、Bug 与项目不能，两轮都被当成"同资源族已覆盖"
     * 跳过，直到用户撞上。这组钉住 Bug 侧真的把增量传到了 wire patch，
     * 而不是只在 schema 里摆一个字段。
     */
    it('把 tag_changes 原样传进 wire patch', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveBugTool(executor as never).handle({
            id: 'BUG-101',
            tag_changes: [{ operation: 'add', name: '宣发' }],
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: expect.objectContaining({
                    patch: expect.objectContaining({
                        tag_changes: [{ operation: 'add', name: '宣发' }],
                    }),
                }),
            }),
        );
    });

    /** 确认卡要让用户看见这次动了标签——看不见就等于没有确认。 */
    it('确认卡里标签变更看得见', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveBugTool(executor as never).handle({
            id: 'BUG-101',
            tag_changes: [{ operation: 'add', name: '宣发' }],
        });

        const call = executor.execute.mock.calls[0][0] as { confirmSummary?: unknown };
        expect(JSON.stringify(call.confirmSummary)).toContain('标签变更');
    });

    /** describe 必须说清真实行为：不存在的名字会**新建** CUSTOM 标签，且每条最多 10 个。 */
    it('tag_changes 的说明写的是真实行为', () => {
        const schema = new SaveBugTool({ execute: vi.fn() } as never)
            .inputSchema as Record<string, { description?: string }>;
        const desc = String(schema.tag_changes?.description ?? '');

        expect(desc).toContain('delta, not a replacement');
        expect(desc).toContain('creates a new CUSTOM tag');
        expect(desc).toContain('at most 10 CUSTOM tags');
        expect(desc).toContain('codrive.enum.list');
        expect(desc).not.toContain('does not create tags');
    });

});

it('仅在预览返回同一 Bug 时允许请求删除确认', async () => {
    const executor={execute:vi.fn()};
    const api={request:vi.fn().mockResolvedValue({id:'11111111-1111-4111-8111-111111111111',number:'BUG-99',title:'其他 Bug',version:'a'.repeat(64),children:1})};
    const tool=new SaveBugTool(executor as never,undefined,api as never);
    await tool.handle({id:'BUG-100',operation:'delete'});
    expect(executor.execute).not.toHaveBeenCalled();
});
