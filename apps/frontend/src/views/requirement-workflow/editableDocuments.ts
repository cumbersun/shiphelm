import { request } from '@/utils/request';
import { fileChecksum, saveBrowserDocument } from './browserDocumentStore';
import { readManualDocumentFile } from './manualDocuments';
import { isEditableLocalDocument } from './localDocuments';
import type { DocumentMaterial, StepDetail } from './runtimeApi';

export function isEditableManualDocument(material: DocumentMaterial) {
    return !material.url && (material.browserFile || material.manualArtifact?.kind === 'FILE') &&
        /\.(md|markdown|txt|json|csv)$/i.test(material.browserFile?.name || material.manualArtifact?.fileName || '');
}
export function isEditableWorkflowDocument(material: DocumentMaterial) {
    return isEditableLocalDocument(material) || Boolean(isEditableManualDocument(material));
}
export async function readEditableManualDocument(material: DocumentMaterial) {
    const file = await readManualDocumentFile(material);
    if (file.size > 2 * 1024 * 1024) throw new Error('文档超过编辑大小限制（2 MB）');
    return { content: await file.text(), sha256: await fileChecksum(file) };
}
export async function saveEditedManualDocument(url: string, material: DocumentMaterial, content: string, expectedHash: string): Promise<DocumentMaterial> {
    if (!isEditableManualDocument(material)) throw new Error('此文件不支持编辑');
    const original = await readManualDocumentFile(material);
    if (await fileChecksum(original) !== expectedHash) throw new Error('原文档已变化，请重新打开后编辑');
    const file = new File([content], original.name, { type: original.type });
    if (file.size > 2 * 1024 * 1024) throw new Error('文档超过编辑大小限制（2 MB）');
    const current = (await request.get<StepDetail>(url)).data;
    const output = current.outputs.find(o => o.id === material.outputRecordId);
    const source = output?.materials?.find(m => m.materialId === material.materialId && m.contentVersion === material.contentVersion && !m.supersededBy);
    if (!source) throw new Error('文档已变化，请重新打开后编辑');
    const localFile = await saveBrowserDocument(file);
    const { data } = await request.post<{ output: { materials: DocumentMaterial[] } }>(url + '/documents/add', {
        outputId: material.outputId, localFile,
        replace: { outputRecordId: material.outputRecordId, materialId: material.materialId, contentVersion: material.contentVersion },
        expectedInputRevision: current.step.inputRevision, expectedMaterialVersion: output?.materialVersion,
    });
    const saved = data.output.materials.find(m => m.browserFile?.id === localFile.id);
    if (!saved) throw new Error('保存结果无法确认，请刷新后核对');
    return saved;
}
