import { useRef, useState } from 'react';
import { Button, Tooltip } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { WorkflowPublicationInfo } from './WorkflowPublicationInfo';
import { IconAlertTriangle } from '@/ui/icons';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { request } from '@/utils/request';
import type { TaskWorkflow } from './runtimeApi';

export function WorkflowVersionActions({ taskId, data, publication = data.publication, canUpdate, historical, onUpdated, onHistory }: {
    taskId: string; data: TaskWorkflow; publication?: TaskWorkflow['publication']; canUpdate: boolean; historical: boolean;
    onUpdated: () => Promise<void>; onHistory: (id?: string) => void;
}) {
    const [open, setOpen] = useState(false);
    const [historyOpen, setHistoryOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const requestId = useRef(crypto.randomUUID());
    const update = data.update;
    const submit = async () => {
        if (!update || !data.publication) return;
        setBusy(true); setError('');
        try {
            await request.post(`/api/work-items/${taskId}/workflow/restart`, {
                clientRequestId: requestId.current, expectedPublicationId: data.publication.id,
                expectedInstanceId: data.instance?.id || '', targetPublicationId: update.publication.id,
                confirmRestart: update.processed,
            });
            setOpen(false); onHistory(undefined); await onUpdated();
        } catch (e) {
            setError(e instanceof Error ? e.message : '更新失败，请重试');
            if ((e as { status?: number }).status && (e as { status: number }).status < 500) {
                requestId.current = crypto.randomUUID(); await onUpdated();
            }
        } finally { setBusy(false); }
    };
    return <>
        {publication && <WorkflowPublicationInfo publication={publication} onOpenHistory={!historical && (data.history?.length || 0) > 1 ? () => setHistoryOpen(true) : undefined} />}
        {!historical && canUpdate && update && <Tooltip label="Workflow 有新版本，点击更新" position="bottom" withinPortal zIndex={APP_OVERLAY_Z_INDEX.globalNavigation} events={{ hover: true, focus: true }}><button type="button" aria-label="按最新版本重新开始" className="wf-version-update" onClick={() => { requestId.current = crypto.randomUUID(); setError(''); setOpen(true); }}><IconAlertTriangle size={14} stroke={1.8} aria-hidden="true" /></button></Tooltip>}
        {historical && <button type="button" onClick={() => onHistory(undefined)}>返回当前流程</button>}
        <Dialog open={open} onOpenChange={value => { if (!busy) setOpen(value); }}><Dialog.Content type="md" title="按最新版本重新开始" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
            <Dialog.Body>{update && <div className="flex flex-col gap-4">
                <div className="flex flex-col gap-2">
                    <div className="flex flex-wrap items-center gap-2 font-semibold" aria-label="版本更新">
                        <span className="text-[var(--color-text-text-secondary)]">当前 v{data.publication?.version}</span>
                        <span aria-hidden="true">→</span>
                        <span>最新 v{update.publication.version}</span>
                    </div>
                    <div className="flex flex-col gap-1 leading-relaxed text-[var(--color-text-text-secondary)]">
                        <p className="m-0">{update.processed ? '从第一步重新开始，所有节点需重新处理。' : '当前流程尚未处理，将直接使用最新配置初始化。'}</p>
                        {update.processed && <p className="m-0">旧对话、文档保留在执行历史中。</p>}
                    </div>
                </div>
                {update.running && <p className="m-0" role="alert">AI 正在运行、排队或保存结果，请等待结束后再更新 Workflow。</p>}
                <h3 className="m-0">更新内容</h3>
                <div className="max-h-80 overflow-auto">{update.changes.length ? update.changes.map((change, index) => <details key={index} className="mb-3"><summary>{change.node} · {change.field}</summary>
                    <div className="mt-3 flex min-w-0 flex-col gap-4">
                        <div className="flex min-w-0 flex-col gap-2">
                            <span className="text-tag font-semibold text-[var(--color-text-text-secondary)]">更新前</span>
                            <pre className="m-0 whitespace-pre-wrap break-words rounded-2 bg-[var(--color-bg-secondary)] p-3 font-sans leading-relaxed text-[var(--color-text-text-primary)]">{change.before || '无'}</pre>
                        </div>
                        <div className="flex min-w-0 flex-col gap-2">
                            <span className="text-tag font-semibold text-[var(--color-text-text-secondary)]">更新后</span>
                            <pre className="m-0 whitespace-pre-wrap break-words rounded-2 bg-[var(--color-bg-secondary)] p-3 font-sans leading-relaxed text-[var(--color-text-text-primary)]">{change.after || '无'}</pre>
                        </div>
                    </div>
                </details>) : <p>已发布新版本，节点配置内容无变化。</p>}</div>
            </div>}{error && <p role="alert">{error}</p>}</Dialog.Body>
            <Dialog.Footer><div className="flex justify-end gap-2"><Button type="secondary" disabled={busy} onClick={() => setOpen(false)}>否</Button><Button type="primary" disabled={busy || !update || update.running} onClick={() => void submit()}>{busy ? '正在更新…' : '是，更新'}</Button></div></Dialog.Footer>
        </Dialog.Content></Dialog>
        <Dialog open={historyOpen} onOpenChange={setHistoryOpen}><Dialog.Content type="sm" title="执行历史" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body><div className="flex flex-col gap-3">{data.history?.map(entry => <button type="button" key={entry.id} className="text-left" onClick={() => { onHistory(entry.id === data.instance?.id ? undefined : entry.id); setHistoryOpen(false); }}>第 {entry.roundNo} 轮 · v{entry.version}{entry.id === data.instance?.id ? ' · 当前流程' : ' · 只读历史'}</button>)}</div></Dialog.Body></Dialog.Content></Dialog>
    </>;
}
