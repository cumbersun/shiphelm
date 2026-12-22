import { IconLink } from '@/ui/icons';
import { FileTypeIcon } from './FileTypeIcon';
import type { DocumentMaterial } from '../requirement-workflow/runtimeApi';

export type DocumentType = { kind?: string; linkLabel?: string; fileName?: string; format?: string; name?: string };

export function workflowDocumentType(material: DocumentMaterial): DocumentType {
    return {
        kind: material.url ? 'LINK' : material.manualArtifact?.kind,
        linkLabel: material.url ? '链接' : undefined,
        fileName: material.externalResearch?.relativePath || material.browserFile?.name || material.manualArtifact?.fileName || material.localFileRef?.relativePath || material.filePath,
        name: material.title,
        format: material.type,
    };
}

export function DocumentTypeIcon({ kind, fileName, name = '', format }: DocumentType) {
    if (kind?.toUpperCase() === 'LINK') return <IconLink size={18} stroke={1.5} aria-hidden data-document-icon="link" />;
    const extension = { MARKDOWN: 'md', TEXT: 'txt', HTML: 'html' }[format?.toUpperCase() || ''] || format?.toLowerCase();
    const path = fileName || (/\.[a-z0-9]+$/i.test(name) ? name : extension ? `${name}.${extension}` : name);
    return <FileTypeIcon path={path} />;
}
