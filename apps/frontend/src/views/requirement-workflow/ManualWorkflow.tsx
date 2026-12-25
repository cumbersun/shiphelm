import { WorkflowOutputError } from './WorkflowOutputError';
import { WorkflowAccessContext, useWorkflowAssignee, isWorkflowAccessDenied, workflowAccessReason, WORKFLOW_ACCESS_DENIED } from './workflowAccess';
import { WorkflowAccessNotice } from './WorkflowAccessNotice';
import { InlineLoading } from '@/ui/InlineLoading';
import { descriptionHtml } from './descriptionHtml';
import { requiredFormErrors, serverFormErrors } from './formValidation';
import { useWorkflowFieldOptions, changeWorkflowField } from './useWorkflowFieldOptions';
import { SidebarGlide } from '@/components/sidebar/SidebarGlide';
import { WorkflowSidebarTransition } from './WorkflowSidebarTransition';
import { WorkflowVersionActions } from './WorkflowVersionActions';
import { useWorkflowConversations, WorkflowConversationsContext } from './WorkflowConversations';
import { WorkflowStepRow } from './WorkflowStepRow';
import { WorkflowRefreshButton } from './WorkflowRefreshButton';
import { WorkflowConfirmButton } from './WorkflowConfirmButton';
import { Dialog } from '@/ui/Dialog';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { WorkflowFiles } from './WorkflowFiles';
import { WorkflowFormLabelSizer } from './WorkflowFormLabelSizer';
import { propertyValueText, WorkflowPropertyField } from './WorkflowPropertyField';
import { HumanCheckStep } from './HumanCheckStep';
import { RichTextEditor, type RichTextEditorHandle } from '@/components/RichTextEditor';
import { RichTextHtmlPreview } from '@/components/RichTextHtmlPreview';
import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { useSearchParams } from 'react-router-dom';
import { IconChevronDown } from '@/ui/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { DatePickerDesktop } from '@/ui/DatePicker';
import dayjs from 'dayjs';
import { Button, Input, Textarea, showNotification } from '@gate/gate-ui';
import { ConversationWelcome } from '@/components/execution-workspace/ConversationWelcome';
import { WorkflowStepsLoading, WorkflowStepLoading, WorkflowResultLoading, WorkflowRefreshNotice } from './WorkflowLoading';
import { Tag } from '@/ui/Tag';
import { EmptyState } from '@/ui/EmptyState';
import { request, type ApiRequestError } from '@/utils/request';
import { invalidateRequirementCollectionQueries } from '@/api/requirementApi';
import { scheduleActivityTimelineRefresh } from '@/api/activityApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { WorkItem } from '@/types/requirementWorkflow';
import { stepURL, taskWorkflowKey, useTaskWorkflow, type ConfiguredForm, type ConfirmRequest, type FormValue, type RuntimeStep, type StepDetail, type TaskWorkflow } from './runtimeApi';
import { ExecutionWorkspace } from '../local-conversation/ExecutionWorkspace';
import { DocumentStep } from './DocumentStep';
import './workflow.css';
import './manualWorkflow.css';
import { WorkflowLayout, WorkflowSidebar, WorkflowResultPanel } from './WorkflowLayout';

function FormSuggestion({ label, adopted, children }: { label: string; adopted: boolean; children: ReactNode }) {
    const [expanded, setExpanded] = useState(false);
    const contentId = useId();
    return <div className={`wf-suggestion${adopted ? ' wf-suggestion-adopted' : ''}`} aria-label={`${label} AI 建议`}>
        {adopted ? <button type="button" className="wf-suggestion-toggle" aria-label={`${label}已采纳建议`} aria-expanded={expanded} aria-controls={contentId} onClick={() => setExpanded(value => !value)}>
            <strong>AI 建议</strong><span className="wf-suggestion-toggle-status"><Tag variant="status" tone="success" className="wf-suggestion-tag">已采纳</Tag><IconChevronDown size={12} stroke={1.5} aria-hidden /></span>
        </button> : <div className="wf-manual-suggestion-head"><strong>AI 建议</strong><Tag variant="status" tone="warning" className="wf-suggestion-tag">未采纳</Tag></div>}
        <div id={contentId} hidden={adopted && !expanded} className="wf-suggestion-content">{(!adopted || expanded) && children}</div>
    </div>;
}

function sameFormValue(left: FormValue | undefined, right: FormValue | undefined) {
    const normalize = (value: FormValue | undefined) => Array.isArray(value) ? [...value].sort() : value;
    return JSON.stringify(normalize(left)) === JSON.stringify(normalize(right));
}
interface FieldConflict { key: string; currentValue: FormValue; draftValue: FormValue }
function errorMessage(error: unknown) { return error instanceof Error ? error.message : '操作失败，请重试'; }
// Preserve the stored value for editor-only paragraph and line-break serialization.
// Compare DOM structure, not textContent: user formatting, links and media remain edits.
function editorValue(previous: FormValue | undefined, html: string): FormValue {
    if (typeof previous !== 'string' || previous === html) return html;
    const before = document.createElement('div');
    before.innerHTML = descriptionHtml(previous);
    const after = document.createElement('div');
    after.innerHTML = html;
    // WangEditor serializes text newlines as <br> outside code blocks.
    // Keep the DOM comparison so formatting, links, media and actual text edits
    // still invalidate adoption; only equivalent line-break representations match.
    for (const root of [before, after]) {
        for (const br of root.querySelectorAll('br')) {
            if (!br.closest('pre')) br.replaceWith(document.createTextNode('\n'));
        }
        root.normalize();
    }
    return before.isEqualNode(after) ? previous : html;
}
export function ManualWorkflow(props: { onCompleted?: () => void; controlsTarget?: HTMLElement | null; workItem: WorkItem; projectId?: string; requirementStatus?: string }) {
    const userId = useCurrentUserStore(s => s.user?.userId);
    const query = useTaskWorkflow(props.workItem.id, { assigneeId: props.workItem.assigneeUserId, userId });
    const reason = workflowAccessReason(query.data, query.error, props.workItem.assigneeUserId, userId);
    if (reason) return <WorkflowAccessNotice reason={reason} />;
    return <WorkflowAccessContext.Provider value={query.data?.access?.hasWorkflow ? query.data.access.allowed : undefined}><AccessibleWorkflow {...props} /></WorkflowAccessContext.Provider>;
}

