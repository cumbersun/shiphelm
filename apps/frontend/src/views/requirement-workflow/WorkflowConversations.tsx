import { useWorkflowActivity } from './useWorkflowActivity';
import { createContext, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { Button } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { request } from '@/utils/request';
import { allPages, createConversation, type Conversation } from '../local-conversation/api';
import { executionPreferenceKey, readExecutionPreference } from '../local-conversation/conversationMemory';
import { ConversationHistoryPanel } from '../local-conversation/ConversationHistoryPanel';
import { stepURL, type RuntimeInstance, type RuntimeNode, type StepDetail } from './runtimeApi';

export const WorkflowConversationsContext = createContext<{ reprocess?: { description: string; open: () => void }; rows: Conversation[]; refresh: () => void; start: (stepId: string) => void } | null>(null);

export function useWorkflowConversations({ taskId, requirementId, instance, nodes, onSelect, canOperate, viewedStepId }: { viewedStepId?: string; taskId: string; requirementId?: string; instance?: RuntimeInstance | null; nodes: RuntimeNode[]; onSelect: (stepId: string) => void; canOperate: boolean }) {
    const userId = useCurrentUserStore(state => state.user?.userId);
    const [params, setParams] = useSearchParams();
    const [panel, setPanel] = useState<{ stepId: string; archived: boolean }>();
    const [restart, setRestart] = useState<{ stepId: string; row: Conversation }>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const lock = useRef(false);
    const attempt = useRef<{ key: string; requestId: string; body?: Record<string, unknown> }>();
    const query = useQuery({ queryKey: ['workflow-conversations', userId, taskId, instance?.id], enabled: !!instance && !!userId, queryFn: () => allPages<Conversation>(`/conversations?workflow_task_id=${taskId}`), refetchInterval: 3000, retry: false });
    const rows = query.data ?? [];
    const activity = useWorkflowActivity(rows, `${userId}:${taskId}:${instance?.id}`, query.isSuccess && query.fetchStatus !== 'paused', query.dataUpdatedAt, viewedStepId);
    const refresh = () => { void query.refetch(); };
    const forStep = (id: string) => rows.filter(row => row.workflow_step_id === id);
    const nodeFor = (id: string) => nodes.find(node => node.id === instance?.steps.find(step => step.id === id)?.nodeKey);
    const writable = (id: string) => canOperate && instance?.steps.find(step => step.id === id)?.status === 'READY';
    const choose = (stepId: string, id: string) => {
        onSelect(stepId);
        setParams(previous => { const next = new URLSearchParams(previous); const key = `workflow_conversation_${stepId}`; if (id) next.set(key, id); else next.delete(key); return next; }, { replace: true });
    };
    const current = (stepId: string) => forStep(stepId).find(row => row.id === params.get(`workflow_conversation_${stepId}`) && row.status === 'active') ?? forStep(stepId).find(row => row.status === 'active');
    const start = async (stepId: string, source?: Conversation) => {
        if (lock.current || !instance || !writable(stepId)) return;
        lock.current = true; setBusy(true); setError('');
        const key = `${userId}:${stepId}:${source?.id ?? 'create'}`;
        if (attempt.current?.key !== key) attempt.current = { key, requestId: crypto.randomUUID() };
        try {
            const detail = (await request.get<StepDetail>(stepURL(instance.id, stepId))).data;
            const previous = source ?? current(stepId);
            const preference = readExecutionPreference(executionPreferenceKey(userId));
            const payload = attempt.current.body ?? { workflow_step_id: stepId, work_item_id: taskId, requirement_id: requirementId,
                workflow_operation: source ? 'restart' : nodeFor(stepId)?.conversationPolicy?.allowMultiple ? 'create' : 'ensure', source_conversation_id: source?.id, client_request_id: attempt.current.requestId,
                expected_workflow_input_revision: detail.step.inputRevision, expected_workflow_step_version: detail.step.stateVersion,
                ...(previous ? { workspace_ref: previous.workspace_ref } : {}),
                ...(preference ? { provider: preference.provider, model: preference.model } : previous ? { provider: previous.provider, model: previous.last_model } : {}),
            };
            attempt.current.body = payload;
            const row = await createConversation(payload);
            attempt.current = undefined;
            choose(stepId, row.id); setPanel(nodeFor(stepId)?.conversationPolicy?.allowMultiple ? { stepId, archived: false } : undefined); setRestart(undefined);
            await query.refetch();
        } catch (e) {
            const status = (e as { httpStatus?: number; status?: number }).httpStatus ?? (e as { status?: number }).status;
            if (status && status >= 400 && status < 500 && status !== 408) attempt.current = undefined;
            setError(e instanceof Error ? e.message : '会话创建失败，请重试');
        }
        finally { lock.current = false; setBusy(false); }
    };
    const changed = async (row: Conversation) => {
        const result = await query.refetch();
        if (row.status === 'active') { choose(row.workflow_step_id!, row.id); setPanel(value => value ? { ...value, archived: false } : value); }
        if (row.status === 'archived' && params.get(`workflow_conversation_${row.workflow_step_id}`) === row.id) {
            // Keep an explicitly opened archive readable. Normal view falls back to a remaining active conversation.
            if (!panel?.archived) choose(row.workflow_step_id!, (result.data ?? []).filter(item => item.workflow_step_id === row.workflow_step_id).find(item => item.id !== row.id && item.status === 'active')?.id ?? '');
        }
    };
    const panelNode = panel && nodeFor(panel.stepId);
    const panelRows = panel ? forStep(panel.stepId) : [];
    return {
        context: { rows, refresh, start: (id: string) => { const row = current(id); if (row && !nodeFor(id)?.conversationPolicy?.allowMultiple) setRestart({ stepId: id, row }); else void start(id); } },
        actions: (stepId: string) => {
            const active = forStep(stepId).filter(row => row.status === 'active');
            const row = current(stepId);
            return {
                conversationCount: active.length,
                activity: activity(stepId),
                onConversations: active.length > 1 ? () => { onSelect(stepId); setPanel({ stepId, archived: false }); } : undefined,
                onCreate: writable(stepId) && nodeFor(stepId)?.conversationPolicy?.allowMultiple ? () => { onSelect(stepId); setPanel({ stepId, archived: false }); } : undefined,
                onRestart: writable(stepId) && row && active.length <= 1 ? () => setRestart({ stepId, row }) : undefined,
                onHistory: active.length <= 1 && forStep(stepId).length > 0 ? () => { onSelect(stepId); setPanel({ stepId, archived: false }); } : undefined,
            };
        },
        busy,
        closePanel: () => setPanel(undefined),
        panel: panel ? <div className="wf-conversation-history">

            <ConversationHistoryPanel title={panelNode?.name ?? '节点会话'} rows={panelRows} selected={params.get(`workflow_conversation_${panel.stepId}`) ?? ''} loading={query.isPending} disabled={busy} archived={panel.archived} onArchiveView={archived => setPanel({ ...panel, archived })} onBack={() => setPanel(undefined)} onCreate={writable(panel.stepId) && panelNode?.conversationPolicy?.allowMultiple ? () => { void start(panel.stepId); } : undefined} onSelect={id => choose(panel.stepId, id)} onChanged={changed} workflowActions={row => ({ onRestart: writable(panel.stepId) ? () => setRestart({ stepId: panel.stepId, row }) : undefined, restoreBlocked: !writable(panel.stepId) ? '请先重新处理此节点' : !panelNode?.conversationPolicy?.allowMultiple && panelRows.some(item => item.status === 'active' && item.id !== row.id) ? '请先归档当前会话' : undefined })} />
        </div> : undefined,
        feedback: <>{query.isError && <p role="alert">会话加载失败，<button onClick={refresh}>重新加载</button></p>}{error && <p role="alert">{error}</p>}<Dialog open={!!restart} onOpenChange={open => { if (!open && !busy) setRestart(undefined); }}><Dialog.Content type="sm" title="从头开始" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body><p>将开启新对话，不带入旧聊天记录和引用资料。工作目录及已有文件保留，已发送的运行中及排队任务会继续执行。</p><p>{restart && nodeFor(restart.stepId)?.conversationPolicy?.allowMultiple ? '原会话继续保留在列表中。' : '原会话将归档保留。'}</p>{error && <p role="alert">{error}</p>}</Dialog.Body><Dialog.Footer><div className="flex justify-end gap-2"><Button type="secondary" disabled={busy} onClick={() => setRestart(undefined)}>取消</Button><Button type="primary" disabled={busy} onClick={() => { if (restart) void start(restart.stepId, restart.row); }}>{busy ? '正在创建…' : '开启新对话'}</Button></div></Dialog.Footer></Dialog.Content></Dialog></>,
    };
}
