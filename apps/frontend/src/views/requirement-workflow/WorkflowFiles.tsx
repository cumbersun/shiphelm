import { researchFileName } from './researchFileName';
import { fileChecksum } from './browserDocumentStore';
import { isEditableWorkflowDocument, isEditableManualDocument } from './editableDocuments';
import { useWorkflowLinkPreview } from './useWorkflowLinkPreview';
import { MaterialDetails } from './MaterialDetails';
import { resolveOutputUsage } from '../workflow/outputUsage';
import { useWorkflowAssignee } from './workflowAccess';
import { classifiesDocuments } from '../workflow/documentClassification';
import { WorkflowJSONOutputs, hasVisibleJSONOutput } from './WorkflowJSONOutputs';
import { Dialog } from '@/ui/Dialog';
import { workflowDocumentType } from '../local-conversation/DocumentTypeIcon';
import { WorkflowManualDocuments } from './WorkflowManualDocuments';
import { readManualDocumentFile } from './manualDocuments';
import { useRef, useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { ListChecks } from 'lucide-react';
import { EmptyState } from '@/ui/EmptyState';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { WorkItem } from '@/types/requirementWorkflow';
import { ArtifactUpload, type UploadSnapshot } from '../local-conversation/ArtifactUpload';
import { MaterialCard } from './WorkflowMaterialCard';
import { MaterialMenuBoundary } from './MaterialMenuBoundary';
import { isZipWorkflowDocument, openWorkflowDocument, WorkflowDocumentPreviewModal } from './WorkflowDocumentPreview';
import { revealWorkflowDocument, readWorkflowFile, readWorkflowLocalDocument } from './localDocuments';
import type { DocumentMaterial, ReviewDocument, StepDetail } from './runtimeApi';

export async function prepareWorkflowUpload(url: string, material: DocumentMaterial): Promise<UploadSnapshot> {
    if (material.manualArtifact || material.browserFile) return { file: await readManualDocumentFile(material), path: material.materialId, sourcePath: material.browserFile?.name || material.manualArtifact?.fileName, publishedArtifactID: material.publishedArtifactId, onPublished: material.gatewayFile || material.manualArtifact || material.browserFile || material.sourceType === 'RUN_INLINE' ? async artifactId => { await request.post(url + '/documents/publication', { outputRecordId: material.outputRecordId, materialId: material.materialId, contentVersion: material.contentVersion, artifactId }); } : undefined };
    const body = (material.sourceType === 'LOCAL_FILE' || !!material.gatewayFile || !!material.externalResearch) ? (await readWorkflowFile(material)).blob : new Blob([(await request.get<{ content: string }>(url + '/documents/content', { params: { outputRecordId: material.outputRecordId, materialId: material.materialId, contentVersion: material.contentVersion } })).data.content]);
    const checksum = material.gatewayFile ? await fileChecksum(body) : undefined;
    const name = material.externalResearch
        ? researchFileName(material.title, material.externalResearch.relativePath)
        : material.localFileRef?.relativePath.split('/').pop() || (material.title.replace(/[\\/:*?"<>|]/g, '_') + (material.type === 'JSON' ? '.json' : material.type === 'HTML' ? '.html' : '.md'));
    return { file: new File([body], name, { type: body.type || 'application/octet-stream' }), path: material.materialId, sourcePath: material.filePath, localArtifactID: material.artifactId, publishedArtifactID: material.publishedArtifactId, onPublished: material.gatewayFile || material.manualArtifact || material.browserFile || material.sourceType === 'RUN_INLINE' ? async artifactId => { await request.post(url + '/documents/publication', { outputRecordId: material.outputRecordId, materialId: material.materialId, contentVersion: material.contentVersion, artifactId, ...(checksum ? { sha256: checksum } : {}) }); } : undefined };
}
export function WorkflowFiles({ workItem, detail, url, refetch, headerTarget, onError }: { onError?: (message: string) => void; headerTarget?: HTMLElement | null; workItem: WorkItem; detail: StepDetail; url: string; refetch: () => Promise<void> }) {
    const userID = useCurrentUserStore(s => s.user?.userId);
    const isAssignee = useWorkflowAssignee(workItem.assigneeUserId, userID);
    const [selectedTab, setTab] = useState('');
    const classified = classifiesDocuments(detail.config);
    const tab = classified ? selectedTab : '';
    const [batch, setBatch] = useState(false);
    const [selected, setSelected] = useState<string[]>([]);
    const [preview, setPreview] = useState<DocumentMaterial>();
    const linkPreview = useWorkflowLinkPreview();
    const openMaterial = (material: DocumentMaterial) => {
        const href = material.url || (material.manualArtifact?.kind === 'LINK' ? material.manualArtifact.url : undefined);
        if (href) linkPreview.open(href);
        else openWorkflowDocument(material, setPreview);
    };
    const pendingLinks = useRef(new Map<string, string>());
    const [changing, setChanging] = useState(false);
    const [error, setLocalError] = useState('');
    const setError = onError || setLocalError;
    const [history, setHistory] = useState<ReviewDocument[]>([]);
    const own: ReviewDocument[] = (detail.config.outputs || []).filter(declaration => declaration.type !== 'JSON').flatMap(declaration => (detail.outputs.find(o => o.outputId === declaration.id)?.materials || []).map(material => ({ ...material, usage: resolveOutputUsage(declaration), excludedFromNext: resolveOutputUsage(declaration) === 'DELIVERABLE' ? false : material.excludedFromNext, version: material.revision || 1, category: declaration.name, sourceStepId: detail.step.id, sourceStepName: detail.config.name, confirmed: detail.step.status === 'CONFIRMED' })));
    const allDocuments = (detail.isFinalStep || detail.config.type === 'human-check' ? detail.reviewDocuments || [] : own).map(material => ({ ...material, usage: resolveOutputUsage(material) }));
    const documents = allDocuments.filter(m => !m.supersededBy);
    const versions = (m: ReviewDocument) => {
        const chain = [m];
        let previous = allDocuments.find(d => d.supersededBy === m.materialId);
        while (previous && !chain.some(d => d.materialId === previous!.materialId)) { chain.push(previous); previous = allDocuments.find(d => d.supersededBy === previous!.materialId); }
        return chain;
    };
    const categories = [...new Set([...(detail.isFinalStep ? [] : detail.config.outputs || []).filter(o => o.type !== 'FORM').map(o => o.name), ...documents.map(d => d.category || '其他文件')])];
    const visibleJSON = (detail.isFinalStep ? [] : detail.config.outputs || []).filter(o => o.type === 'JSON' && (!tab || o.name === tab) && detail.outputs.some(output => output.outputId === o.id && hasVisibleJSONOutput(output.structuredData)));
    const visible = documents.filter(m => !tab || (m.category || '其他文件') === tab);
    const waitingLabel = ['queued', 'running', 'running_unconfirmed', 'dispatched'].includes(detail.executionStatus || '') ? `「${detail.config.name}」中，预计耗时5-10分钟` : undefined;
    const canUpload = !detail.readOnly && isAssignee && !['cancelled', 'skipped'].includes(workItem.status || '');
    const canEditDocument = (m: ReviewDocument) => canUpload && isEditableWorkflowDocument(m) &&
        (isEditableManualDocument(m) || m.gatewayFile ? (workItem.status !== 'completed' && detail.step.status === 'READY' && detail.initialized && !detail.isFinalStep && detail.config.type !== 'human-check' && own.some(o => o.materialId === m.materialId)) : m.usage === 'DELIVERABLE');
    const canAdd = canUpload && workItem.status !== 'completed' && detail.step.status === 'READY' && detail.initialized && detail.config.type !== 'human-check' && (detail.config.outputs || []).some(o => ['FILE', 'MARKDOWN', 'HTML', 'TEXT'].includes(o.type));
    const context = { requirementID: workItem.requirementId, workItemID: workItem.id, nodeID: workItem.requirementNodeId, taskTitle: workItem.title, canUpload };
    const prepare = async (materials: DocumentMaterial[]) => {
        const snapshots: UploadSnapshot[] = [];
        for (let material of materials) {
            if (material.url) continue;
            if (material.sourceType === 'LOCAL_FILE' && !material.artifactId) {
                const file = await readWorkflowLocalDocument(material, true);
                await request.post(url + '/documents/register', { outputRecordId: material.outputRecordId, materialId: material.materialId, contentVersion: material.contentVersion, expectedInputRevision: detail.step.inputRevision, root: file.root });
                const latest = (await request.get<StepDetail>(url)).data;
                material = [...latest.outputs.flatMap(o => o.materials || []), ...(latest.reviewDocuments || [])].find(m => m.materialId === material.materialId && m.contentVersion === material.contentVersion) || material;
            }
            snapshots.push(await prepareWorkflowUpload(url, material));
        }
        return snapshots;
    };
    const adoptLink = async (m: ReviewDocument) => {
        if (changing || !m.manualArtifact?.url) return;
        setChanging(true); setError('');
        try {
            let artifactId = pendingLinks.current.get(m.materialId);
            if (!artifactId) {
                const result = (await request.post<{ artifactId?: string; id?: string }>(`/api/requirements/${workItem.requirementId}/artifacts/links`, { node_id: workItem.requirementNodeId, work_item_id: workItem.id, artifact_type: 'FINAL', title: m.title, url: m.manualArtifact.url })).data;
                artifactId = result.artifactId || result.id;
                if (!artifactId) throw new Error('未取得终稿标识，请刷新后核对需求文档');
                pendingLinks.current.set(m.materialId, artifactId);
            }
            await request.post(url + '/documents/publication', { outputRecordId: m.outputRecordId, materialId: m.materialId, contentVersion: m.contentVersion, artifactId });
            pendingLinks.current.delete(m.materialId);
            await refetch();
        } catch (e) { setError(e instanceof Error ? e.message : '采纳失败，请重试'); }
        finally { setChanging(false); }
    };
    const changeMaterial = async (m: Pick<DocumentMaterial, "outputRecordId" | "materialId" | "contentVersion" | "publishedArtifactId" | "excludedFromNext">, revoke = false) => {
        if (changing) return;
        setChanging(true); setError('');
        try {
            if (revoke) await request.post(url + '/documents/revoke', { outputRecordId: m.outputRecordId, materialId: m.materialId, contentVersion: m.contentVersion, artifactId: m.publishedArtifactId });
            else await request.patch(url + '/documents/selection', { outputRecordId: m.outputRecordId, materialId: m.materialId, selected: !!m.excludedFromNext, expectedInputRevision: detail.step.inputRevision, expectedMaterialVersion: detail.outputs.find(o => o.id === m.outputRecordId)?.materialVersion });
            await refetch();
        } catch (e) { setError(e instanceof Error ? e.message : '操作失败，请重试'); }
        finally { setChanging(false); }
    };
    const reveal = async (m: DocumentMaterial) => {
        setError('');
        try { await revealWorkflowDocument(m); }
        catch (e) { setError(e instanceof Error ? e.message : '无法打开 Finder'); }
    };
    const download = async (m: DocumentMaterial) => {
        setError('');
        try { const snapshot = await prepareWorkflowUpload(url, m); const href = URL.createObjectURL(snapshot.file); const a = document.createElement('a'); a.href = href; a.download = snapshot.file.name; a.click(); setTimeout(() => URL.revokeObjectURL(href), 1000); }
        catch (e) { setError(e instanceof Error ? e.message : '下载失败，请重试'); }
    };
    return <section className={`wf-files${canAdd && !documents.length && !visibleJSON.length ? ' wf-files-empty' : ''}`} aria-label={detail.isFinalStep ? '流程文档汇总' : '节点文档'}>
        {(classified || canUpload && documents.length > 0) && <div className="wf-files-toolbar">{classified && <div className="wf-tabs workspace-content-tabs" role="tablist" aria-label="文档分类"><button type="button" role="tab" aria-selected={!tab} onClick={() => setTab('')}>全部</button>{categories.map(category => <button type="button" key={category} role="tab" aria-selected={tab === category} onClick={() => setTab(category)}>{category}</button>)}</div>}
        {canUpload && documents.length > 0 && <Tooltip label={batch ? '退出批量操作' : '批量操作'} position="bottom" withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} events={{ hover: true, focus: true }}><button type="button" className="wf-files-batch-toggle" aria-label={batch ? '退出批量操作' : '批量操作'} aria-pressed={batch} onClick={() => { setBatch(!batch); setSelected([]); }}><ListChecks size={14} aria-hidden /></button></Tooltip>}</div>}
        {canUpload && documents.length > 0 && batch && <div className="wf-panel-tools wf-files-batch"><button type="button" onClick={() => setSelected(visible.filter(m => !m.manualArtifact && !m.url).map(m => m.materialId))}>选择当前分类</button><ArtifactUpload destination="requirement" allowAnyFile context={context} prepare={() => prepare(documents.filter(m => selected.includes(m.materialId)))} onUploaded={ids => { setSelected(current => current.filter(id => !ids.includes(id))); void refetch(); }} renderTrigger={(start, busy, enabled) => <button disabled={!enabled || busy || !selected.length} onClick={start}>上传所选（{selected.length}）</button>} /></div>}
        {canAdd && <WorkflowManualDocuments emptyLabel={waitingLabel} headerTarget={headerTarget} empty={!documents.length && !visibleJSON.length} workItem={workItem} detail={detail} url={url} refetch={refetch} />}

        {(!canAdd || documents.length > 0) && !visibleJSON.length && !visible.length && <EmptyState variant="compact" label={waitingLabel || '暂无产物'} />}
        {(classified ? (tab ? [tab] : categories) : ['']).map(category => <div className="wf-category-materials" key={category}>
        {!detail.isFinalStep && <WorkflowJSONOutputs detail={detail} classified={classified} category={category} hideEmptyLists onToggleEntry={canUpload && ['READY', 'CONFIRMED'].includes(detail.step.status) ? changeMaterial : undefined} />}
        <MaterialMenuBoundary>{visible.filter(m => !category || (m.category || '其他文件') === category).map(m => <ArtifactUpload destination="requirement" key={m.materialId} allowAnyFile context={context} prepare={() => prepare([m])} onUploaded={() => { void refetch(); }} renderTrigger={(start, busy, enabled) => <MaterialCard imagePreview={m.externalResearch ? { material: m, url } : undefined} previewEnabled={!isZipWorkflowDocument(m)} onReveal={m.sourceType === 'LOCAL_FILE' || m.gatewayFile || m.externalResearch ? () => void reveal(m) : undefined} details={<MaterialDetails metadata={m.metadata} display={m.display} />} hidePreviewDownload listStyle={classified ? 'classified' : 'documents'} finalDelivery={detail.isFinalStep} adopted={!!m.publishedArtifactId} document={workflowDocumentType(m)} previewHref={m.url} onPreviewLink={event => linkPreview.onClick(event, m.url)} material={{ id: m.materialId, name: m.title, url: m.url, version: m.version, format: m.type === 'HTML' ? 'html' : m.type === 'MARKDOWN' ? 'markdown' : 'file', body: '', category: m.category, excluded: m.usage === 'REFERENCE' && m.excludedFromNext, group: 'output', origin: 'generated', read: 'ready' }} statusLabel={m.gatewayFile ? '本地原文件' : m.browserFile ? (m.publishedArtifactId ? '已上传' : '本地文件 · 未上传') : m.manualArtifact ? '手动添加' : m.publishedArtifactId ? '已上传' : m.confirmed ? '已确认' : '生成产物'} selected={batch && selected.includes(m.materialId)} onSelect={batch && !m.manualArtifact && !m.url ? () => setSelected(ids => ids.includes(m.materialId) ? ids.filter(id => id !== m.materialId) : [...ids, m.materialId]) : undefined} disabled={busy || changing} onRevoke={canUpload ? () => void changeMaterial(m, true) : undefined} onExclude={m.usage === 'REFERENCE' && !detail.isFinalStep && canUpload && ['READY', 'CONFIRMED'].includes(detail.step.status) ? () => void changeMaterial(m) : undefined} onVersions={versions(m).length > 1 ? () => setHistory(versions(m)) : undefined} onPreview={() => openMaterial(m)} onDownload={m.url || m.manualArtifact?.kind === 'LINK' ? undefined : () => void download(m)} uploadLabel={m.publishedArtifactId ? '更新需求文档' : '上传到需求文档'} onUpload={enabled && !m.url ? m.manualArtifact?.kind === 'LINK' ? () => void adoptLink(m) : start : undefined} />} />)}</MaterialMenuBoundary></div>)}
        {linkPreview.dialog}
        {error && <p role="alert">{error}</p>}
        <Dialog open={history.length > 0} onOpenChange={open => { if (!open) setHistory([]); }}><Dialog.Content type="sm" title="版本记录" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body><div className="flex flex-col gap-2">{history.map(m => <button key={m.materialId} type="button" className="text-left" onClick={() => { setHistory([]); openMaterial(m); }}>v{m.revision || 1} · {m.title}{m.supersededBy ? ' · 历史版本' : ' · 当前版本'}</button>)}</div></Dialog.Body></Dialog.Content></Dialog>
        {preview && <WorkflowDocumentPreviewModal key={preview.materialId} url={url} material={preview}
            canEdit={canUpload && !changing && documents.some(m => m.materialId === preview.materialId && canEditDocument(m))}
            onSaved={saved => { if (saved) setPreview(saved); void refetch(); }} onClose={() => setPreview(undefined)} />}
    </section>;
}