function ConfiguredFormPanel({ group, requirementId }: { group?: ConfiguredForm; requirementId: string }) {
    const options = useWorkflowFieldOptions(requirementId, group?.fields ?? [], group?.values ?? {});
    return <>
        <main className="wf-node-intro"><ConversationWelcome title={group?.title || '节点表单'} description="可在右侧查看节点配置的字段。" /></main>
        <WorkflowResultPanel label="节点表单">
            <header className="wf-result-head"><h2>{group?.title || '节点表单'}</h2></header>
            <div className="wf-result-scroll wf-form-properties">
                <WorkflowFormLabelSizer fields={options.fields} />
                {options.error && <p role="alert">字段选项加载失败。<button onClick={() => void options.retry()}>重试</button></p>}
                {options.fields.length ? options.fields.map(field => <div key={field.fieldKey} className="wf-manual-completion-field">
                    <span>{field.label}</span>
                    {field.formType === 'RICH_TEXT' || field.fieldKey === 'description'
                        ? <RichTextHtmlPreview html={descriptionHtml(String(group?.values[field.fieldKey] ?? ''))} />
                        : <span>{propertyValueText(field, group?.values[field.fieldKey]) || '—'}</span>}
                </div>) : <EmptyState variant="compact" label="没有表单字段" />}
            </div>
        </WorkflowResultPanel>
    </>;
}

