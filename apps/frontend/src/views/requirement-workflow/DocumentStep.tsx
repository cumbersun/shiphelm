import { ResearchStepPanel } from './ResearchStepPanel';
import { WorkflowProjectionNotice } from './WorkflowProjectionNotice';
import { ReplyFooterContext } from '../local-conversation/ReplyFooter';
import { WorkflowRefreshButton } from './WorkflowRefreshButton';
import { readManualDocumentFile } from './manualDocuments';
import { Dialog } from '@/ui/Dialog';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { Button, showNotification } from '@gate/gate-ui';
import { WorkflowConfirmButton } from './WorkflowConfirmButton';
import { WorkflowFiles } from './WorkflowFiles';
import { WorkflowResultPanel } from './WorkflowLayout';
import { useEffect, useRef, useState } from 'react';
import { findReplyDocument } from './replyPresentation';
import { WorkflowResultLoading, WorkflowRefreshNotice } from './WorkflowLoading';
import { EmptyState } from '@/ui/EmptyState';
import { request, type ApiRequestError } from '@/utils/request';
import { wasErrorToastShown } from '@/utils/errorToast';
import type { WorkItem } from '@/types/requirementWorkflow';
import { ExecutionWorkspace } from '../local-conversation/ExecutionWorkspace';
import { openWorkflowDocument, WorkflowDocumentPreviewModal } from './WorkflowDocumentPreview';
import { readWorkflowLocalDocument } from './localDocuments';
import type { DocumentConfirmRequest, DocumentMaterial, StepDetail } from './runtimeApi';

