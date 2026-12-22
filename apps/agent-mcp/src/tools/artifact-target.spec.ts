import { describe, expect, it, vi } from 'vitest';
import { ArtifactUploadPrepareTool } from './artifact-upload-prepare.tool';
import { ArtifactUploadCompleteTool } from './artifact-upload-complete.tool';
const id = '11111111-1111-4111-8111-111111111111';
const owner = '22222222-2222-4222-8222-222222222222';
describe('typed document upload', () => {
    it('prepares a mission document with a bound completion target', async () => {
        const request = vi.fn().mockResolvedValue({ upload_id: id, expires_at: '2026-11-07T00:00:00Z', target: { type: 'mission', id }, upload_request: { method: 'PUT', url: 'https://storage.test/put', headers: {} } });
        const result = await new ArtifactUploadPrepareTool({ request } as never).handle({ target: { type: 'mission', id }, file_name: 'report.md', size_bytes: 4 });
        expect(request).toHaveBeenCalledWith('POST', `/api/agent/missions/${id}/artifact-uploads:prepare`, { file_name: 'report.md', size_bytes: 4 });
        expect(JSON.stringify(result)).toContain('mission');
    });
    it('advertises both Bug destinations and the raw PUT procedure', () => {
        const prepare = new ArtifactUploadPrepareTool({ request: vi.fn() } as never);
        expect(prepare.description).toContain('Bug Documents');
        expect(prepare.description).toContain('destination=bug_attachment');
        expect(prepare.description).toContain('上传附件');
        expect(prepare.description).toContain('--upload-file');
        expect(prepare.description).toMatch(/Do not forward.*Authorization/);
        expect(prepare.description).toContain('SignatureDoesNotMatch');
    });
    it('binds owner into confirmation and the matching completion route', async () => {
        const execute = vi.fn().mockResolvedValue({});
        await new ArtifactUploadCompleteTool({ execute } as never).handle({ upload_id: id, target: { type: 'bug', id: owner } });
        expect(execute).toHaveBeenCalledWith(expect.objectContaining({ path: `/api/agent/bugs/${owner}/artifact-uploads/${id}:complete`, arguments: { upload_id: id, target: { type: 'bug', id: owner } },
            confirmSummary: {action:'登记已上传文件', fields:[{label:'Bug',value:owner},{label:'上传记录',value:id}]} }));
    });
    it('rejects conflicting legacy and typed targets before signing', async () => {
        const request = vi.fn();
        await new ArtifactUploadPrepareTool({ request } as never).handle({ work_item_id: id, target: { type: 'mission', id }, file_name: 'x.md', size_bytes: 1 });
        expect(request).not.toHaveBeenCalled();
    });
});

import { ArtifactGetTool } from './artifact-get.tool';
it('reads a native Bug document without pretending it is ART', async () => {
    const api={request:vi.fn().mockResolvedValue({document_id:id,document_kind:'bug_document',target:{type:'bug',id:owner},title:'doc',size_bytes:5,content:{encoding:'utf-8',text:'body'}})};
    const result=await new ArtifactGetTool(api as never).handle({artifact_id:id,target:{type:'bug',id:owner},content_mode:'inline'});
    expect(api.request).toHaveBeenCalledWith('GET',`/api/agent/bugs/${owner}/documents/${id}?content_mode=inline`);
    expect(JSON.parse(result.content[0].text).result.document_kind).toBe('bug_document');
});
