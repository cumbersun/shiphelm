import { readBrowserDocument } from './browserDocumentStore';
import { fetchRequirementArtifactContent } from '@/api/requirementApi';
import type { DocumentMaterial } from './runtimeApi';

export async function readManualDocumentFile(material: DocumentMaterial): Promise<File> {
    if (material.browserFile) return readBrowserDocument(material.browserFile);
    const source = material.manualArtifact;
    if (!source || source.kind !== 'FILE') throw new Error('在线链接请打开原文');
    const result = await fetchRequirementArtifactContent(source.requirementId, source.id);
    const body = result.encoding === 'base64' ? Uint8Array.from(atob(result.content), ch => ch.charCodeAt(0)) : result.content;
    return new File([body], result.fileName || source.fileName, { type: result.mimeType || 'application/octet-stream' });
}
