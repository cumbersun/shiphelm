import { expect, test, vi } from 'vitest';
import { fetchRequirementArtifactContent } from '@/api/requirementApi';
import { readManualDocumentFile } from './manualDocuments';
import type { DocumentMaterial } from './runtimeApi';
vi.mock('@/api/requirementApi', () => ({ fetchRequirementArtifactContent: vi.fn() }));
test('downloads the original binary bytes from the existing same-origin artifact API', async () => {
    vi.mocked(fetchRequirementArtifactContent).mockResolvedValue({ content: 'AP+A', encoding: 'base64', fileName: 'original.pdf', mimeType: 'application/pdf' });
    const material: DocumentMaterial = { outputRecordId: 'o', materialId: 'm', contentVersion: 'v', sourceType: 'REQUIREMENT_ARTIFACT', sourceRunId: '', outputId: 'doc', type: 'FILE', title: '方案', selected: true, manualArtifact: { id: 'a', requirementId: 'r', kind: 'FILE', fileName: 'original.pdf', title: '方案', version: 'v' } };
    const file = await readManualDocumentFile(material);
    const bytes = await new Promise<ArrayBuffer>(resolve => { const reader = new FileReader(); reader.onload = () => resolve(reader.result as ArrayBuffer); reader.readAsArrayBuffer(file); });
    expect([...new Uint8Array(bytes)]).toEqual([0, 255, 128]);
    expect(file.name).toBe('original.pdf');
    expect(fetchRequirementArtifactContent).toHaveBeenCalledWith('r', 'a');
});
