import { afterEach, expect, test, vi } from 'vitest';
import { pickWorkflowFile } from './gatewayDocuments';
import { checkWorkflowDocuments, overwriteWorkflowDocument, readWorkflowLocalDocument, revealWorkflowDocument } from './localDocuments';
import { get, localGet } from '../local-conversation/api';
import type { DocumentMaterial, GatewayDocument } from './runtimeApi';
vi.mock('../local-conversation/api', async original => ({ ...await original<typeof import('../local-conversation/api')>(), get: vi.fn(), localGet: vi.fn() }));
const file: GatewayDocument = { id: 'id', name: 'plan.md', path: '/Users/test/docs/plan.md', workspaceRef: 'file_ref', gatewayId: 'gateway', size: 10, sha256: 'original' };
const material: DocumentMaterial = { materialId: 'm', outputRecordId: 'o', outputId: 'doc', contentVersion: 'v1', sourceType: 'GATEWAY_FILE', gatewayFile: file, sourceRunId: '', type: 'MARKDOWN', title: 'plan.md', selected: true };
afterEach(() => vi.resetAllMocks());
test('picker retains Gateway identity and original path; cancellation does not create a file', async () => {
    vi.mocked(get).mockResolvedValue({ gateway_id: 'gateway', online: true });
    vi.mocked(localGet).mockResolvedValueOnce({ cancelled: false, file });
    expect(await pickWorkflowFile()).toEqual(file);
    expect(localGet).toHaveBeenCalledWith('/files/pick', {}, 300000);
    vi.mocked(localGet).mockResolvedValueOnce({ cancelled: true });
    expect(await pickWorkflowFile()).toBeUndefined();
});
test('selected original is read, overwritten with a checksum guard, and revealed using its file grant', async () => {
    vi.mocked(get).mockResolvedValue({ gateway_id: 'gateway', online: true });
    vi.mocked(localGet).mockImplementation(async path => path.startsWith('/files/content') ? { content: '# original', sha256: 'original' } : path === '/files/write' ? { sha256: 'edited' } : { type: 'file' });
    expect(await readWorkflowLocalDocument(material)).toMatchObject({ content: '# original', path: 'plan.md' });
    expect(await overwriteWorkflowDocument(material, '# edited', 'original')).toEqual({ sha256: 'edited' });
    expect(localGet).toHaveBeenCalledWith('/files/write', { workspace_ref: 'file_ref', path: 'plan.md', content: '# edited', expected_sha256: 'original' });
    await revealWorkflowDocument(material);
    expect(localGet).toHaveBeenCalledWith('/files/action', { workspace_ref: 'file_ref', path: 'plan.md', action: 'reveal' });
});
test('different Gateway cannot read or write the selected original', async () => {
    vi.mocked(get).mockResolvedValue({ gateway_id: 'other', online: true });
    await expect(overwriteWorkflowDocument(material, 'draft', 'original')).rejects.toThrow('来源不一致');
    expect(localGet).not.toHaveBeenCalled();
});

test('binary document context checks the original file without decoding it as text', async () => {
    vi.mocked(get).mockResolvedValue({ gateway_id: 'gateway', online: true });
    vi.mocked(localGet).mockResolvedValue({ type: 'file' });
    await checkWorkflowDocuments([{ ...material, gatewayFile: { ...file, name: 'plan.pdf', path: '/docs/plan.pdf' } }]);
    expect(localGet).toHaveBeenCalledOnce();
    expect(localGet).toHaveBeenCalledWith('/files/stat?workspace_ref=file_ref&path=plan.pdf');
});
