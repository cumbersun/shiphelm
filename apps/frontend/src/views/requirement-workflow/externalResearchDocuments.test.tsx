// External research preview verifies local references without AI conversations. @owner Codrive
import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { Blob as NodeBlob } from 'node:buffer';
import { webcrypto } from 'node:crypto';
import { get, localGet, localDocument } from '../local-conversation/api';
import { revealWorkflowDocument, readWorkflowFile, readWorkflowLocalDocument, overwriteWorkflowDocument } from './localDocuments';
import type { DocumentMaterial } from './runtimeApi';
vi.mock('../local-conversation/api', () => ({ get: vi.fn(), localGet: vi.fn(), localDocument: vi.fn() }));
const material: DocumentMaterial = { outputRecordId: 'o', materialId: 'm', contentVersion: 'v', sourceType: 'EXTERNAL_RESEARCH', sourceRunId: '', outputId: 'report', type: 'FILE', title: '报告', selected: true, externalResearch: { outputId: 'report', sourceMaterialId: 'r', title: '报告', mime: 'text/html', size: 5, sha256: '2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824', gatewayId: 'gateway', workspaceRef: 'wsref_603f3dc5-7f83-456f-9a2a-9b905789bbed', relativePath: 'reports/one.html' } };
beforeEach(() => {
    vi.resetAllMocks(); vi.stubGlobal('Blob', NodeBlob); vi.stubGlobal('crypto', webcrypto);
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'gateway' });
    vi.mocked(localGet).mockImplementation(async url => url.startsWith('/workspaces/resolve') ? { workspace_ref: material.externalResearch!.workspaceRef, path: '/research' } : { type: 'file', size: 5 });
    vi.mocked(localDocument).mockResolvedValue(new Blob(['hello']));
});
afterEach(() => vi.unstubAllGlobals());
test('reads the authorized file and verifies its registered hash', async () => {
    expect(await readWorkflowLocalDocument(material)).toMatchObject({ content: 'hello', root: '/research' });
    expect(localGet).toHaveBeenCalledWith('/workspaces/resolve?workspace_ref=wsref_603f3dc5-7f83-456f-9a2a-9b905789bbed');
    expect(localDocument).toHaveBeenCalledWith(material.externalResearch!.workspaceRef, 'reports/one.html');
    expect((await readWorkflowFile(material)).blob.type).toBe('text/html');
});
test('same-size altered bytes are rejected', async () => {
    vi.mocked(localDocument).mockResolvedValue(new Blob(['world']));
    await expect(readWorkflowFile(material)).rejects.toThrow('内容已变化');
});
test('wrong Gateway is blocked before local access', async () => {
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'other' });
    await expect(readWorkflowFile(material)).rejects.toThrow('原 Gateway');
    expect(localGet).not.toHaveBeenCalled(); expect(localDocument).not.toHaveBeenCalled();
});
test('registered versions cannot be overwritten in Codrive', async () => {
    await expect(overwriteWorkflowDocument(material, 'edited', 'hash')).rejects.toThrow('Cosignal');
    expect(localGet).not.toHaveBeenCalled();
});

test('Finder reveals returned files including ZIP without downloading bytes', async () => {
    for (const relativePath of ['reports/one.html', 'images/one.jpg', 'reports/all.ZIP']) {
        await revealWorkflowDocument({ ...material, externalResearch: { ...material.externalResearch!, relativePath } });
        expect(localGet).toHaveBeenCalledWith('/files/action', { workspace_ref: material.externalResearch!.workspaceRef, path: relativePath, action: 'reveal' });
    }
    expect(localDocument).not.toHaveBeenCalled();
});
test('Finder respects offline, device and directory authorization failures', async () => {
    vi.mocked(get).mockResolvedValueOnce({ online: false });
    await expect(revealWorkflowDocument(material)).rejects.toThrow('离线');
    vi.mocked(get).mockResolvedValueOnce({ online: true, gateway_id: 'other' });
    await expect(revealWorkflowDocument(material)).rejects.toThrow('原 Gateway');
    expect(localGet).not.toHaveBeenCalled();
    vi.mocked(localGet).mockResolvedValueOnce({ workspace_ref: 'wrong' });
    await expect(revealWorkflowDocument(material)).rejects.toThrow('未授权');
    expect(vi.mocked(localGet).mock.calls.some(([path]) => path === '/files/action')).toBe(false);
});
