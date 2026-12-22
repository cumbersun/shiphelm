import type { DocumentMaterial } from '../requirement-workflow/runtimeApi';
import { workflowDocumentType } from './DocumentTypeIcon';
import type { RequestContextChoice } from './RequestContextPicker';

// File location is not provenance: generated LOCAL_FILE outputs stay pinned.
export function automaticWorkflowDocuments(documents: DocumentMaterial[] = []): DocumentMaterial[] {
    return documents.filter(document => !document.browserFile && !document.manualArtifact && !['BROWSER_FILE', 'REQUIREMENT_ARTIFACT'].includes(document.sourceType) && !document.supersededBy);
}

// Only generated upstream outputs are pinned; manual choices belong to draft memory.
export function withWorkflowMaterials(choice: RequestContextChoice, documents: DocumentMaterial[] = []): RequestContextChoice {
    const manual = withoutWorkflowMaterials(choice);
    if (!documents.length) return manual;
    const inherited = automaticWorkflowDocuments(documents).map(document => ({
        ...workflowDocumentType(document), id: document.materialId, name: document.title,
        version: document.contentVersion, source: '前序节点生成产物 · 自动引用', workflowInherited: true,
    }));
    return { ...choice, materials: [...new Map([...(manual.materials || []), ...inherited].map(item => [item.id, item])).values()] };
}

export function withoutWorkflowMaterials(choice: RequestContextChoice): RequestContextChoice {
    return { ...choice, materials: choice.materials?.filter(item => !item.workflowInherited) };
}
