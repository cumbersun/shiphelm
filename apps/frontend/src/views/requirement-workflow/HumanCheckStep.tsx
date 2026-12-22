import { WorkflowRefreshButton } from './WorkflowRefreshButton';
import { WorkflowConfirmButton } from './WorkflowConfirmButton';
import { WorkflowFiles } from './WorkflowFiles';
import { WorkflowResultPanel } from './WorkflowLayout';
import { useRef, useState } from 'react';
import { WorkflowResultLoading, WorkflowRefreshNotice } from './WorkflowLoading';
import { EmptyState } from '@/ui/EmptyState';
import { request } from '@/utils/request';
import type { WorkItem } from '@/types/requirementWorkflow';
import { ExecutionWorkspace } from '../local-conversation/ExecutionWorkspace';
import { WorkflowDocumentPreviewModal } from './WorkflowDocumentPreview';
import { documentHref } from './replyPresentation';
import type { DocumentConfirmRequest, ReviewDocument, StepDetail } from './runtimeApi';

export { prepareWorkflowUpload as prepareReviewUpload } from './WorkflowFiles';
export function HumanCheckStep({ refreshError, refreshing, workItem, detail, url, editable, refetch, onConfirmed, initializing, initializationError, retryInitialize }: {
    refreshError?: string; refreshing?: boolean; workItem: WorkItem; detail: StepDetail; url: string; editable: boolean; refetch: () => Promise<void>; onConfirmed: () => Promise<void>;
    initializing: boolean; initializationError: string; retryInitialize: () => Promise<void>;
}) {
    const documents = detail.reviewDocuments || [];
    const [preview, setPreview] = useState<ReviewDocument>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [uncertain, setUncertain] = useState(false);
    const pending = useRef<DocumentConfirmRequest>();
    const action = async (fn: () => Promise<void>) => {
        setBusy(true); setError('');
        try { await fn(); } catch (e) { setError(e instanceof Error ? e.message : '操作失败，请重试'); } finally { setBusy(false); }
    };
    return <>
        <main className="wf-manual-start wf-manual-ai"><ExecutionWorkspace requirementID={workItem.requirementId} workItemID={workItem.id} taskTitle={workItem.title} requirementNo="" workflow={{ workItem,
            config: detail.config, stepId: detail.step.id, inputRevision: detail.step.inputRevision, stepVersion: detail.step.stateVersion, editable: editable && !busy && !uncertain, onChanged: refetch,
            documentURL: url, referenceDocuments: [...(detail.availableDocuments || []), ...(detail.reviewDocuments || []), ...(detail.upstreamDocuments || [])], upstreamDocuments: detail.upstreamDocuments, replyDocuments: documents,
            onOpenDocument: (href) => { const m = documents.find((item) => documentHref(item) === href); if (!m) return false; setPreview(m as ReviewDocument); return true; },
        }} /></main>
        <WorkflowResultPanel label="人工检查文档">
            <header className="wf-result-head"><h2>{detail.config.name}</h2></header>
            <div className="wf-result-scroll">
                <WorkflowRefreshNotice error={refreshError} busy={refreshing} retry={() => void refetch()} />
                {!detail.initialized && (initializationError ? <div role="alert">{initializationError}<button disabled={initializing} onClick={() => void retryInitialize()}>重新加载</button></div> : initializing ? <WorkflowResultLoading kind="review" /> : <EmptyState variant="compact" label="等待经办人准备审核材料" />)}
                {detail.initialized && !documents.length && <EmptyState variant="compact" label="暂无待审核文档" />}
                {detail.initialized && documents.length > 0 && <WorkflowFiles workItem={workItem} detail={detail} url={url} refetch={refetch} />}
                {!editable && error && <p role="alert">{error}</p>}
            </div>
            {editable && <footer className="wf-result-foot">{error && <p className="wf-footer-message" role="alert">{error}</p>}<WorkflowRefreshButton disabled={busy || uncertain} onClick={() => void action(refetch)} /><WorkflowConfirmButton stepId={detail.step.id} disabled={busy} onClick={() => action(async () => {
                if (!pending.current) pending.current = { idempotencyKey: crypto.randomUUID(), expectedInstanceVersion: detail.instanceVersion, expectedStepVersion: detail.step.stateVersion, expectedInputRevision: detail.step.inputRevision, materialVersions: {} };
                try { await request.post(url + '/documents/confirm', pending.current); pending.current = undefined; setUncertain(false); await refetch(); await onConfirmed(); }
                catch (e) { const status = (e as { status?: number }).status; if (status && status < 500) { pending.current = undefined; setUncertain(false); await refetch(); } else setUncertain(true); throw e; }
            })}>{uncertain ? '重试确认' : detail.isFinalStep ? '确认并完成任务' : '确认并继续'}</WorkflowConfirmButton></footer>}
        </WorkflowResultPanel>
        {preview && <WorkflowDocumentPreviewModal url={url} material={preview} onClose={() => setPreview(undefined)} />}
    </>;
}
