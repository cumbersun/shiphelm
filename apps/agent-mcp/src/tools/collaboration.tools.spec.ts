import { it, expect, vi } from 'vitest';
import { TopicListTool, SaveTopicTool, SaveDiscussionTool, SaveKnowledgeMaterialTool } from './collaboration.tools';
it('routes rooms and topic messages to independently protected reads', async () => { const api = { request: vi.fn().mockResolvedValue({ items: [], has_more: false, next_cursor: '', order: 'immutable_id_asc', content_limit: 2000 }) }; await new TopicListTool(api as never).handle({ kind: 'messages', topic_id: 'top_a', parent_message_id: 'msg_a', limit: 10 }); expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/topic/topics/top_a/messages?parent_message_id=msg_a&limit=10'); });
it('reads an edit version then confirms only named fields', async () => { const api = { request: vi.fn().mockResolvedValue({ entity_kind: 'topics', topicId: 'top_a', roomId: 'rm_a', version: 'current' }) }; const execute = vi.fn().mockResolvedValue({}); await new SaveTopicTool({ execute } as never, api as never).handle({ id: 'top_a', title: '改标题' }); expect(execute).toHaveBeenCalledWith(expect.objectContaining({ method: 'PATCH', path: '/api/agent/topic/topics/top_a', arguments: { kind: 'topic', id: 'top_a', topic_id: 'top_a', expected_version: 'current', fields: { title: '改标题' } } })); });
it('writes a human discussion without provider or orchestration arguments', async () => { const execute = vi.fn().mockResolvedValue({}); await new SaveDiscussionTool({ execute } as never).handle({ topic_id: 'top_a', content: '@产品经理 请读', parent_message_id: 'msg_a' }); expect(execute).toHaveBeenCalledWith(expect.objectContaining({ path: '/api/agent/topic/topics/top_a/discussions', arguments: { kind: 'message', topic_id: 'top_a', fields: { content: '@产品经理 请读', parentMessageId: 'msg_a' } } })); });
it('binds authorized source checksums from preview into the confirmation', async () => { const items = [{ artifact_id: 'ART-12', checksum_sha256: 'a'.repeat(64) }]; const api = { request: vi.fn().mockResolvedValue({ wiki_id: 'wiki_a', items }) }; const execute = vi.fn().mockResolvedValue({}); await new SaveKnowledgeMaterialTool({ execute } as never, api as never).handle({ wiki_id: 'wiki_a', items: [{ artifact_id: 'ART-12' }] }); expect(execute).toHaveBeenCalledWith(expect.objectContaining({ arguments: { wiki_id: 'wiki_a', items } })); });
it('rejects role and file system paths before any write', async () => { const execute = vi.fn(); const api = { request: vi.fn() }; await new SaveDiscussionTool({ execute } as never).handle({ topic_id: 'top_a', content: 'x', role: 'system' }); await new SaveKnowledgeMaterialTool({ execute } as never, api as never).handle({ wiki_id: 'wiki_a', items: [{ path: '/tmp/a' }] }); expect(execute).not.toHaveBeenCalled(); expect(api.request).not.toHaveBeenCalled(); });

it('does not confirm a write when the edit preview identifies another resource', async () => {
    for (const [kind, current] of [
        ['topic', { entity_kind: 'topics', topicId: 'top_other', roomId: 'rm_a', version: 'v' }],
        ['document', { entity_kind: 'documents', docId: 'doc_other', topicId: 'top_a', version: 'v' }],
    ] as const) {
        const execute = vi.fn();
        const api = { request: vi.fn().mockResolvedValue(current) };
        await new SaveTopicTool({ execute } as never, api as never).handle({ kind, id: 'expected_id', title: 'edit' });
        expect(execute).not.toHaveBeenCalled();
    }
});
