import { describe, expect, it, vi } from 'vitest';
import { SaveArtifactTool } from './artifact-save.tool';
const owner = '11111111-1111-4111-8111-111111111111';
const id = '22222222-2222-4222-8222-222222222222';
describe('artifact save', () => {
    it('binds text edits to the exact read version and typed owner', async () => {
        const request = vi.fn().mockImplementation((_method: string, path: string) => Promise.resolve(path.includes('/artifacts/') ? { artifact_id: id, version: 'v1', artifact_kind: 'FILE', artifact_type: 'FINAL', created_at: '2026-11-07T00:00:00Z' } : { id: owner, title: '归属任务' }));
        const execute = vi.fn().mockResolvedValue({});
        await new SaveArtifactTool({ execute } as never, { request } as never).handle({ target: { type: 'mission', id: owner }, id, artifact_info: '# 修订' });
        expect(execute).toHaveBeenCalledWith(expect.objectContaining({ method: 'PATCH', path: `/api/agent/missions/${owner}/artifacts/${id}`, arguments: { target: { type: 'mission', id: owner }, artifact_id: id, expected_version: 'v1', patch: { artifact_info: '# 修订' } } }));
    });
    it('refuses conflicting link/content or missing target before confirmation', async () => {
        const execute = vi.fn(); const request = vi.fn();
        await new SaveArtifactTool({ execute } as never, { request } as never).handle({ target: { type: 'bug', id: owner }, source_url: 'https://example.test', artifact_info: 'body' });
        expect(execute).not.toHaveBeenCalled();
    });
    it.each([{id,artifact_type:'FINAL',artifact_info:'body'},{format:'markdown'},{title:'only title'},{target:{type:'bug',id:owner},artifact_info:'body'}])('rejects unsupported document operations before confirmation %j',async value=>{
        const execute=vi.fn(),request=vi.fn();await new SaveArtifactTool({execute} as never,{request} as never).handle({target:{type:'mission',id:owner},...value});
        expect(request).not.toHaveBeenCalled();expect(execute).not.toHaveBeenCalled();
    });

});

describe('移除已有文档', () => {
    const plan = { owner_id: owner, owner_number: 'REQ-123', owner_title: '专用需求', child_id: id, child_title: '同名文档', version: 'a'.repeat(64) };
    const args = { operation: 'delete', target: { type: 'requirement', id: 'REQ-123' }, child_kind: 'document', id };
    it('uses the canonical parent and child in the signed snapshot and the confirmation card', async () => {
        const request = vi.fn().mockResolvedValue(plan), execute = vi.fn().mockResolvedValue({});
        await new SaveArtifactTool({execute} as never, {request} as never).handle(args);
        expect(request).toHaveBeenCalledWith('GET', `/api/agent/requirements/REQ-123/documents/${id}/remove-preview`);
        expect(execute.mock.calls[0][0]).toMatchObject({ tool: 'codrive.artifact.delete', path: `/api/agent/requirements/${owner}/documents/${id}/remove`,
            arguments: { target: {type:'requirement', id:owner}, id, expected_version:plan.version, child_kind:'document' } });
        const card = JSON.stringify(execute.mock.calls[0][0].confirmSummary);
        for (const text of ['REQ-123', '专用需求', '同名文档', id]) expect(card).toContain(text);
    });
    it.each([
        [{}, {...plan,owner_number:'REQ-999'}], [{}, {...plan,child_id:owner}],
        [{expected_version:'b'.repeat(64)},plan], [{title:'改名'},plan], [{target:{type:'mission',id:owner}},plan],
    ])('rejects misbound or stale removals', async (change, response) => {
        const execute = vi.fn(), request = vi.fn().mockResolvedValue(response);
        await new SaveArtifactTool({execute} as never, {request} as never).handle({...args,...change});
        expect(execute).not.toHaveBeenCalled();
    });
});
