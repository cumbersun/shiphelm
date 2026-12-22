import { describe, expect, it, vi } from 'vitest';
import { ViewQueryTool } from './view-query.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';
import { AgentApiError } from '../backend/agent-api-error';

const VIEW_ID = '9f1e2d3c-4b5a-4697-8899-aabbccddeeff';
const OTHER_VIEW_ID = '1a2b3c4d-5e6f-4788-99aa-bbccddeeff00';

function viewListPayload(items: Array<{ view_id: string; name: string }>) {
    return {
        items: items.map((item) => ({ ...item, entity: 'requirement' })),
        page: 1,
        page_size: 50,
        total: items.length,
    };
}

function runPayload(viewId = VIEW_ID) {
    return {
        view: { view_id: viewId, name: 'Codrive晨会看板', entity: 'requirement' },
        columns: ['title', 'status'],
        group_by: ['project'],
        rows: [{ title: '需求 A', status: 'in_progress', group_key: 'GateCodrive' }],
        page: 1,
        page_size: 50,
        total: 1,
    };
}

function payloadOf(result: { content: Array<{ text: string }> }) {
    return JSON.parse(result.content[0].text);
}

describe('ViewQueryTool', () => {
    it('不传 view 时只列清单，不跑任何一个视图', async () => {
        const api = { request: vi.fn().mockResolvedValue(viewListPayload([{ view_id: VIEW_ID, name: '晨会' }])) };
        const tool = new ViewQueryTool(api as never);

        const payload = payloadOf(await tool.handle({}));

        expect(api.request).toHaveBeenCalledTimes(1);
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/query-views:search', {});
        expect(payload.result.result_type).toBe('views');
    });

    it('给稳定 ID 时直接跑，不多绕一次列表', async () => {
        const api = { request: vi.fn().mockResolvedValue(runPayload()) };
        const tool = new ViewQueryTool(api as never);

        await tool.handle({ view: VIEW_ID, limit: 20 });

        expect(api.request).toHaveBeenCalledTimes(1);
        expect(api.request).toHaveBeenCalledWith(
            'POST', `/api/agent/query-views/${VIEW_ID}:run`, { limit: 20 },
        );
    });

    it('给名字且唯一命中时自动跑那一个', async () => {
        const api = {
            request: vi.fn()
                .mockResolvedValueOnce(viewListPayload([{ view_id: VIEW_ID, name: 'Codrive晨会看板' }]))
                .mockResolvedValueOnce(runPayload()),
        };
        const tool = new ViewQueryTool(api as never);

        const payload = payloadOf(await tool.handle({ view: 'Codrive晨会看板' }));

        expect(api.request.mock.calls[0][1]).toBe('/api/agent/query-views:search');
        expect(api.request.mock.calls[1][1]).toBe(`/api/agent/query-views/${VIEW_ID}:run`);
        expect(payload.result.rows[0].group_key).toBe('GateCodrive');
    });

    it('同名多个时返回候选，绝不静默取第一个', async () => {
        const api = {
            request: vi.fn().mockResolvedValue(viewListPayload([
                { view_id: VIEW_ID, name: '晨会看板' },
                { view_id: OTHER_VIEW_ID, name: '晨会看板' },
            ])),
        };
        const tool = new ViewQueryTool(api as never);

        const payload = payloadOf(await tool.handle({ view: '晨会看板' }));

        // 跑错了视图，返回的数据看起来完全正常——是最难发现的一类错。
        expect(api.request).toHaveBeenCalledTimes(1);
        expect(payload.result.result_type).toBe('candidates');
        expect(payload.result.candidates).toHaveLength(2);
    });

    it('一个都没匹配上时如实说明，不返回空结果冒充跑过了', async () => {
        const api = { request: vi.fn().mockResolvedValue(viewListPayload([])) };
        const tool = new ViewQueryTool(api as never);

        const payload = payloadOf(await tool.handle({ view: '不存在的视图' }));

        expect(payload.result.result_type).toBe('candidates');
        expect(payload.result.candidates).toHaveLength(0);
        expect(payload.result.message).toContain('没有找到');
    });

    it('跑出来的不是请求指名的那个视图时拒绝', async () => {
        const api = { request: vi.fn().mockResolvedValue(runPayload(OTHER_VIEW_ID)) };
        const tool = new ViewQueryTool(api as never);

        expect((await tool.handle({ view: VIEW_ID })).isError).toBe(true);
    });

    it.each([
        { view: VIEW_ID, status: 'in_progress' },
        { view: VIEW_ID, filter: {} },
        { entity: 'space' },
    ])('拒绝追加过滤条件这类非契约入参：%o', async (input) => {
        const api = { request: vi.fn() };
        const tool = new ViewQueryTool(api as never);

        const result = await tool.handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('describe 说清"筛选来自视图定义"，并给出该用哪个工具去另外筛', () => {
        const tool = new ViewQueryTool({ request: vi.fn() } as never);
        expect(tool.description).toContain('effective');
        expect(tool.description).toContain('保存定义');
    });

    // 2026-09-14 pre 实测：查一个不存在的 view_id 返回 INTERNAL_ERROR +
    // "sql: no rows in result set"。根因是 handle 里 `return this.runView(...)` 少了
    // await——async 函数返回未 await 的 Promise 时 try 块已经结束，rejection 绕过 catch，
    // 被外层兜底转成 INTERNAL_ERROR。后端一直返回的是对的 404 OBJECT_NOT_FOUND。
    // 这两条钉住"错误必须原样穿过 runView"，别再让 await 被顺手删掉。
    it('传稳定 view_id 查不到时，原样返回后端的 OBJECT_NOT_FOUND 而不是 INTERNAL_ERROR', async () => {
        const api = {
            request: vi.fn().mockRejectedValue(
                new AgentApiError('OBJECT_NOT_FOUND', 'sql: no rows in result set', 404),
            ),
        };
        const tool = new ViewQueryTool(api as never);

        const result = await tool.handle({ view: VIEW_ID });

        expect(result.isError).toBe(true);
        expect(result.structuredContent).toMatchObject({
            error: { code: 'OBJECT_NOT_FOUND' },
        });
    });

    it('按名字命中唯一视图后跑失败，同样原样返回后端错误码', async () => {
        const api = {
            request: vi.fn()
                .mockResolvedValueOnce(viewListPayload([{ view_id: VIEW_ID, name: '晨会' }]))
                .mockRejectedValueOnce(
                    new AgentApiError('PERMISSION_DENIED', 'view is not readable', 403),
                ),
        };
        const tool = new ViewQueryTool(api as never);

        const result = await tool.handle({ view: '晨会' });

        expect(result.isError).toBe(true);
        expect(result.structuredContent).toMatchObject({
            error: { code: 'PERMISSION_DENIED' },
        });
    });

    it('登记在主目录，且不在写目录（只读，不给 Agent 改视图）', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.view.query');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.view.query');
    });
});
