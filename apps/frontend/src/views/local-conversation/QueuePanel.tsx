import { useEffect, useRef, useState } from 'react';
import { Button, Tooltip } from '@gate/gate-ui';
import { Pencil, X, Pause, Play, ChevronDown } from 'lucide-react';
import { Dialog, InlineLoading } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { RequestContextChips, RequestContextPicker, selectionPayload, type RequestContextChoice } from './RequestContextPicker';
import { ComposerInput } from './ComposerInput';
import type { DocumentMaterial } from '../requirement-workflow/runtimeApi';
import { withWorkflowMaterials, withoutWorkflowMaterials } from './workflowRequestContext';
import { terminal, type Message, type RequestSelection, type Run } from './session';

export function QueuePanel({ runs, messages, paused, disabled, provider, workItemID, workflowStepID, workflowDocuments, onPause, onCancel, onSave, textOnly = false }: {
    /** Workflow node resources are fixed by its configuration. */
    textOnly?: boolean;
    workflowStepID?: string;
    workflowDocuments?: DocumentMaterial[];
    provider?: string; runs: Run[]; messages: Message[]; paused: boolean; disabled?: boolean; workItemID: string;
    onPause: (paused: boolean) => Promise<void>; onCancel: (id: string) => Promise<void>; onSave: (id: string, version: number, content: string, selection: RequestSelection) => Promise<void>;
}) {
    const [expanded, setExpanded] = useState(false);
    const [editing, setEditing] = useState<{ run: Run; text: string; context: RequestContextChoice; inlineSkills: boolean; images: RequestSelection['images'] }>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const lock = useRef(false);
    const perform = async (action: () => Promise<void>) => { if (lock.current) return; lock.current = true; setBusy(true); setError(''); try { await action(); } catch (e) { setError(e instanceof Error ? e.message : '操作失败，请重试'); } finally { lock.current = false; setBusy(false); } };
    const queue = [...runs].filter((run) => run.status === 'queued').sort((a, b) => (a.created_at || '').localeCompare(b.created_at || '') || a.id.localeCompare(b.id));
    const active = runs.some((run) => run.status !== 'queued' && !terminal(run.status));
    const firstQueuedID = queue[0]?.id;
    const immediate = paused || active || queue.length > 1 || !!editing;
    const [visibleRunID, setVisibleRunID] = useState<string>();
    // Every send briefly enters queued before dispatch. Avoid moving the composer
    // for this normal transition, but keep a genuinely stalled send manageable.
    useEffect(() => {
        if (!firstQueuedID) { setVisibleRunID(undefined); return; }
        if (immediate) { setVisibleRunID(firstQueuedID); return; }
        const timer = setTimeout(() => setVisibleRunID(firstQueuedID), 1500);
        return () => clearTimeout(timer);
    }, [firstQueuedID, immediate]);
    // A failed/stopped run can pause an empty queue. Only actual pending
    // messages (or an open editor) need queue controls.
    if (!queue.length && !editing) return null;
    if (!immediate && firstQueuedID !== visibleRunID) return null;
    const editingContext = editing && workflowDocuments ? withWorkflowMaterials(editing.context, workflowDocuments) : editing?.context;
    const changeEditingContext = (context: RequestContextChoice) => setEditing(current => current && { ...current, context: workflowDocuments ? withoutWorkflowMaterials(context) : context });
    const awaitingStart = !paused && !active && queue.length === 1;

    return <section className="cli-queue-panel" aria-label="待发送消息">
        <div className="cli-queue-heading"><strong>{paused ? '队列已暂停' : awaitingStart ? '等待执行' : '待发送'} · {queue.length}</strong><span>{paused ? '继续后依次执行' : awaitingStart ? '消息已发送，正在等待开始' : '当前执行结束后依次执行'}</span><Tooltip label={paused ? '继续队列' : '暂停后续消息，不中断当前执行'}><button type="button" aria-label={paused ? '继续队列' : '暂停队列'} disabled={disabled || busy} onClick={() => void perform(() => onPause(!paused))}>{busy ? <InlineLoading /> : paused ? <Play size={13} /> : <Pause size={13} />}{paused ? '继续' : '暂停'}</button></Tooltip></div>
        <div className="cli-queue-items">{(expanded ? queue : queue.slice(0, 2)).map((run, index) => {
            const message = messages.find((row) => row.id === run.user_message_id || (row.run_id === run.id && row.role === 'user'));
            return <div className="cli-queue-item" key={run.id}><span className="cli-queue-number">{index + 1}</span><div className="cli-queue-content"><p title={message?.content}>{message?.content || '图片消息'}</p><small>{[message?.content_meta?.agent?.name, ...(message?.content_meta?.skills ?? []).map((item) => item.name), ...(message?.content_meta?.materials ?? []).map((item) => item.name), ...(message?.content_meta?.images?.length ? [`${message.content_meta.images.length} 张图片`] : [])].filter(Boolean).join(' · ')}</small></div><Tooltip label="编辑待发送消息"><button type="button" aria-label={`编辑第 ${index + 1} 条排队消息`} disabled={disabled || busy || !message} onClick={() => {
                if (!message) return;
                const meta = message.content_meta;
                setError(''); setEditing({ run, inlineSkills: !!meta?.selection?.skill_mentions?.length, text: message.content, images: meta?.images, context: { excludedWorkflowAgentIDs: meta?.selection?.excluded_workflow_agent_ids, excludedWorkflowSkillIDs: meta?.selection?.excluded_workflow_skill_ids, permissionMode: meta?.selection?.permission_mode, agent: meta?.agent?.id ? { ...meta.agent, id: meta.agent.id, skills: (meta.skills ?? []).filter((s) => !!s.id && meta.agent?.skill_ids?.includes(s.id)).map((s) => ({ ...s, id: s.id! })) } : undefined, skills: (meta?.skills ?? []).filter((s) => !!s.id && (meta?.selection ? meta.selection.skill_ids?.includes(s.id) : !meta?.agent?.skill_ids?.includes(s.id))).map((s) => ({ ...s, id: s.id!, inlineOffset: meta?.selection?.skill_mentions?.find((mention) => mention.skill_id === s.id)?.offset })), materials: (meta?.materials ?? []).map(material => ({ ...material, workflowInherited: Boolean(workflowStepID && meta?.selection && !meta.selection.material_ids?.includes(material.id)) })) } });
            }}><Pencil size={13} /></button></Tooltip><Tooltip label="取消此消息"><button type="button" aria-label={`取消第 ${index + 1} 条排队消息`} disabled={disabled || busy} onClick={() => void perform(() => onCancel(run.id))}><X size={13} /></button></Tooltip></div>;
        })}</div>
        {queue.length > 2 && <button type="button" className="cli-queue-expand" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}><ChevronDown size={12} />{expanded ? '收起' : `展开全部 ${queue.length} 条`}</button>}
        {error && !editing && <p role="alert">{error}</p>}
        <Dialog open={!!editing} onOpenChange={(open) => { if (!open && !busy) setEditing(undefined); }}><Dialog.Content title="编辑待发送消息" type="md" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
            {editing && editingContext && <><p className="cli-request-hint">保存后保留原排队位置。资料按保存时的内容重新生成快照。</p>{editing.inlineSkills ? <ComposerInput aria-label="待发送消息内容" value={editing.text} context={editingContext} disabled={busy} workItemID={workItemID} workflowStepID={workflowStepID} resourceShortcuts={!textOnly} onChange={(text) => setEditing((current) => current && { ...current, text })} onContextChange={changeEditingContext} /> : <textarea className="cli-queue-editor" aria-label="待发送消息内容" value={editing.text} disabled={busy} onChange={(e) => setEditing({ ...editing, text: e.target.value })} />}{!textOnly && <><RequestContextChips inlineSkills={editing.inlineSkills} workItemID={workItemID} workflowStepID={workflowStepID} value={editingContext} disabled={busy} onChange={changeEditingContext} /><RequestContextPicker value={editingContext} workItemID={workItemID} workflowStepID={workflowStepID} provider={provider} disabled={busy} onChange={changeEditingContext} /></>}{!!editing.images?.length && <p className="cli-request-hint">保留原消息的 {editing.images.length} 张图片</p>}{error && <p role="alert">{error}</p>}<Dialog.Footer><div className="cli-action-group cli-dialog-actions"><Button type="secondary" disabled={busy} onClick={() => setEditing(undefined)}>取消</Button><Button type="primary" disabled={busy || (!editing.text.trim() && !editing.images?.length)} onClick={() => void perform(async () => { await onSave(editing.run.id, editing.run.state_version ?? 1, editing.text, { ...selectionPayload(workflowStepID ? withoutWorkflowMaterials(editingContext) : editingContext), images: editing.images }); setEditing(undefined); })}>{busy ? <InlineLoading /> : '保存'}</Button></div></Dialog.Footer></>}
        </Dialog.Content></Dialog>
    </section>;
}
