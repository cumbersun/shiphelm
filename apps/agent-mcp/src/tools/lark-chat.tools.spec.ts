import { describe, expect, it, vi } from 'vitest';
import { LarkChatGetTool } from './lark-chat-get.tool';
import { SaveLarkChatTool } from './save-lark-chat.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES, isAgentMcpWriteTool } from './tool-catalog';

/**
 * 2026-09-21 MCP 周审查第三轮 P1：需求/项目详情页上人能建飞书协作群、绑定/换绑/解绑，
 * Agent 侧一条路由一个工具都没有，连「这条需求绑了哪个群」都读不到。
 */
describe('协作群工具', () => {
    const binding = {
        bound: true, object_type: 'requirement', object_id: '11111111-1111-4111-8111-111111111111',
        chat_id: 'oc_abc', name: '需求群', chat_url: 'https://applink', member_count: 5,
        bind_source: 'auto', abee_joined: true,
    };

    it('读：把对象引用与类型都带进 query', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue(binding) };

        const result = await new LarkChatGetTool(agentApi as never)
            .handle({ object_type: 'requirement', object: 'REQ-188' });

        expect(result.isError).toBeUndefined();
        expect(agentApi.request).toHaveBeenCalledWith(
            'GET', '/api/agent/lark-chats?object_type=requirement&object_id=REQ-188',
        );
    });

    /** 没绑不是错误——报错会让模型说"查询失败"，而真相是"还没建群"。 */
    it('读：没绑定时照常返回，不报错', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({
            bound: false, object_type: 'project', object_id: '2222', abee_joined: false,
        }) };

        const result = await new LarkChatGetTool(agentApi as never)
            .handle({ object_type: 'project', object: 'PRJ-0851' });

        expect(result.isError).toBeUndefined();
        expect(String(result.content?.[0]?.text)).toContain('"bound":false');
    });

    /** 需求的群不能当成项目的群回给用户。 */
    it('读：返回的对象类型对不上要判错', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...binding, object_type: 'project' }) };

        const result = await new LarkChatGetTool(agentApi as never)
            .handle({ object_type: 'requirement', object: 'REQ-188' });

        expect(result.isError).toBe(true);
    });

    it('写：四个动作都走同一条 wire，且对象名转成 object_id', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveLarkChatTool(executor as never)
            .handle({ object_type: 'requirement', object: 'REQ-188', action: 'create' });

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.lark_chat.save',
            method: 'POST',
            path: '/api/agent/lark-chats',
            arguments: expect.objectContaining({ object_id: 'REQ-188', action: 'create' }),
        }));
    });

    /** 解绑不可逆，确认卡标题必须说出来——用户看不出后果就等于没确认。 */
    it('写：解绑的确认卡标题标明不可逆', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveLarkChatTool(executor as never)
            .handle({ object_type: 'project', object: 'PRJ-0851', action: 'unbind' });

        const call = executor.execute.mock.calls[0][0] as { confirmSummary?: unknown };
        expect(JSON.stringify(call.confirmSummary)).toContain('不可逆');
    });

    /** 建群的确认卡要说清"会真的建群并拉人"。 */
    it('写：建群的确认卡标题说清会拉人', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveLarkChatTool(executor as never)
            .handle({ object_type: 'requirement', object: 'REQ-188', action: 'create' });

        const call = executor.execute.mock.calls[0][0] as { confirmSummary?: unknown };
        expect(JSON.stringify(call.confirmSummary)).toContain('拉人');
    });

    it('写：不认识的动作直接拒', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveLarkChatTool(executor as never)
            .handle({ object_type: 'requirement', object: 'REQ-188', action: 'dissolve' });

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    /** chat 收群名是刻意的：让模型抄 oc_ 开头的不透明 ID 是 AI 不友好的典型。 */
    it('写：describe 说清 chat 可以直接写群名', () => {
        const schema = new SaveLarkChatTool({ execute: vi.fn() } as never)
            .inputSchema as Record<string, { description?: string }>;

        expect(String(schema.chat?.description)).toContain('群名');
        expect(String(schema.action?.description)).toContain('不可逆');
    });

    it('目录登记正确：读是读、写是写', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.lark_chat.get');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.lark_chat.save');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).toContain('codrive.lark_chat.save');
        expect(isAgentMcpWriteTool('codrive.lark_chat.get')).toBe(false);
        expect(isAgentMcpWriteTool('codrive.lark_chat.save')).toBe(true);
    });

    /**
     * 逐动作校验必须**在确认门禁之前**。2026-09-22 test e2e 实测：校验只放后端时，
     * bind 没给 chat 也会先发出一张确认卡，用户点了确认才发现参数错——
     * 白确认一次。这几条钉住工具层就拦下来、executor 根本不会被调用。
     */
    it.each([
        ['bind 没给 chat', { object_type: 'requirement', object: 'REQ-188', action: 'bind' }],
        ['rebind 没给 chat', { object_type: 'project', object: 'PRJ-1', action: 'rebind' }],
        ['create 却给了 chat', { object_type: 'requirement', object: 'REQ-188', action: 'create', chat: '某群' }],
        ['unbind 却给了 chat', { object_type: 'project', object: 'PRJ-1', action: 'unbind', chat: '某群' }],
        ['bind 却给了 name', { object_type: 'requirement', object: 'REQ-188', action: 'bind', chat: '某群', name: '改名' }],
        // 空串不是"给了 chat"。trimmedText 只是 z.string()，拦不住空串，所以这里用 nonempty。
        ['bind 给了空串 chat', { object_type: 'requirement', object: 'REQ-188', action: 'bind', chat: '   ' }],
    ])('写：%s —— 在发确认票之前就拒', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveLarkChatTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute, '走到 executor 就意味着确认票已经发出去了').not.toHaveBeenCalled();
    });

});
