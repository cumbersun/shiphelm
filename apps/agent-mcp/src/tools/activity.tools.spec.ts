import { describe, expect, it, vi } from 'vitest';
import { ActivityListTool } from './activity-list.tool';
import { ActivitySaveTool } from './activity-save.tool';
import { ActivityAttachmentGetTool } from './activity-attachment-get.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

describe('activity tools', () => {
    it('registers the three activity tools and retires the legacy comment tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.activity.list');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.activity.save');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.activity.attachment.get');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).toContain('codrive.activity.save');
        // 旧工具读的是另一套存储，留着只会让模型读到过期数据。
        expect(AGENT_MCP_TOOL_NAMES).not.toContain('codrive.comment.list');
    });
});

describe('ActivityListTool', () => {
    it('reads an object timeline', async () => {
        const api = { request: vi.fn().mockResolvedValue(timeline()) };

        const response = await new ActivityListTool(api as never)
            .handle({ object_type: 'requirement', object_id: 'REQ-2847' });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/activity:list', {
            object_type: 'requirement', object_id: 'REQ-2847',
        });
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { items: [{ item_type: 'comment' }, { item_type: 'system_event' }] },
        });
    });

    it('reads replies when a parent item is given', async () => {
        const api = { request: vi.fn().mockResolvedValue({ ...timeline(), items: [] }) };

        await new ActivityListTool(api as never).handle({
            object_type: 'bug', object_id: 'BUG-101', parent_item_id: 'c-1', parent_item_type: 'comment',
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/activity:list', {
            object_type: 'bug', object_id: 'BUG-101', parent_item_id: 'c-1', parent_item_type: 'comment',
        });
    });

    it('rejects an unsupported object type before calling the backend', async () => {
        const api = { request: vi.fn() };

        const response = await new ActivityListTool(api as never)
            .handle({ object_type: 'card', object_id: 'x' });

        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('mentions system events so the model knows they are readable here', () => {
        expect(new ActivityListTool({} as never).description).toContain('系统事件');
    });
});

describe('ActivitySaveTool', () => {
    function capturingExecutor() {
        const calls: Array<Record<string, unknown>> = [];
        return {
            calls,
            executor: { execute: (request: Record<string, unknown>) => { calls.push(request); return Promise.resolve({ content: [] }); } },
        };
    }

    it('creates a comment through the write executor', async () => {
        const { calls, executor } = capturingExecutor();

        await new ActivitySaveTool(executor as never).handle({
            item_type: 'comment', object_type: 'bug', object_id: 'BUG-101', content: '复现了，我来跟',
        });

        expect(calls[0]).toMatchObject({
            tool: 'codrive.activity.save', method: 'POST', path: '/api/agent/activity/items',
        });
        expect(calls[0].confirmSummary).toMatchObject({ action: '发表评论' });
    });

    it('switches the confirmation wording to edit when an id is given', async () => {
        const { calls, executor } = capturingExecutor();

        await new ActivitySaveTool(executor as never).handle({
            item_type: 'topic', id: 't-1', status: 'resolved',
        });

        expect(calls[0].confirmSummary).toMatchObject({ action: '编辑话题' });
    });

    // 确认卡若把 base64 正文原样展开，几 MB 的乱码会把卡片彻底撑爆。
    it('keeps base64 attachment bodies out of the confirmation card', async () => {
        const { calls, executor } = capturingExecutor();
        const content_base64 = 'A'.repeat(4000);

        await new ActivitySaveTool(executor as never).handle({
            item_type: 'comment', object_type: 'bug', object_id: 'b1', content: 'x',
            attachments: [{ file_name: 'shot.png', content_base64 }],
        });

        const summary = JSON.stringify(calls[0].confirmSummary);
        expect(summary).not.toContain(content_base64);
        expect(summary).toContain('shot.png');
        expect(summary).toContain('KB');
    });

    it('truncates a long body in the confirmation card', async () => {
        const { calls, executor } = capturingExecutor();

        await new ActivitySaveTool(executor as never).handle({
            item_type: 'comment', object_type: 'bug', object_id: 'b1', content: '很长的正文'.repeat(100),
        });

        const field = (calls[0].confirmSummary as { fields: Array<{ label: string; value: string }> })
            .fields.find((item) => item.label === '正文');
        expect(field?.value.length).toBeLessThan(100);
        expect(field?.value.endsWith('…')).toBe(true);
    });

    it('rejects an unknown item type before reaching the executor', async () => {
        const { calls, executor } = capturingExecutor();

        const response = await new ActivitySaveTool(executor as never)
            .handle({ item_type: 'system_event', object_type: 'bug', object_id: 'b1', content: 'x' });

        expect(response.isError).toBe(true);
        expect(calls).toHaveLength(0);
    });

    it('advertises confirm_token and warns against nested self-replies', () => {
        const tool = new ActivitySaveTool({} as never);

        expect(tool.inputSchema.confirm_token).toBeDefined();
        expect(tool.description).toContain('不要再调用本工具重复发一遍');
    });
});

describe('ActivityAttachmentGetTool', () => {
    it('exchanges an attachment id for a signed url', async () => {
        const api = { request: vi.fn().mockResolvedValue({ attachment_id: 'att-1', url: 'https://cdn.test/x?sig=1' }) };

        const response = await new ActivityAttachmentGetTool(api as never).handle({ attachment_id: 'att-1' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/activity/attachments/att-1/download-url');
        expect(response.isError).toBeUndefined();
    });

    it('fails closed when the backend answers for a different attachment', async () => {
        const api = { request: vi.fn().mockResolvedValue({ attachment_id: 'att-9', url: 'https://cdn.test/x' }) };

        const response = await new ActivityAttachmentGetTool(api as never).handle({ attachment_id: 'att-1' });

        expect(response.isError).toBe(true);
    });
});

function timeline() {
    return {
        object_type: 'requirement',
        object_id: 'c5ffdd28-5848-49df-b953-6f38a314599b',
        has_more: false,
        items: [
            {
                id: 'c-1', item_type: 'comment', object_type: 'requirement', object_id: 'r-1',
                content: '这条需求要拆两块', mentioned_user_ids: [], attachments: [],
                reply_count: 0, occurred_at: '2026-09-02T12:00:00Z',
            },
            {
                id: 'e-1', item_type: 'system_event', object_type: 'requirement', object_id: 'r-1',
                content: '将需求状态从 需求测试 变更为 需求开发', event_type: 'status_changed',
                mentioned_user_ids: [], attachments: [], reply_count: 0,
                occurred_at: '2026-09-02T11:00:00Z',
            },
        ],
    };
}