function AccessibleWorkflow({ workItem, requirementStatus, projectId, controlsTarget, onCompleted }: { onCompleted?: () => void; controlsTarget?: HTMLElement | null; workItem: WorkItem; projectId?: string; requirementStatus?: string }) {
    const userId = useCurrentUserStore((s) => s.user?.userId);
    const query = useTaskWorkflow(workItem.id, { assigneeId: workItem.assigneeUserId, userId });
    const isAssignee = useWorkflowAssignee(workItem.assigneeUserId, userId);
    const [historyId, setHistoryId] = useState<string>();
    const historyQuery = useQuery({ queryKey: ['workflow-history', workItem.id, historyId], enabled: Boolean(historyId), retry: false, queryFn: async () => (await request.get<TaskWorkflow>(`/api/workflow-instances/${historyId}`)).data });
    const viewed = historyId ? historyQuery.data : query.data;
    const client = useQueryClient();
    const [selected, setSelected] = useState<string>();
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const [reprocessing, setReprocessing] = useState<string>();
    const createKey = useRef(crypto.randomUUID());
    const instance = viewed?.instance;
    const [linkParams] = useSearchParams();
    const linkedStep = linkParams.get('workflow_step');
    const linkedInstance = linkParams.get('workflow_instance');
    const appliedLink = useRef('');
    useEffect(() => {
        if (!instance || historyId || !linkedStep || (linkedInstance && linkedInstance !== instance.id)) return;
        const key = `${instance.id}:${linkedStep}`;
        if (appliedLink.current === key || !instance.steps.some(step => step.id === linkedStep)) return;
        appliedLink.current = key;
        setSelected(linkedStep);
    }, [instance, historyId, linkedStep, linkedInstance]);
    const selectedId = instance
        ? instance.steps.find(step => step.id === selected || step.nodeKey === selected)?.id
            || instance.currentStepId
            || instance.steps.find(step => step.status === 'READY')?.id
            || instance.steps[instance.steps.length - 1]?.id
        : selected || viewed?.configuredForms?.[0]?.id;
    const refresh = async () => { await client.invalidateQueries({ queryKey: taskWorkflowKey(workItem.id) });
        void client.invalidateQueries({ queryKey: ['work-item', workItem.id] });
        void client.invalidateQueries({ queryKey: ['work-items'] });
        void client.invalidateQueries({ queryKey: ['requirement', workItem.requirementId] });
        void client.invalidateQueries({ queryKey: ['workbench', 'board'] });
        invalidateRequirementCollectionQueries(client);
        scheduleActivityTimelineRefresh(client, 'task', workItem.id);
        scheduleActivityTimelineRefresh(client, 'requirement', workItem.requirementId);
    };
    // The backend rechecks the assignee and requirement permission on each write.
    const canOperate = !historyId && !['completed', 'cancelled', 'skipped'].includes(query.data?.taskStatus ?? workItem.status ?? '') && isAssignee && !['completed', 'terminated'].includes(requirementStatus || '');
    const chats = useWorkflowConversations({ taskId: workItem.id, requirementId: workItem.requirementId, instance, nodes: viewed?.publication?.graph.nodes ?? [], onSelect: setSelected, canOperate, viewedStepId: instance ? selectedId : undefined });
    const entered = useRef(false);
    const enter = async () => {
        setBusy(true); setError('');
        try { await request.post(`/api/work-items/${workItem.id}/workflow/instances`, { clientRequestId: createKey.current }); const refreshed = await query.refetch(); if (refreshed.isError) throw refreshed.error; }
        catch (e) { setError(errorMessage(e)); }
        finally { setBusy(false); }
    };
    useEffect(() => {
        if (!historyId && query.data?.publication && !instance && canOperate && !entered.current) { entered.current = true; void enter(); }
    }, [query.data, canOperate]);
    if (query.isLoading || (historyId && historyQuery.isLoading)) return <WorkflowLayout controlsTarget={controlsTarget}><WorkflowSidebar><WorkflowStepsLoading /></WorkflowSidebar><WorkflowStepLoading /></WorkflowLayout>;
    if (query.isError && !query.data) return <div className="wf-access"><p role="alert">{errorMessage(query.error)}</p><button onClick={() => void query.refetch()}>重新加载</button></div>;
    if (historyId && historyQuery.isError) return <div role="alert">{errorMessage(historyQuery.error)}<button onClick={() => setHistoryId(undefined)}>返回当前流程</button></div>;
    if (!viewed?.publication) return <EmptyState variant="compact" className="px-6 py-4" label="暂无关联 Workflow" />;
    const publication = viewed.publication;
    const canReprocess = (step: Pick<RuntimeStep, 'status'>) => !historyId && instance && instance.status !== 'SUPERSEDED'
        && isAssignee && !['completed', 'terminated'].includes(requirementStatus || '')
        && (step.status === 'CONFIRMED' || (instance.status === 'CANCELLED' && step.status === 'READY'));
    const selectedStep = instance?.steps.find(step => step.id === selectedId);
    const reprocess = selectedStep && canReprocess(selectedStep) ? {
        description: selectedStep.status === 'CONFIRMED' ? '此步骤已确认。重新处理后可继续执行。' : '此前的流程已关闭。重新处理此节点后可继续执行。',
        open: () => setReprocessing(selectedStep.id),
    } : undefined;
    return <WorkflowConversationsContext.Provider value={{ ...chats.context, reprocess }}><WorkflowLayout controlsTarget={controlsTarget}>
        <WorkflowSidebar>
            <WorkflowRefreshNotice error={query.isError ? errorMessage(query.error) : undefined} busy={query.isFetching} retry={() => void query.refetch()} />
            <WorkflowSidebarTransition viewKey={chats.panel ? 'conversations' : 'steps'}>{chats.panel || <><div className="wf-side-title"><strong title={workItem.title || 'Workflow'}>{workItem.title || 'Workflow'}</strong>{query.data && <WorkflowVersionActions taskId={workItem.id} data={query.data} publication={publication} historical={Boolean(historyId)} canUpdate={isAssignee && !['cancelled', 'skipped'].includes(workItem.status || '') && !['completed', 'terminated'].includes(requirementStatus || '')} onUpdated={refresh} onHistory={id => { chats.closePanel(); setSelected(undefined); setHistoryId(id); setError(''); }} />}</div>
            <SidebarGlide as="nav" className="wf-steps" aria-label="Workflow 步骤">{(instance?.steps || publication.graph.nodes.map((node, index) => ({ id: node.id, nodeKey: node.id, stepOrder: index, status: 'LOCKED' as const }))).map((step) => {
                const node = publication.graph.nodes.find(n => n.id === step.nodeKey);
                return <WorkflowStepRow {...(instance ? chats.actions(step.id) : {})} key={step.id} node={node || { id: step.nodeKey, name: step.nodeKey }} status={step.status} allowLockedPreview={node?.outputs?.length === 1 && node.outputs[0].type === 'FORM'} selected={selectedId === step.id} onSelect={() => { setSelected(step.id); if (instance) setError(''); }} onReprocess={canReprocess(step) ? () => setReprocessing(step.id) : undefined} busy={busy || chats.busy} />;
            })}</SidebarGlide></>}</WorkflowSidebarTransition>
            {chats.feedback}
            {error && (instance || viewed.configuredForms) && <p role="alert">{error}{!instance && canOperate && <button disabled={busy} onClick={() => void enter()}>重新加载</button>}</p>}
            <Dialog open={!!reprocessing} onOpenChange={open => { if (!open) setReprocessing(undefined); }}><Dialog.Content type="sm" title="重新处理节点" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body><p>保留已有对话和产物。{publication.graph.nodes.find(n => n.id === instance?.steps.find(s => s.id === reprocessing)?.nodeKey)?.stepGate?.affectDownstream ? '当前及后续已确认节点都需要重新确认。' : '仅当前节点需要重新确认，后续节点保持不变。'}正在运行的工作不会停止。</p></Dialog.Body><Dialog.Footer><div className="flex justify-end gap-2"><Button type="secondary" className="!rounded-full" disabled={busy} onClick={() => setReprocessing(undefined)}>取消</Button><Button type="primary" className="!rounded-full" disabled={busy} onClick={async () => { if (!instance || !reprocessing) return; setBusy(true); setError(''); try { const latest = (await request.get<StepDetail>(stepURL(instance.id, reprocessing))).data; await request.post(`${stepURL(instance.id, reprocessing)}/reprocess`, { expectedInstanceVersion: latest.instanceVersion, expectedStepVersion: latest.step.stateVersion }); setReprocessing(undefined); await client.invalidateQueries({ queryKey: ['workflow-step', instance.id, reprocessing] }); await refresh(); } catch (e) { setError(errorMessage(e)); } finally { setBusy(false); } }}>确认重新处理</Button></div></Dialog.Footer></Dialog.Content></Dialog>
        </WorkflowSidebar>
        {!instance && viewed.configuredForms ? <ConfiguredFormPanel requirementId={workItem.requirementId} group={viewed.configuredForms.find(group => group.id === selectedId)} /> : !instance ? (canOperate && !error ? <WorkflowStepLoading /> : <><main className="wf-manual-start wf-node-intro"><ConversationWelcome title={workItem.title || 'Workflow'} description={error ? '流程准备失败，请重试。' : '等待经办人开始处理'} />{error && <><p role="alert">{error}</p><button disabled={busy} onClick={() => void enter()}>重新加载</button></>}</main><WorkflowResultPanel label="Workflow 节点内容"><header className="wf-result-head"><h2>节点内容</h2></header><div className="wf-result-scroll"><EmptyState variant="compact" label="尚未准备节点内容" /></div></WorkflowResultPanel></>)
            : selectedId ? <ManualStep projectId={projectId} workItem={workItem} key={`${instance.id}:${selectedId}`} instanceId={instance.id} stepId={selectedId} canOperate={canOperate && instance.status === 'ACTIVE'} onConfirmed={async () => {
                chats.closePanel(); setSelected(undefined); await refresh();
                const latest = await query.refetch();
                if (!latest.isError && latest.data?.instance?.status === 'COMPLETED') {
                    showNotification({ type: 'success', message: '任务已完成' });
                    onCompleted?.();
                }
            }} /> : <EmptyState variant="compact" className="px-6 py-4" label="暂无流程步骤" />}
    </WorkflowLayout></WorkflowConversationsContext.Provider>;
}
function ManualStep({ workItem, projectId, instanceId, stepId, canOperate, onConfirmed }: { workItem: WorkItem; projectId?: string; instanceId: string; stepId: string; canOperate: boolean; onConfirmed: () => Promise<void> }) {
    const url = stepURL(instanceId, stepId);
    const client = useQueryClient();
    const query = useQuery({ queryKey: ['workflow-step', instanceId, stepId], queryFn: async () => (await request.get<StepDetail>(url, { skipErrorToast: true })).data, retry: false, refetchOnWindowFocus: false, refetchInterval: query => isWorkflowAccessDenied(query.state.error) ? false : 3000 });
    const accessClient = useQueryClient();
    useEffect(() => {
        if (isWorkflowAccessDenied(query.error)) accessClient.setQueryData<TaskWorkflow>(taskWorkflowKey(workItem.id), current => current ? { ...current, publication: null, instance: null, access: { hasWorkflow: true, allowed: false, reason: query.error instanceof Error ? query.error.message : WORKFLOW_ACCESS_DENIED } } : current);
    }, [query.error, workItem.id, accessClient]);

    const [values, setValues] = useState<Record<string, FormValue>>({});
    const [draftVersion, setDraftVersion] = useState(0);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
    const formElement = useRef<HTMLDivElement>(null);
    const focusFieldErrors = useRef(false);
    useEffect(() => {
        if (focusFieldErrors.current && Object.keys(fieldErrors).length) {
            focusFieldErrors.current = false;
            const field = formElement.current?.querySelector<HTMLElement>('[aria-invalid=true]');
            field?.scrollIntoView?.({ block: 'nearest', behavior: 'smooth' });
            field?.querySelector<HTMLElement>('button, input, [role=button]')?.focus({ preventScroll: true });
        }
    }, [fieldErrors]);
    const [errorCode, setErrorCode] = useState<string>();
    const [notice, setNotice] = useState('');
    const pendingConfirm = useRef<ConfirmRequest>();
    const [uncertain, setUncertain] = useState(false);
    const [conflicts, setConflicts] = useState<FieldConflict[]>([]);
    const detail = query.data;
    const checkedRunId = detail?.outputs[0]?.sourceRunId;
    useEffect(() => {
        if (checkedRunId && errorCode === 'FORM_CHECK_REQUIRED') {
            setError('');
            setErrorCode(undefined);
        }
    }, [checkedRunId, errorCode]);
    const displayValues = { ...values, ...detail?.manualFormValues, ...detail?.requirementFormValues };
    const fieldOptions = useWorkflowFieldOptions(workItem.requirementId, detail?.resolvedFormSchema ?? [], displayValues);
    const formFields = fieldOptions.fields;
    const loadedDraft = useRef<number>();
    const loadedValues = useRef<Record<string, FormValue>>({});
    const [editingFields, setEditingFields] = useState<Set<string>>(new Set());
    const editingFieldsRef = useRef(editingFields); editingFieldsRef.current = editingFields;
    const stepMounted = useRef(true);
    useEffect(() => { stepMounted.current = true; return () => { stepMounted.current = false; }; }, []);
    const syncing = useRef(false);
    const [syncBusy, setSyncBusy] = useState(false);
    const valuesRef = useRef(values); valuesRef.current = values;
    const operationQueue = useRef(Promise.resolve());
    const operationsPending = useRef(0);
    const blockingOperations = useRef(0);
    const [blocking, setBlocking] = useState(false);
    const adoptingRef = useRef(new Set<string>());
    const [adopting, setAdopting] = useState<string[]>([]);
    const [bulkAdopting, setBulkAdopting] = useState(false);
    const [adoptionErrors, setAdoptionErrors] = useState<Record<string, string>>({});
    const richEditors = useRef(new Map<string, RichTextEditorHandle>());
    useEffect(() => {
        const output = detail?.outputs[0];
        if (!output || operationsPending.current || pendingConfirm.current || syncing.current || output.draftVersion < draftVersion) return;
        if (loadedDraft.current !== output.draftVersion) {
            const previous = loadedValues.current;
            const first = loadedDraft.current === undefined;
            setValues(current => Object.fromEntries(Object.entries(output.draftValues).map(([key, value]) => [key,
                !first && (editingFieldsRef.current.has(key) || !sameFormValue(current[key], previous[key])) ? current[key] : value])));
            loadedValues.current = output.draftValues;
            loadedDraft.current = output.draftVersion;
            setDraftVersion(output.draftVersion);
        }
    }, [detail, draftVersion]);
    useEffect(() => {
        const output = detail?.outputs[0];
        const current = detail?.currentFormValues;
        if (!canOperate || detail?.step.status !== 'READY' || !detail.initialized || !output || !current
            || loadedDraft.current !== output.draftVersion || operationsPending.current || pendingConfirm.current || syncing.current || conflicts.length) return;
        const protectedFields = Object.keys(output.draftValues).filter(key => editingFieldsRef.current.has(key)
            || !sameFormValue(valuesRef.current[key], output.baseValues?.[key])
            || !sameFormValue(output.draftValues[key], output.baseValues?.[key]));
        const changed = Object.keys(current).filter(key => !sameFormValue(current[key], output.baseValues?.[key]));
        if (!changed.some(key => !protectedFields.includes(key))) return;
        syncing.current = true; setSyncBusy(true);
        void request.post<{ draftVersion: number; draftValues: Record<string, FormValue>; baseValues: Record<string, FormValue> }>(`${url}/form/refresh`, {
            expectedInputRevision: detail.step.inputRevision, expectedDraftVersion: output.draftVersion,
            automatic: true, protectedFields,
        }, { skipErrorToast: true }).then(({ data }) => {
            if (!stepMounted.current) return;
            setValues(previous => ({ ...previous, ...Object.fromEntries(Object.entries(data.draftValues).filter(([key]) => !protectedFields.includes(key))) }));
            loadedValues.current = data.draftValues; loadedDraft.current = data.draftVersion; setDraftVersion(data.draftVersion);
            client.setQueryData<StepDetail>(['workflow-step', instanceId, stepId], previous => previous ? {
                ...previous, outputs: previous.outputs.map((item, index) => index === 0 ? { ...item, ...data } : item),
            } : previous);
        }).catch(() => { /* Keep the draft; the next poll retries or reports lost access. */ })
            .finally(() => { syncing.current = false; if (stepMounted.current) setSyncBusy(false); });
    }, [detail, canOperate, editingFields, busy]);
    const initializing = useRef(false);
    const initialize = async () => {
        if (!detail) return;
        setError(''); setErrorCode(undefined); setBusy(true);
        try { await request.post(`${url}/${(detail.config.type === 'human-check' || detail.config.outputs?.some((o) => o.type !== 'FORM')) ? 'documents' : 'form'}/init`, { expectedInputRevision: detail.step.inputRevision }); const refreshed = await query.refetch(); if (refreshed.isError) throw refreshed.error; }
        catch (e) { setError(errorMessage(e)); }
        finally { setBusy(false); }
    };
    useEffect(() => {
        if (canOperate && detail?.step.status === 'READY' && !detail.initialized && !initializing.current) { initializing.current = true; void initialize(); }
    }, [detail, canOperate]);
    if (query.isLoading) return <WorkflowStepLoading />;
    if (!detail) return <div className="wf-access"><p role="alert">{errorMessage(query.error)}</p><button onClick={() => void query.refetch()}>重新加载</button></div>;
    const editable = canOperate && detail.step.status === 'READY' && !detail.manualFormValues;
    const formEditable = editable && detail.initialized;
    const externalConflicts = Object.keys(detail.currentFormValues || {}).filter(key => !sameFormValue(detail.currentFormValues?.[key], detail.outputs[0]?.baseValues?.[key])
        && (editingFields.has(key) || !sameFormValue(values[key], detail.outputs[0]?.baseValues?.[key])));
    const refreshError = query.isError ? errorMessage(query.error) : undefined;
    const refreshMaterials = async () => {
        await client.invalidateQueries({ queryKey: ['workflow-step', instanceId], refetchType: 'all' });
    };
    if (detail.config.type === 'human-check') return <HumanCheckStep refreshError={refreshError} refreshing={query.isFetching} workItem={workItem} detail={detail} url={url} editable={editable && detail.initialized} refetch={async () => { await query.refetch(); }} onConfirmed={onConfirmed} initializing={busy} initializationError={error} retryInitialize={initialize} />;
    if (detail.config.outputs?.some((o) => o.type !== 'FORM')) return <DocumentStep refreshError={refreshError} refreshing={query.isFetching} workItem={workItem} detail={detail} url={url} editable={editable} initializing={busy} initializationError={error} retryInitialize={initialize} refetch={refreshMaterials} onConfirmed={onConfirmed} />;
    const validate = (next: Record<string, FormValue>) => {
        focusFieldErrors.current = true;
        const errors = requiredFormErrors(formFields, next);
        setFieldErrors(errors);
        return Object.keys(errors).length === 0;
    };
    const updateFieldError = (key: string, value: FormValue | undefined) => setFieldErrors(current => {
        if (!current[key] || sameFormValue(values[key], value)) return current;
        const next = { ...current }; delete next[key];
        const field = formFields.find(item => item.fieldKey === key);
        return { ...next, ...requiredFormErrors(field ? [field] : [], { ...values, [key]: value ?? '' }) };
    });
    const liveValues = () => client.getQueryData<StepDetail>(['workflow-step', instanceId, stepId])?.requirementFormValues ?? {};
    const saveDraft = async (overrides?: Record<string, FormValue>, editedKeys?: string[]) => {
        const latest = liveValues();
        const nextValues = { ...valuesRef.current, ...latest };
        for (const key of editedKeys ?? []) if (overrides) nextValues[key] = overrides[key];
        // SaveForm persists the whole server draft. Reconcile hidden stale values
        // even when the user only submitted one other field.
        const keys = editedKeys && [...new Set([...editedKeys, ...Object.keys(latest).filter(key => !sameFormValue(latest[key], loadedValues.current[key]))])];
        for (const [key, editor] of richEditors.current) if (!keys || keys.includes(key)) nextValues[key] = editorValue(nextValues[key], await editor.getHtmlAfterUploads());
        setValues(current => keys ? { ...current, ...Object.fromEntries(keys.map(key => [key, nextValues[key]])) } : nextValues);
        const response = await request.patch<{ draftVersion: number }>(`${url}/form`, { expectedInputRevision: detail.step.inputRevision, expectedDraftVersion: loadedDraft.current ?? draftVersion, changes: Object.entries(nextValues).filter(([key]) => !keys || keys.includes(key)).map(([key, value]) => ({ op: 'SET', key, value })) }, { skipErrorToast: true });
        loadedValues.current = keys ? { ...loadedValues.current, ...Object.fromEntries(keys.map(key => [key, nextValues[key]])) } : nextValues;
        loadedDraft.current = response.data.draftVersion; setDraftVersion(response.data.draftVersion);
        return response.data.draftVersion;
    };
    const dirty = Object.entries(values).some(([key, value]) => !sameFormValue(value, detail.outputs[0]?.baseValues?.[key]));
    const persistDraft = async (version: number, keys?: string[], snapshot = { ...valuesRef.current }) => {
        const saved = (await request.post<{ draftVersion: number; draftValues: Record<string, FormValue> }>(`${url}/form/save`, { expectedInputRevision: detail.step.inputRevision, expectedDraftVersion: version }, { skipErrorToast: true })).data;
        loadedValues.current = saved.draftValues;
        loadedDraft.current = saved.draftVersion; setDraftVersion(saved.draftVersion);
        setValues(current => Object.fromEntries(Object.entries({ ...current, ...saved.draftValues }).map(([key, value]) => [key, (!keys || keys.includes(key)) && sameFormValue(current[key], snapshot[key]) ? value : current[key]])));
        setNotice('已保存到需求'); await query.refetch();
        void client.invalidateQueries({ queryKey: ['requirement', workItem.requirementId] });
        invalidateRequirementCollectionQueries(client);
        scheduleActivityTimelineRefresh(client, 'requirement', workItem.requirementId);
        return saved.draftVersion;
    };
    const save = async () => persistDraft(await saveDraft());
    const saveField = async (key: string, value?: FormValue) => {
        const next = changeWorkflowField(valuesRef.current, key, value ?? valuesRef.current[key]);
        const base = detail.outputs[0].draftValues;
        const linked = changeWorkflowField(base, key, value ?? valuesRef.current[key]);
        const keys = [key, ...Object.keys(linked).filter(k => !sameFormValue(linked[k], base[k]))];
        const errors = requiredFormErrors(formFields.filter(f => keys.includes(f.fieldKey)), next);
        setFieldErrors(current => { const remaining = { ...current }; keys.forEach(k => delete remaining[k]); return { ...remaining, ...errors }; });
        if (Object.keys(errors).length) throw new Error(Object.values(errors)[0]);
        await persistDraft(await saveDraft(next, keys), keys, next);
    };
    const refreshForm = async (keepDraft: boolean | null, version = draftVersion) => {
        try {
            const response = await request.post<{ draftVersion: number; draftValues: Record<string, FormValue> }>(`${url}/form/refresh`, {
                expectedInputRevision: detail.step.inputRevision, expectedDraftVersion: version,
                resolutions: keepDraft === null ? [] : conflicts.map((c) => ({ key: c.key, expectedCurrentValue: c.currentValue, value: keepDraft ? c.draftValue : c.currentValue })),
            });
            loadedValues.current = response.data.draftValues;
            setValues(response.data.draftValues); loadedDraft.current = response.data.draftVersion; setDraftVersion(response.data.draftVersion); setConflicts([]); setNotice('已读取最新需求值，尚未写回'); await query.refetch();
        } catch (e) {
            const data = (e as { apiData?: { data?: { conflicts?: FieldConflict[] } } }).apiData?.data;
            if (data?.conflicts) setConflicts(data.conflicts);
            throw e;
        }
    };
    const act = (operation: () => Promise<void>, propagate = false): Promise<void> => {
        operationsPending.current++; setBusy(true);
        if (!propagate) { blockingOperations.current++; setBlocking(true); }
        const pending = operationQueue.current.then(async () => {
            setError(''); setErrorCode(undefined); setNotice('');
            try { await operation(); }
            catch (e) { const failure = e as ApiRequestError; const code = failure.executionCode || failure.apiCode;
                const errors = code === 'FORM_INVALID' ? serverFormErrors(formFields, errorMessage(e)) : undefined;
                if (errors) { focusFieldErrors.current = !propagate; setFieldErrors(errors); setError(''); } else if (!propagate) { setErrorCode(code); setError(errorMessage(e)); }
                throw e;
            } finally { operationsPending.current--; if (!operationsPending.current) setBusy(false); if (!propagate && --blockingOperations.current === 0) setBlocking(false); }
        });
        operationQueue.current = pending.catch(() => {});
        return propagate ? pending : operationQueue.current;
    };
    const isAdopted = (key: string) => {
        const output = detail.outputs[0];
        const suggestion = output?.aiSuggestions?.[key];
        const source = output?.fieldSources?.[key];
        return !!suggestion && source?.kind === 'AI' && source.suggestionVersion === output?.suggestionVersion
            && sameFormValue(source.value, values[key]) && sameFormValue(values[key], suggestion.value)
            && sameFormValue(values[key], output.baseValues?.[key]);
    };
    const pendingSuggestions = formFields.filter(field => detail.outputs[0]?.aiSuggestions?.[field.fieldKey] && !isAdopted(field.fieldKey));
    const adoptSuggestions = async (keys: string[]) => {
        const response = await request.post<{ draftVersion: number; draftValues: Record<string, FormValue> }>(`${url}/form/adopt`, {
            expectedInputRevision: detail.step.inputRevision,
            expectedSuggestionVersion: detail.outputs[0].suggestionVersion,
            fieldKeys: keys,
        }, { skipErrorToast: true });
        const adoptedValues = Object.fromEntries(keys.map(key => [key, response.data.draftValues[key]]));
        loadedValues.current = response.data.draftValues;
        setValues(current => ({ ...current, ...adoptedValues }));
        loadedDraft.current = response.data.draftVersion; setDraftVersion(response.data.draftVersion);
        setNotice('已保存到需求'); await query.refetch();
        void client.invalidateQueries({ queryKey: ['requirement', workItem.requirementId] });
        invalidateRequirementCollectionQueries(client);
        scheduleActivityTimelineRefresh(client, 'requirement', workItem.requirementId);
    };
    const runAdoption = async (keys: string[], bulk = false) => {
        if (keys.some(key => adoptingRef.current.has(key))) return;
        keys.forEach(key => adoptingRef.current.add(key));
        setAdopting([...adoptingRef.current]);
        if (bulk) setBulkAdopting(true);
        setAdoptionErrors(current => Object.fromEntries(Object.entries(current).filter(([key]) => !keys.includes(key))));
        try { await act(() => adoptSuggestions(keys), !bulk); }
        catch (e) { setAdoptionErrors(current => ({ ...current, ...Object.fromEntries(keys.map(key => [key, errorMessage(e)])) })); }
        finally {
            keys.forEach(key => adoptingRef.current.delete(key));
            setAdopting([...adoptingRef.current]);
            if (bulk) setBulkAdopting(false);
        }
    };
    const confirmationLabel = detail.config.stepGate.actionLabel;
    const formActionLabel = !confirmationLabel || ['确认表单并继续', '确认并继续'].includes(confirmationLabel) ? '确认并继续' : confirmationLabel;
    return <>
        <main className={`wf-manual-start${detail.aiAvailable ? " wf-manual-ai" : " wf-node-intro wf-form-intro"}`}>{detail.aiAvailable ? <ExecutionWorkspace requirementID={workItem.requirementId || ''} workItemID={workItem.id} taskTitle={workItem.title} requirementNo="" workflow={{ workItem, blockedReason: busy ? '正在保存表单，请稍候。' : dirty ? '请结束字段编辑并等待自动保存后，再发起检查。' : undefined, documentURL: url, referenceDocuments: [...(detail.availableDocuments || []), ...(detail.reviewDocuments || []), ...(detail.upstreamDocuments || [])], upstreamDocuments: detail.upstreamDocuments, config: detail.config, stepId, inputRevision: detail.step.inputRevision, stepVersion: detail.step.stateVersion, editable, onChanged: async () => { await query.refetch(); } }} /> : <><ConversationWelcome title={detail.config.name} description={!formEditable && detail.requirementFormValues ? '可在右侧查看需求的最新信息。' : detail.manualFormValues ? '任务已完成，可在右侧查看表单。' : detail.step.status === 'CONFIRMED' ? '已确认，以下为本步骤保存的表单。' : detail.step.status === 'LOCKED' ? '请先确认前一个步骤。' : '请在右侧核对信息，确认后进入下一步。' } /></>}</main>
        <WorkflowResultPanel label="Workflow 字段表单">
            <header className="wf-result-head wf-form-head"><h2>{detail.config.outputSchema.title || '字段表单'}</h2>
                {editable && detail.initialized && <div className="wf-form-actions" role="group" aria-label="表单操作">
                    {pendingSuggestions.length > 0 && <Button type="secondary" size="sm" className="wf-suggestion-adopt !rounded-full" disabled={busy || syncBusy || uncertain || conflicts.length > 0} aria-busy={bulkAdopting} onClick={() => void runAdoption(pendingSuggestions.map(field => field.fieldKey), true)}>{bulkAdopting && <InlineLoading label="一键采纳中" />}一键采纳</Button>}

                </div>}
            </header>
            <div ref={formElement} className="wf-result-scroll wf-form-properties"><WorkflowFormLabelSizer fields={formFields} /><WorkflowRefreshNotice error={refreshError} busy={query.isFetching} retry={() => void query.refetch()} />{fieldOptions.error && <p role="alert">字段选项加载失败。<button onClick={() => void fieldOptions.retry()}>重试</button></p>}
                <WorkflowOutputError error={detail.aiProjection?.error} />
                {detail.step.status !== 'CONFIRMED' && detail.config.outputSchema.description && <p className="wf-form-description">{detail.config.outputSchema.description}</p>}
                {!detail.initialized && !formFields.length ? busy ? <WorkflowResultLoading kind="form" fields={formFields} /> : <EmptyState variant="compact" label="尚未准备表单，等待经办人处理" /> : !formFields.length ? <EmptyState variant="compact" label="未配置表单字段" /> : formFields.map((field) => {
                    const value = displayValues[field.fieldKey];
                    const disabled = !formEditable || syncBusy || blocking || adopting.includes(field.fieldKey) || uncertain || conflicts.length > 0 || Boolean(field.optionsSource && (fieldOptions.loading || fieldOptions.error));
                    const change = (next: FormValue) => { updateFieldError(field.fieldKey, next); setValues((current) => ({ ...current, [field.fieldKey]: (field.fieldKey === 'description' || field.formType === 'RICH_TEXT') && typeof next === 'string' ? editorValue(current[field.fieldKey], next) : next })); setNotice(''); };
                    const richText = field.fieldKey === 'description' || field.formType === 'RICH_TEXT';
                    const suggestion = detail.outputs[0]?.aiSuggestions?.[field.fieldKey];
                    const adopted = isAdopted(field.fieldKey);
                    return <WorkflowPropertyField onEditingChange={active => {
                        const next = new Set(editingFieldsRef.current);
                        if (active) next.add(field.fieldKey); else next.delete(field.fieldKey);
                        editingFieldsRef.current = next; setEditingFields(next);
                    }} validationError={fieldErrors[field.fieldKey]} autoSave key={field.fieldKey} field={field} value={value} disabled={disabled} readOnly={!formEditable}
                        onRestore={(previous) => { updateFieldError(field.fieldKey, previous); setValues(current => { const next = { ...current }; if (previous === undefined) delete next[field.fieldKey]; else return changeWorkflowField(current, field.fieldKey, previous); return next; }); }}
                        prepareSave={richText ? async () => {
                            const editor = richEditors.current.get(field.fieldKey);
                            return editor ? editorValue(valuesRef.current[field.fieldKey], await editor.getHtmlAfterUploads()) : valuesRef.current[field.fieldKey];
                        } : undefined}
                        onSave={next => {
                            const submitted = next ?? valuesRef.current[field.fieldKey];
                            return act(() => saveField(field.fieldKey, submitted), true);
                        }}
                        suggestion={suggestion && <FormSuggestion key={`${detail.outputs[0].suggestionVersion}:${adopted}`} label={field.label} adopted={adopted}>{richText ? <RichTextHtmlPreview html={String(suggestion.value ?? '')} hideCodeCopy /> : <p>{(Array.isArray(suggestion.value) ? suggestion.value : [String(suggestion.value ?? '')]).map((v) => field.options?.find((o) => o.value === v)?.displayName || v).join('、')}</p>}{suggestion.reason && <small>{suggestion.reason}</small>}{!adopted && <div className="wf-manual-suggestion-actions"><Button type="secondary" size="sm" className="wf-suggestion-adopt !rounded-full" disabled={disabled} aria-busy={adopting.includes(field.fieldKey)} onClick={() => void runAdoption([field.fieldKey])}>{adopting.includes(field.fieldKey) && <InlineLoading label={`${field.label}采纳中`} />}采纳建议</Button>{adoptionErrors[field.fieldKey] && <span role="alert" className="wf-adoption-error">{adoptionErrors[field.fieldKey]}</span>}</div>}</FormSuggestion>}>

                        {(commit) => richText ? <div id={`wf-${field.fieldKey}`} role="group" aria-label={field.label}><RichTextEditor ref={(editor) => { if (editor) richEditors.current.set(field.fieldKey, editor); else richEditors.current.delete(field.fieldKey); }} value={descriptionHtml(String(value ?? ''))} onChange={change} onBlur={commit} disabled={disabled} projectId={projectId} placeholder={`请输入${field.label}`} minHeight={320} /></div> : field.formType === 'TEXTAREA' ? <Textarea id={`wf-${field.fieldKey}`} aria-label={field.label} disabled={disabled} value={String(value ?? '')} onChange={(e) => change(e.currentTarget.value)} />
                                    : field.formType === 'DATE' ? <DatePickerDesktop aria-label={field.label} locale="zh" inputFormat="YYYY-MM-DD" initiallyOpened hideIcons withinPortal zIndex={1300} w="100%" h={24} disabled={disabled} value={value && dayjs(String(value)).isValid() ? dayjs(String(value)).toDate() : null} onChange={date => change(date ? dayjs(date).format('YYYY-MM-DD') : '')} />
                                    : <Input id={`wf-${field.fieldKey}`} aria-label={field.label} disabled={disabled} htmlType="text" value={String(value ?? '')} onChange={(e) => change(e.currentTarget.value)} />}

                    </WorkflowPropertyField>;
                })}
                {detail.isFinalStep && <WorkflowFiles workItem={workItem} detail={detail} url={url} refetch={async () => { await query.refetch(); }} />}
                {!formEditable && error && <p role="alert">{error}{editable && !detail.initialized && <button disabled={busy} onClick={() => void initialize()}>重新加载表单</button>}</p>}
                {externalConflicts.length > 0 && <p role="status">{externalConflicts.map(key => formFields.find(field => field.fieldKey === key)?.label || key).join('、')}已在需求详情更新，正在编辑或未保存的内容已保留。结束编辑后可刷新并选择保留的值。</p>}
                {conflicts.length > 0 && <div><p>以下字段与最新需求值冲突，请先选择处理方式再继续编辑：</p>{conflicts.map((c) => <p key={c.key}>{formFields.find((f) => f.fieldKey === c.key)?.label || c.key}：需求值 {String(c.currentValue)} / 草稿 {String(c.draftValue)}</p>)}<button disabled={busy} onClick={() => void act(() => refreshForm(true))}>保留草稿</button><button disabled={busy} onClick={() => void act(() => refreshForm(false))}>采用最新需求值</button></div>}
            </div>
            {editable && detail.initialized && <footer className="wf-result-foot">
                {(error || notice || !checkedRunId) && <p className="wf-footer-message" role={error ? 'alert' : 'status'}>{error || notice || '请先在对话中执行一次表单检查，再确认节点。'}</p>}
                <WorkflowRefreshButton disabled={busy || syncBusy || uncertain || conflicts.length > 0} onClick={() => void act(async () => { const version = await saveDraft(); await refreshForm(null, version); })} />
                <WorkflowConfirmButton stepId={detail.step.id} disabled={syncBusy || conflicts.length > 0} onClick={() => act(async () => {
                    const submitted = { ...valuesRef.current, ...liveValues() };
                    if (!pendingConfirm.current && !validate(submitted)) return;
                    if (!pendingConfirm.current) { const version = Object.entries(submitted).some(([key, value]) => !sameFormValue(value, detail.outputs[0]?.baseValues?.[key]) || !sameFormValue(value, loadedValues.current[key])) ? await save() : loadedDraft.current ?? draftVersion; pendingConfirm.current = { idempotencyKey: crypto.randomUUID(), expectedInstanceVersion: detail.instanceVersion, expectedStepVersion: detail.step.stateVersion, expectedInputRevision: detail.step.inputRevision, draftVersion: version }; }
                    try { await request.post(`${url}/confirm`, pendingConfirm.current, { skipErrorToast: true }); pendingConfirm.current = undefined; setUncertain(false); await query.refetch(); await onConfirmed(); }
                    catch (e) { const status = (e as { status?: number }).status; if (status && status < 500) { pendingConfirm.current = undefined; setUncertain(false); } else { setUncertain(true); } throw e; }
                })}>{uncertain ? '重试确认' : formActionLabel}</WorkflowConfirmButton>
            </footer>}
        </WorkflowResultPanel>

    </>;
}
