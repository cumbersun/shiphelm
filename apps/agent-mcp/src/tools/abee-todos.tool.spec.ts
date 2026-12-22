import { describe, expect, it, vi } from 'vitest';
import { mcpOutputSchemaForTool } from './tool-output-schema';
import { AbeeTodosTool } from './abee-todos.tool';

describe('codrive.abee.todos', () => {
    it('uses authenticated message scope and forwards only bounded pagination', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], has_more: true, next_cursor: 'opaque', unverified_count: 1, checked_at: '2026-10-20T11:30:00Z' }) };
        const tool = new AbeeTodosTool(api as never);
        const result = await tool.handle({ view: 'mine', limit: 5, cursor: 'opaque/page' });
        expect(result.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/abee-todos?view=mine&limit=5&cursor=opaque%2Fpage');
        expect(String(result.content[0]?.text)).toContain('unverified_count');
        for (const args of [{ chat_id: 'oc_other' }, { actor: 'ou_other' }, { view: 'all' }, { limit: 1.5 }]) {
            expect((await tool.handle(args)).isError).toBe(true);
        }
        expect(api.request).toHaveBeenCalledTimes(1);
    });
    it('rejects an invalid backend contract instead of inventing task state', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [{ status: 'done' }], has_more: false }) };
        expect((await new AbeeTodosTool(api as never).handle({})).isError).toBe(true);
    });
});

describe('pre-create fulfilled contract', () => {
    it('preserves fulfilled independently of a verified Lark completion', async () => {
        const item = {
            id: 'local-item', summary: '整理记录', chat_id: 'oc_test', assignee_open_id: 'ou_owner',
            due_date: '2026-10-22', create_after: '2026-10-21T13:00:00+08:00', local_status: 'FULFILLED',
            status: 'fulfilled', checked_at: '2026-10-21T12:30:00+08:00', run_kind: 'daily',
            original_assignee_open_id: 'ou_owner', assignees_verified: true, original_due_date: '2026-10-22', deadline_verified: true,
            assignee_names: { ou_owner: '真实负责人' },
        };
        const api = { request: vi.fn().mockResolvedValue({ items: [item], has_more: false, unverified_count: 0, checked_at: item.checked_at }) };
        const tool = new AbeeTodosTool(api as never);
        const result = await tool.handle({ view: 'mine' });
        expect(result.isError).toBeUndefined();
        expect(String(result.content[0]?.text)).toContain('fulfilled');
        expect(String(result.content[0]?.text)).toContain('真实负责人');
        expect(tool.description).toContain('未创建 Lark 任务');
        expect(tool.description).toContain('原消息时间');
    });
});


describe('current-turn field semantics', () => {
    it('returns time meanings on every successful page without changing verified facts', async () => {
        const item = {
            id: 'current-item', summary: '核对附件', chat_id: 'oc_test', assignee_open_id: 'ou_owner',
            due_date: '2026-10-26', due_at: '2026-10-26T11:30:00+08:00',
            create_after: '2026-10-26T06:41:00+08:00', local_status: 'CREATED',
            status: 'done', completed_at: '2026-10-26T07:51:20+08:00', checked_at: '2026-10-26T08:30:00+08:00', run_kind: 'debug',
            original_assignee_open_id: 'ou_owner', assignees_verified: true,
            assignee_names: { ou_owner: '真实负责人' }, original_due_date: '2026-10-26', deadline_verified: true,
            source_url: 'https://applink.larksuite.com/client/chat/open?openChatId=oc_test&position=42',
        };
        const pages = [
            { items: [item], has_more: true, next_cursor: 'next', unverified_count: 0, checked_at: item.checked_at },
            { items: [], has_more: false, unverified_count: 1, checked_at: item.checked_at },
        ];
        const api = { request: vi.fn() };
        const tool = new AbeeTodosTool(api as never);
        for (const page of pages) {
            api.request.mockResolvedValueOnce(page);
            const result = await tool.handle({});
            const envelope = result.structuredContent as { result: typeof page & { field_semantics: Record<string, string> } };
            expect(result.isError).toBeUndefined();
            expect(envelope.result.items).toEqual(page.items);
            expect(envelope.result.has_more).toBe(page.has_more);
            expect(envelope.result.unverified_count).toBe(page.unverified_count);
            expect(envelope.result.field_semantics.create_after).toContain('排队');
            expect(envelope.result.field_semantics.create_after).toContain('不是来源消息的发送或编辑时间');
            expect(envelope.result.field_semantics.checked_at).toContain('本次核实');
            expect(envelope.result.field_semantics.source_url).toContain('可点击');
            expect(envelope.result.field_semantics.evidence).toContain('当前回包');
            expect(envelope.result.field_semantics.completed_at).toContain('实际完成');
            expect(envelope.result.field_semantics.time_display).toContain('00–23');
            expect(JSON.parse(result.content[0].text)).toEqual(result.structuredContent);
            // SDK clients validate structuredContent against the published outputSchema.
            // Preserve every emitted field through that contract, including semantics.
            expect(mcpOutputSchemaForTool(tool.name).parse(result.structuredContent)).toEqual(result.structuredContent);
        }
    });
});

it('forwards actual-task creation lower bound and preserves the independent creation fact', async () => {
    const item = { id: 'one', summary: '检查记录', chat_id: 'oc_here', assignee_open_id: '', due_date: '', create_after: '2026-11-02T18:00:00+08:00', local_status: 'CREATED', status: 'todo', checked_at: '2026-11-02T19:30:00+08:00', run_kind: 'daily', original_assignee_open_id: 'ou_me', original_due_date: '', assignees_verified: false, deadline_verified: true, task_created_at: '2026-11-02T19:13:00+08:00' };
    const api = { request: vi.fn().mockResolvedValue({ items: [item], has_more: false, unverified_count: 0, checked_at: item.checked_at }) };
    const result = await new AbeeTodosTool(api as never).handle({ view: 'current_group', task_created_since: '2026-11-02T15:00:00+08:00' });
    expect(result.isError).toBeUndefined();
    expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/abee-todos?view=current_group&limit=10&task_created_since=2026-11-02T15%3A00%3A00%2B08%3A00');
    expect((result.structuredContent as { result: { items: unknown[] } }).result.items).toEqual([item]);
    expect(mcpOutputSchemaForTool('codrive.abee.todos').parse(result.structuredContent)).toEqual(result.structuredContent);
});
