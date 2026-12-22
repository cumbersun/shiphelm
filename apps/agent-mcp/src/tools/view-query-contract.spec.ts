import { describe, expect, it, vi } from 'vitest';
import { ViewQueryTool } from './view-query.tool';
import { WorkbenchQueryTool } from './workbench-query.tool';
import { mcpOutputSchemaForTool } from './tool-output-schema';

/**
 * 这一层守的是「工具真的返回了什么」和「对外声明它会返回什么」之间的缝。
 *
 * 2026-09-10 在 test 上踩到：codrive.view.query 有三种返回形状（列清单 / 交回候选 /
 * 跑视图），对外发布的 outputSchema 只写了最后一种。于是前两条分支被 **MCP SDK 在
 * 工具外层**直接拒掉，模型只看到一句 "Invalid structured content"——而"先列清单再挑
 * 一个跑"正是 describe 里教的第一步，等于最常用的入口是死的。
 *
 * 为什么既有的 view-query.tool.spec.ts 没拦住：它直调 handle() 并读 content[0].text，
 * 而那层校验发生在 handle() 之外。**直调 handle 的单测在这件事上给的是假信心。**
 * 所以这里换一条判据：拿工具真实产出的 result，用**对外发布的那份 schema** 去 parse。
 */

function resultOf(toolResult: { content: Array<{ text: string }> }): unknown {
    return JSON.parse(toolResult.content[0].text).result;
}

/** 用对外发布的 outputSchema 校验，失败时把 zod 的路径打出来，别只说"不匹配"。 */
function expectMatchesPublishedSchema(tool: string, result: unknown) {
    const parsed = mcpOutputSchemaForTool(tool).safeParse({
        ok: true, status: 'succeeded', result, error: null,
    });
    if (!parsed.success) {
        throw new Error(
            `${tool} 的返回体过不了它自己对外声明的 outputSchema，模型会拿到 `
            + `"Invalid structured content" 而看不到任何结果：\n`
            + JSON.stringify(parsed.error.issues, null, 2),
        );
    }
}

const VIEW_ID = '9f1e2d3c-4b5a-4697-8899-aabbccddeeff';

describe('codrive.view.query 三种返回形状都要过对外契约', () => {
    const summary = (viewId: string, name: string) => ({ view_id: viewId, name, entity: 'requirement' });
    const listPayload = (items: Array<ReturnType<typeof summary>>) => ({
        items, page: 1, page_size: 50, total: items.length,
    });

    it('不传 view：列清单', async () => {
        const api = { request: vi.fn().mockResolvedValue(listPayload([summary(VIEW_ID, '晨会看板')])) };
        const result = resultOf(await new ViewQueryTool(api as never).handle({}));
        expect((result as { result_type: string }).result_type).toBe('views');
        expectMatchesPublishedSchema('codrive.view.query', result);
    });

    it('名字对上多个：交回候选', async () => {
        const api = {
            request: vi.fn().mockResolvedValue(listPayload([
                summary(VIEW_ID, '晨会'),
                summary('1a2b3c4d-5e6f-4788-99aa-bbccddeeff00', '晨会'),
            ])),
        };
        const result = resultOf(await new ViewQueryTool(api as never).handle({ view: '晨会' }));
        expect((result as { result_type: string }).result_type).toBe('candidates');
        expectMatchesPublishedSchema('codrive.view.query', result);
    });

    it('指名一个视图：跑它', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({
                view: summary(VIEW_ID, '晨会看板'),
                columns: ['title', 'status'],
                rows: [{ title: '需求 A', status: 'in_progress', group_key: 'GateCodrive' }],
                page: 1, page_size: 50, total: 1,
            }),
        };
        const result = resultOf(await new ViewQueryTool(api as never).handle({ view: VIEW_ID }));
        expectMatchesPublishedSchema('codrive.view.query', result);
    });
});

describe('codrive.workbench.query 两个 part 都要过对外契约', () => {
    it('part=board', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({
                columns: [{
                    status: 'in_progress', status_label: '进行中', count: 1,
                    rows: [{ kind: 'task', work_item_id: VIEW_ID, title: '活儿', status: 'in_progress' }],
                    next_cursor: 'eyJ2IjoyfQ',
                }],
                generated_at: '2026-09-10T08:00:00Z',
            }),
        };
        const result = resultOf(await new WorkbenchQueryTool(api as never).handle({ part: 'board' }));
        expectMatchesPublishedSchema('codrive.workbench.query', result);
    });

    it('part=mentions', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({ unread_count: 0, items: [] }),
        };
        const result = resultOf(await new WorkbenchQueryTool(api as never).handle({ part: 'mentions' }));
        expectMatchesPublishedSchema('codrive.workbench.query', result);
    });
});