export function DocumentStep({ refreshError, refreshing, workItem, detail, url, editable, initializing, initializationError, retryInitialize, refetch, onConfirmed }: {
    refreshError?: string; refreshing?: boolean; workItem: WorkItem; detail: StepDetail; url: string; editable: boolean; initializing: boolean; initializationError: string; retryInitialize: () => Promise<void>; refetch: () => Promise<void>; onConfirmed: () => Promise<void>;
}) {
    const [headerTarget, setHeaderTarget] = useState<HTMLDivElement | null>(null);
    const [preview, setPreview] = useState<DocumentMaterial>();
    const [skipOpen, setSkipOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [uncertain, setUncertain] = useState(false);
    const pending = useRef<DocumentConfirmRequest>();
    const [readErrors, setReadErrors] = useState<Record<string, string>>({});
    const registrations = useRef(new Map<string, 'pending' | 'succeeded' | 'failed'>());
    const inFlight = useRef(new Map<string, Promise<void>>());
    const [preparing, setPreparing] = useState<Record<string, boolean>>({});
    const mounted = useRef(false);
    useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
    const declarations = detail.config.outputs || [];
    const materials = declarations.flatMap((decl) => (detail.outputs.find((o) => o.outputId === decl.id)?.materials || []).map(material => ({ material, declaration: decl, version: material.revision || 1 })));
    const register = (material: DocumentMaterial): Promise<void> => {
        const registrationKey = `${material.materialId}:${material.contentVersion}`;
        const existing = inFlight.current.get(registrationKey);
        if (existing) return existing;
        registrations.current.set(registrationKey, 'pending');
        setPreparing((current) => ({ ...current, [material.materialId]: true }));
        const work = (async () => {
            try {
                const file = await readWorkflowLocalDocument(material, true);
                if (!mounted.current) return;
                if (!material.artifactId) {
                    try {
                        await request.post(`${url}/documents/register`, { outputRecordId: material.outputRecordId, materialId: material.materialId, contentVersion: material.contentVersion, expectedInputRevision: detail.step.inputRevision, root: file.root }, { skipErrorToast: true });
                    } catch {
                        throw new Error('文件已读取，但暂时无法关联到当前步骤。请点击“重试”，无需重新生成文档。');
                    }
                }
                registrations.current.set(registrationKey, 'succeeded');
                if (mounted.current) setReadErrors((current) => { const next = { ...current }; delete next[material.materialId]; return next; });
            } catch (e) {
                registrations.current.set(registrationKey, 'failed');
                if (mounted.current) setReadErrors((current) => ({ ...current, [material.materialId]: e instanceof Error ? e.message : '暂时无法读取文档，请重试' }));
                throw e;
            } finally {
                inFlight.current.delete(registrationKey);
                if (mounted.current) setPreparing((current) => ({ ...current, [material.materialId]: false }));
            }
        })();
        inFlight.current.set(registrationKey, work);
        return work;
    };
    useEffect(() => {
        if (!editable || !detail.initialized) return;
        // Output polling must not discard the outcome of an in-flight registration.
        // Failed candidates wait for explicit retry, avoiding a polling retry loop.
        void (async () => {
            let changed = false;
            for (const { material } of materials) {
                if (!mounted.current) break;
                if (material.supersededBy || material.sourceType !== 'LOCAL_FILE' || material.artifactId || registrations.current.has(`${material.materialId}:${material.contentVersion}`)) continue;
                try { await register(material); changed = true; }
                catch { /* register keeps a per-material retryable error */ }
            }
            if (changed && mounted.current) {
                try { await refetch(); } catch (e) { if (mounted.current) setError(e instanceof Error ? e.message : '刷新失败，请重试'); }
            }
        })();
    }, [detail.outputs, detail.initialized, editable, url]);
    const checkConfirmationFiles = async () => {
        let readError: Error | undefined;
        for (const { material } of materials) {
            if (material.supersededBy) continue;
            if (material.sourceType === 'LOCAL_FILE' && !material.artifactId) {
                if (readErrors[material.materialId]) readError ??= new Error(readErrors[material.materialId]);
                continue;
            }
            try {
                if (material.browserFile) await readManualDocumentFile(material);
                if (material.sourceType === 'LOCAL_FILE' || material.gatewayFile) await readWorkflowLocalDocument(material, true);
                return;
            } catch (e) {
                // Keep checking: another readable file or online link can satisfy the node.
                if (e instanceof Error && e.message) readError ??= e;
            }
        }
        throw readError ?? Object.assign(new Error('请添加至少一份可读取的文档'), { apiCode: 'REQUIRED_DOCUMENT_MISSING' });
    };
    const act = async (action: () => Promise<void>) => {
        setBusy(true); setError('');
        try { await action(); }
        catch (e) {
            const failure = e as ApiRequestError;
            const message = e instanceof Error ? e.message : '操作失败，请重试';
            if ((failure.executionCode || failure.apiCode) === 'REQUIRED_DOCUMENT_MISSING') {
                if (!wasErrorToastShown(e)) showNotification({ type: 'error', message });
            } else setError(message);
        } finally { setBusy(false); }
    };
    const confirm = async (skip = false) => {
        if (!pending.current && !skip) { await checkConfirmationFiles(); }
        if (!pending.current) pending.current = { ...(skip ? { skipEmptyDocuments: true } : {}), idempotencyKey: crypto.randomUUID(), expectedInstanceVersion: detail.instanceVersion, expectedStepVersion: detail.step.stateVersion, expectedInputRevision: detail.step.inputRevision, materialVersions: Object.fromEntries(detail.outputs.map((o) => [o.id!, o.materialVersion!])) };
        try { await request.post(`${url}/documents/confirm`, pending.current); pending.current = undefined; setUncertain(false); await refetch(); await onConfirmed(); }
        catch (e) { const status = (e as { status?: number }).status; if (status && status < 500) { pending.current = undefined; setUncertain(false); await refetch(); } else setUncertain(true); throw e; }
    };
    const feedbackRunId = detail.aiProjection?.runId || materials.map(({ material }) => material.sourceRunId).reverse().find(Boolean);
    const sharedFeedback = <>
        <WorkflowRefreshNotice error={refreshError} busy={refreshing} retry={() => void refetch()} />
        {initializationError && <div role="alert">{initializationError}<button disabled={initializing} onClick={() => void retryInitialize()}>重新加载文档</button></div>}
        {error && <p role="alert">{error}</p>}
    </>;
    const materialFeedback = (runId?: string) => materials.filter(({ material }) => material.sourceRunId === runId).map(({ material }) => <div key={material.materialId}>
        {preparing[material.materialId] && <p role="status">正在准备文档…</p>}
        {readErrors[material.materialId] && <div role="alert"><p>{material.title}：{readErrors[material.materialId]}</p><button disabled={preparing[material.materialId]} onClick={() => void act(async () => { await register(material); await refetch(); })}>重试</button></div>}
    </div>);
    return <>
        <main className="wf-manual-start wf-manual-ai"><ReplyFooterContext.Provider value={{ runId: detail.aiProjection?.runId, content: <WorkflowProjectionNotice projection={detail.aiProjection} />, forRun: (runId) => <>{materialFeedback(runId)}{runId === feedbackRunId && sharedFeedback}</> }}><ExecutionWorkspace requirementID={workItem.requirementId || ''} workItemID={workItem.id} taskTitle={workItem.title} requirementNo="" workflow={{ externalStart: detail.config.type === 'competitive-research' ? <ResearchStepPanel key={detail.step.id} detail={detail} url={url} editable={editable && detail.initialized} refetch={refetch} /> : undefined, workItem, documentURL: url, referenceDocuments: [...(detail.availableDocuments || []), ...(detail.reviewDocuments || []), ...(detail.upstreamDocuments || [])], replyDocuments: materials.map(({ material }) => material), onOpenDocument: (href, runID) => {
            const material = findReplyDocument(materials.map((item) => item.material), href, runID);
            if (material) { openWorkflowDocument(material, setPreview); return true; }
            if (!href.startsWith('workflow-document:')) return false;
            setError('当前列表中未找到这份文档，请刷新文档列表后再打开。');
            return true;
        }, upstreamDocuments: detail.upstreamDocuments, config: detail.config, stepId: detail.step.id, inputRevision: detail.step.inputRevision, stepVersion: detail.step.stateVersion, editable: editable && detail.initialized, onChanged: refetch }} /></ReplyFooterContext.Provider>{!feedbackRunId && sharedFeedback}{materialFeedback(undefined)}</main>
        <WorkflowResultPanel label="Workflow 文档产物">
            <header className="wf-result-head"><h2>{detail.config.name}</h2><div ref={setHeaderTarget} /></header>
            <div className="wf-result-scroll wf-document-scroll">
                {!detail.initialized ? initializing ? <WorkflowResultLoading kind="documents" /> : <EmptyState variant="compact" label="等待经办人准备文档产物" /> : <WorkflowFiles onError={setError} headerTarget={headerTarget} workItem={workItem} detail={detail} url={url} refetch={refetch} />}

            </div>
            {editable && detail.initialized && <footer className="wf-result-foot"><WorkflowRefreshButton disabled={busy || uncertain} onClick={() => void act(refetch)} /><WorkflowConfirmButton stepId={detail.step.id} disabled={busy || Object.values(preparing).some(Boolean)} onClick={async () => {
                if (!pending.current && declarations.length > 0 && detail.config.stepGate.allowEmptyDocuments && detail.outputs.every(output => !(output.materials || []).length)) { setSkipOpen(true); return; }
                return act(() => confirm());
            }}>{uncertain ? '重试确认' : detail.config.stepGate.actionLabel || '确认并继续'}</WorkflowConfirmButton></footer>}
        </WorkflowResultPanel>
        <Dialog open={skipOpen} onOpenChange={setSkipOpen}><Dialog.Content type="sm" title="跳过当前节点" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body><p>当前节点没有文档产物，是否直接跳过并进入下一步？</p></Dialog.Body><Dialog.Footer><div className="flex justify-end gap-2"><Button type="secondary" className="!rounded-full" disabled={busy} onClick={() => setSkipOpen(false)}>取消</Button><Button type="primary" className="!rounded-full" disabled={busy} onClick={() => { setSkipOpen(false); void act(() => confirm(true)); }}>跳过并继续</Button></div></Dialog.Footer></Dialog.Content></Dialog>
        {preview && <WorkflowDocumentPreviewModal url={url} material={preview} onClose={() => setPreview(undefined)} />}
    </>;
}
