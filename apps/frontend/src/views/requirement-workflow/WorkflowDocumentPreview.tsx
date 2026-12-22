import { researchFileName } from './researchFileName';
import { WorkflowDocumentEditor } from './WorkflowDocumentEditor';
import { isEditableWorkflowDocument } from './editableDocuments';
import { workflowDocumentType } from '../local-conversation/DocumentTypeIcon';
import { readManualDocumentFile } from './manualDocuments';
import { ContextResourceChip } from '../local-conversation/ContextResourceChip';
import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArtifactPreviewModal } from '@/components/ArtifactPreviewModal';
import { ArtifactPreviewBody } from '@/components/ArtifactPreviewBody';
import { getArtifactPreviewKind } from '@/utils/artifactMarkdown';
import { WorkflowResultLoading } from './WorkflowLoading';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { request } from '@/utils/request';
import { readWorkflowFile, readWorkflowLocalDocument } from './localDocuments';
import type { DocumentMaterial } from './runtimeApi';
import { MaterialCard } from './WorkflowMaterialCard';
import { MaterialMenuBoundary } from './MaterialMenuBoundary';

export function isZipWorkflowDocument(material: DocumentMaterial) {
    const name = material.externalResearch?.relativePath || material.gatewayFile?.name || material.browserFile?.name || material.manualArtifact?.fileName || material.localFileRef?.relativePath || material.title;
    return /\.zip$/i.test(name);
}

export function openWorkflowDocument(material: DocumentMaterial, preview: (material: DocumentMaterial) => void) {
    if (isZipWorkflowDocument(material)) return;
    if (material.url || material.manualArtifact?.kind === 'LINK') {
        window.open(material.url || material.manualArtifact?.url, '_blank', 'noopener,noreferrer');
        return;
    }
    preview(material);
}

function useDocumentPreview(url: string, material: DocumentMaterial) {
    const fileName = material.externalResearch
        ? researchFileName(material.title, material.externalResearch.relativePath)
        : material.gatewayFile?.name || material.browserFile?.name || material.manualArtifact?.fileName || material.localFileRef?.relativePath.split('/').pop() || material.title;
    const extension = fileName.split('.').pop()?.toLowerCase();
    const format = material.type === 'FILE' ? (['json', 'csv'].includes(extension || '') ? 'text' : extension) : material.type.toLowerCase();
    const kind = getArtifactPreviewKind(fileName, { format });
    const media = kind === 'image' || kind === 'video';
    const query = useQuery({
        enabled: !material.url && kind !== 'unsupported' && material.manualArtifact?.kind !== 'LINK',
        queryKey: ['workflow-document', url, material.materialId, material.contentVersion],
        queryFn: async () => material.manualArtifact || material.browserFile ? (media ? await readManualDocumentFile(material) : await (await readManualDocumentFile(material)).text()) : (material.sourceType === 'LOCAL_FILE' || !!material.gatewayFile || !!material.externalResearch)
            ? media ? (await readWorkflowFile(material)).blob : (await readWorkflowLocalDocument(material)).content
            : (await request.get<{ content: string }>(`${url}/documents/content`, { params: { outputRecordId: material.outputRecordId, materialId: material.materialId, contentVersion: material.contentVersion } })).data.content,
        retry: false,
    });
    const [blobUrl, setBlobUrl] = useState<{ blob: Blob; href: string }>();
    useEffect(() => {
        if (!(query.data instanceof Blob)) return;
        const href = URL.createObjectURL(query.data);
        setBlobUrl({ blob: query.data, href });
        return () => URL.revokeObjectURL(href);
    }, [query.data]);
    const body = typeof query.data === 'string' ? query.data : blobUrl?.blob === query.data ? blobUrl?.href || '' : '';
    return { fileName, format, body, loading: query.isLoading || (query.data instanceof Blob && !body), error: query.isError && query.data === undefined ? (query.error instanceof Error ? query.error.message : '文档暂时读取失败，请重试') : undefined, retry: () => { void query.refetch(); } };
}

