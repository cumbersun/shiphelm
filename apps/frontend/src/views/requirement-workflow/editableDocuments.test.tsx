import { afterEach, expect, test, vi } from 'vitest';
import { request } from '@/utils/request';
import { readManualDocumentFile } from './manualDocuments';
import { fileChecksum, saveBrowserDocument } from './browserDocumentStore';
import { isEditableWorkflowDocument, saveEditedManualDocument } from './editableDocuments';
import type { DocumentMaterial } from './runtimeApi';
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn() } }));
vi.mock('./manualDocuments', () => ({ readManualDocumentFile: vi.fn() }));
vi.mock('./browserDocumentStore', () => ({ fileChecksum: vi.fn(), saveBrowserDocument: vi.fn() }));
const material: DocumentMaterial = { sourceType: 'BROWSER_FILE', sourceRunId: '', outputId: 'prd', outputRecordId: 'o', materialId: 'm', contentVersion: 'hash', title: '方案.md', type: 'FILE', selected: true, browserFile: { id: 'file', name: '方案.md', size: 3, sha256: 'hash' } };
afterEach(() => vi.resetAllMocks());
test.each(['md', 'txt', 'json', 'csv'])('manual %s files support editing', extension => {
    expect(isEditableWorkflowDocument({ ...material, browserFile: { ...material.browserFile!, name: 'file.' + extension } })).toBe(true);
});
test.each(['html', 'HTM', 'pdf', 'docx', 'png'])('manual %s files remain read-only', extension => {
    expect(isEditableWorkflowDocument({ ...material, browserFile: { ...material.browserFile!, name: 'file.' + extension } })).toBe(false);
});
test.each(['html', 'HTM'])('generated local %s files open read-only', extension => {
    const relativePath = 'reports/report.' + extension;
    expect(isEditableWorkflowDocument({
        ...material, sourceType: 'LOCAL_FILE', browserFile: undefined,
        localFileRef: { relativePath, evidence: { kind: 'reply_link' } },
    })).toBe(false);
});
test('saving registers immutable replacement bytes with the original reference and concurrency guards', async () => {
    vi.mocked(readManualDocumentFile).mockResolvedValue(new File(['old'], '方案.md'));
    vi.mocked(fileChecksum).mockResolvedValue('hash');
    const descriptor = { id: 'new-file', name: '方案.md', size: 5, sha256: 'new-hash' };
    vi.mocked(saveBrowserDocument).mockResolvedValue(descriptor);
    vi.mocked(request.get).mockResolvedValue({ data: { step: { inputRevision: 2 }, outputs: [{ id: 'o', materialVersion: 7, materials: [material] }] } });
    const saved = { ...material, contentVersion: 'new-hash', browserFile: descriptor };
    vi.mocked(request.post).mockResolvedValue({ data: { output: { materials: [saved] } } });
    expect(await saveEditedManualDocument('/step', material, '# new', 'hash')).toEqual(saved);
    expect(request.post).toHaveBeenCalledWith('/step/documents/add', { outputId: 'prd', localFile: descriptor, replace: { outputRecordId: 'o', materialId: 'm', contentVersion: 'hash' }, expectedInputRevision: 2, expectedMaterialVersion: 7 });
    expect(saveBrowserDocument).toHaveBeenCalledWith(expect.objectContaining({ name: '方案.md', size: 5 }));
});
test('changed source never replaces the registered file', async () => {
    vi.mocked(readManualDocumentFile).mockResolvedValue(new File(['changed'], '方案.md'));
    vi.mocked(fileChecksum).mockResolvedValue('changed');
    await expect(saveEditedManualDocument('/step', material, 'draft', 'hash')).rejects.toThrow('原文档已变化');
    expect(request.post).not.toHaveBeenCalled();
    expect(saveBrowserDocument).not.toHaveBeenCalled();
});