export function DocumentPreview({ url, material }: { url: string; material: DocumentMaterial }) {
    const preview = useDocumentPreview(url, material);
    if (material.url) return <a href={material.url} target="_blank" rel="noopener noreferrer">打开原始链接（未读取正文）</a>;
    if (material.manualArtifact?.kind === 'LINK') return <a href={material.manualArtifact.url} target="_blank" rel="noopener noreferrer">打开 Lark 原文（未读取正文）</a>;
    if (preview.loading) return <WorkflowResultLoading kind="preview" />;
    if (preview.error) return <div role="alert">{preview.error}<button onClick={preview.retry}>重试</button></div>;
    return <ArtifactPreviewBody fileName={preview.fileName} body={preview.body} format={preview.format} scrollClassName="min-h-0" plainPreClassName="whitespace-pre-wrap break-words text-[13px] leading-relaxed" />;
}

/** The same modal, rendering, fullscreen and download controls as requirement documents. */
type WorkflowPreviewProps = { url: string; material: DocumentMaterial; onClose: () => void; portalTarget?: HTMLElement; canEdit?: boolean; startInEditMode?: boolean; projectId?: string | null; onSaved?: (material?: DocumentMaterial) => void };
export function WorkflowDocumentPreviewModal(props: WorkflowPreviewProps) {
    if (props.canEdit && isEditableWorkflowDocument(props.material)) return <WorkflowDocumentEditor {...props} startInEditMode={props.startInEditMode ?? false} />;
    return <ReadOnlyWorkflowDocumentPreviewModal {...props} />;
}
function ReadOnlyWorkflowDocumentPreviewModal({ url, material, onClose, portalTarget }: WorkflowPreviewProps) {
    const preview = useDocumentPreview(url, material);
    return <ArtifactPreviewModal open fileName={preview.fileName} body={material.manualArtifact?.kind === 'LINK' ? `在线文档引用（未读取正文）：\n\n[打开 Lark 原文](${material.manualArtifact.url})` : preview.body} format={material.manualArtifact?.kind === 'LINK' ? 'markdown' : preview.format}
        loading={material.manualArtifact?.kind === 'LINK' ? false : preview.loading} loadingContent={<WorkflowResultLoading kind="preview" />}
        error={preview.error} onRetry={preview.retry} onClose={onClose}
        zIndex={APP_OVERLAY_Z_INDEX.contentPreview} portalTarget={portalTarget}
        onDownload={(material.sourceType === 'LOCAL_FILE' || !!material.gatewayFile || !!material.externalResearch) || material.manualArtifact?.kind === 'FILE' || material.browserFile ? async () => {
            const blob = material.manualArtifact || material.browserFile ? await readManualDocumentFile(material) : (await readWorkflowFile(material)).blob;
            const href = URL.createObjectURL(blob);
            const link = document.createElement('a');
            link.href = href; link.download = preview.fileName; link.click();
            setTimeout(() => URL.revokeObjectURL(href), 1000);
        } : undefined}
    />;
}

export function UpstreamDocuments({ materials = [], url, compact = false }: { materials?: DocumentMaterial[]; url: string; compact?: boolean }) {
    const [preview, setPreview] = useState<DocumentMaterial>();
    if (!materials.length) return null;
    return <>
        <section aria-label="已引用文档" className={compact ? 'cli-context-chips' : 'wf-upstream-documents'}>
            {!compact && <h3>已引用文档</h3>}
            {compact ? materials.map((m) => <ContextResourceChip document={workflowDocumentType(m)} kind="document" key={m.materialId} name={m.title} label={`预览引用文档 ${m.title}`} onPreview={() => openWorkflowDocument(m, setPreview)} />) :
                <MaterialMenuBoundary>{materials.map((m) => <MaterialCard key={m.materialId} document={workflowDocumentType(m)} material={{ id: m.materialId, name: m.title, version: 1, format: m.type === 'HTML' ? 'html' : m.type === 'MARKDOWN' ? 'markdown' : 'file', body: '', group: 'reference', category: '', origin: 'generated', read: 'ready' }} statusLabel="上一步已采纳" onPreview={() => openWorkflowDocument(m, setPreview)} />)}</MaterialMenuBoundary>}
        </section>
        {preview && <WorkflowDocumentPreviewModal url={url} material={preview} onClose={() => setPreview(undefined)} />}
    </>;
}
