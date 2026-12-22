import { cursorImagePreview } from './cursorImagePreview';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { canCheckGatewayEnvironment, needsBrowserPermission, gatewayToolReadinessMessage } from '@/components/gateway-connection/connectionState';
import { useGatewayEnvironment } from '@/components/gateway-connection/useGatewayEnvironment';
import { GatewayEnvironmentNoticeView } from '@/components/gateway-connection/GatewayEnvironmentConnection';
import { WorkflowEnvironmentSpotlight } from './WorkflowEnvironmentSpotlight';
import { WorkflowTaskMetadata } from '../requirement-workflow/WorkflowTaskMetadata';
import { submitWithReceipt, uncertainSend } from './sendFeedback';
import { ConversationHistoryPanel } from './ConversationHistoryPanel';
import { useContext, type ReactNode } from 'react';
import { WorkflowConversationsContext } from '../requirement-workflow/WorkflowConversations';
import { WorkflowReferenceHistory } from './WorkflowReferenceHistory';
import { ConversationWelcome } from '@/components/execution-workspace/ConversationWelcome';
import { PanelFrame, PanelLayoutControls } from '@/components/execution-workspace/PanelLayout';
import { WorkflowReplyDocumentsContext } from './ChangedFiles';
import { useWorkflowResultRefresh } from './useWorkflowResultRefresh';
import { automaticWorkflowDocuments, withWorkflowMaterials, withoutWorkflowMaterials } from './workflowRequestContext';
import { ReplyPresentationContext } from './RunTimeline';
import { workflowReply } from '../requirement-workflow/replyPresentation';
import { checkWorkflowDocuments } from '../requirement-workflow/localDocuments';
import type { WorkflowNodeConfig } from '../requirement-workflow/runtimeApi';
import { ConversationPanel, type ConversationPanelHandle } from './ConversationPanel';
import { ExecutionResourceLoading } from './ExecutionResourceLoading';
import { createSessionRecovery } from './sessionRecovery';
import { ApprovalPanel } from './Permissions';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Unplug, BookOpen, FilePenLine, PanelsTopLeft, FileCode2, ListChecks, Blocks } from 'lucide-react';
import { ConversationArtifacts } from './ConversationArtifacts';
import { GitChanges } from './GitChanges';
import { PanelResizeHandle, useExecutionLayout } from './ExecutionLayout';
import { useSearchParams } from 'react-router-dom';
import { DraftImages, useImageDrafts } from './MessageImages';
import { RequestContextChips, selectionPayload, type HubItem } from './RequestContextPicker';
import { Button, Tabs, showNotification } from '@gate/gate-ui';
import { Dialog } from '@/ui';
import { MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES, MANAGEMENT_PRIMARY_TAB_SIZE } from '@/components/advanced-entity/managementListStyles';
import { GatewayConnectionDialog, WorkflowConnectionDialog } from '@/components/gateway-connection/GatewayConnectionDialog';
import { resolveLocalGatewayUrl, fetchLocalGateway, getGatewayUpgradeNotice, type GatewayStatusData } from '@/api/gatewayApi';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { SourceFilePanel, type FileRequest } from './SourceFilePanel';
import { resolveFileLink } from './fileLinks';
import { beginHtmlPreview } from './htmlPreview';
import { ConversationSession, openLocalSocket, terminal, type Message, type Snapshot } from './session';
import type { ApiRequestError } from '@/utils/request';
import { allPages, conversationAPI, createConversation, findSendReceipt, get, localGet, patchConversation, pickLocalDirectory, refreshGatewayCapabilities, LocalGatewayError, type Conversation, type GatewayStatus, type Workspace } from './api';
import './execution.css';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { conversationMemoryKey, executionPreferenceKey, readExecutionPreference, readConversationMemory, writeConversationMemory, useConversationDraft } from './conversationMemory';
import { suggestConversationTitle } from './conversationTitle';
import { useQueries } from '@tanstack/react-query';
import { cliProviders, cliStatusQuery } from '@/components/gateway-connection/cliStatusQuery';
import { environmentReadiness, needsGatewayUpgrade } from './readiness';
import { useTaskWorkspace } from './useTaskWorkspace';

const suggestions = [
    { title: '了解项目', text: '先了解这个工程，帮我梳理相关实现。', Icon: BookOpen },
    { title: '起草 PRD', text: '帮我整理这次需求的 PRD。', Icon: FilePenLine },
    { title: '生成 HTML 原型', text: '根据需求生成一个可交互的 HTML 原型。', Icon: PanelsTopLeft },
    { title: '检查代码改动', text: '检查现有代码改动，指出潜在问题和改进建议。', Icon: FileCode2 },
    { title: '设计测试用例', text: '根据需求整理主要使用场景和测试用例。', Icon: ListChecks },
    { title: '产品开发', text: '帮我将产品想法转为可运行的功能，先梳理目标和实现方案。', Icon: Blocks },
];
const empty: Snapshot = { messages: [], text: '', busy: false, status: '就绪', runs: [] };
const errorText = (error: unknown) => error instanceof Error ? error.message : '操作失败，请重试';

export interface WorkflowConversationScope { externalStart?: ReactNode; workItem?: import("@/types/requirementWorkflow").WorkItem; referenceDocuments?: import("../requirement-workflow/runtimeApi").DocumentMaterial[]; blockedReason?: string; documentURL?: string; replyDocuments?: import("../requirement-workflow/runtimeApi").DocumentMaterial[]; onOpenDocument?: (href: string, runID?: string) => boolean | void; upstreamDocuments?: import("../requirement-workflow/runtimeApi").DocumentMaterial[]; config?: WorkflowNodeConfig; stepId: string; inputRevision: number; stepVersion: number; editable: boolean; onChanged: () => void | Promise<void> }
type WorkspaceProps = { workflow?: WorkflowConversationScope; requirementID: string; workItemID: string; taskTitle: string; requirementNo: string; nodeID?: string; canUpload?: boolean; uploadDisabledReason?: string; controlsTarget?: HTMLElement | null };
export function ExecutionWorkspace(props: WorkspaceProps) {
    const userID = useCurrentUserStore((state) => state.user?.userId);
    const scope = userID ? encodeURIComponent(JSON.stringify(props.workflow ? [userID, props.requirementID, props.workItemID, props.workflow.stepId] : [userID, props.requirementID, props.workItemID])) : undefined;
    return <ExecutionWorkspaceContent key={scope ?? `${props.requirementID}:${props.workItemID}`} {...props} memoryScope={scope} preferenceKey={executionPreferenceKey(userID)} />;
}

function ExecutionWorkspaceContent({ requirementID, workItemID, taskTitle, nodeID, canUpload, uploadDisabledReason, memoryScope, preferenceKey, workflow, controlsTarget }: WorkspaceProps & { memoryScope?: string; preferenceKey?: string }) {
    const [params, setParams] = useSearchParams();
    const workflowChats = useContext(WorkflowConversationsContext);
    const selectionParam = workflow ? `workflow_conversation_${workflow.stepId}` : 'execution_conversation';
    const externalStart = workflow?.externalStart;
    const external = externalStart !== undefined;
    const selected = external ? '' : params.get(selectionParam) ?? '';
    const workflowFields = workflow ? { expected_workflow_input_revision: workflow.inputRevision, expected_workflow_step_version: workflow.stepVersion } : {};
    const matchesScope = (row: Conversation) => row.work_item_id === workItemID && (workflow ? row.workflow_step_id === workflow.stepId : !row.workflow_step_id);
    const [conversations, setConversations] = useState<Conversation[]>([]);
    const [persistedConversation, updateConversation] = useState<Conversation>();
    // Scoped to this mounted account/task. Never display another selection's snapshot.
    const conversationPanel = useRef<ConversationPanelHandle>(null);
    const viewCache = useRef(new Map<string, { conversation?: Conversation; snapshot?: Snapshot }>());
    const cached = viewCache.current.get(selected);
    const firstAttemptKey = conversationMemoryKey(memoryScope, '', 'first-send');
    const [firstAttempt, setFirstAttempt] = useState<Record<string, unknown> | undefined>(() => {
        const saved = external ? undefined : readConversationMemory<Record<string, unknown>>(firstAttemptKey);
        return saved && typeof saved.client_request_id === 'string' && typeof saved.initial_content === 'string' ? saved : undefined;
    });
    const blankConversation = (): Conversation => {
        const saved = readExecutionPreference(preferenceKey);
        const provider = saved?.provider ?? 'codex';
        const model = saved?.model;
        return { id: '', title: '新会话', provider, workspace_ref: null, last_model: typeof model === 'string' ? model : null, status: 'active' };
    };
    const [submission, setSubmission] = useState<{ selection: string; message: Message }>();
    const [draftSettings, setDraftSettings] = useState<Conversation>(() => ({ ...blankConversation(), ...(firstAttempt ? { provider: String(firstAttempt.provider), last_model: typeof firstAttempt.model === 'string' ? firstAttempt.model : null } : {}) }));
    const conversation = selected ? (persistedConversation?.id === selected ? persistedConversation : cached?.conversation) : draftSettings;
    const isCursor = conversation?.provider === 'cursor';
    const manualApprovalOnly = conversation?.provider === 'claude';
    const [manualSetupProvider, setSetupProvider] = useState('codex');
    const setupProvider = workflow ? conversation?.provider ?? 'codex' : manualSetupProvider;
    const firstSendLock = useRef(false);
    const currentSelection = useRef(selected);
    currentSelection.current = selected;
    // Archive/bind responses may arrive after navigation to a different conversation.
    const setConversation = (row?: Conversation) => {
        if (!row || row.id === currentSelection.current) {
            if (row) viewCache.current.set(row.id, { ...viewCache.current.get(row.id), conversation: row });
            updateConversation(row);
        }
    };
    const [liveState, updateState] = useState({ selection: selected, snapshot: empty });
    const baseState = liveState.selection === selected ? liveState.snapshot : cached?.snapshot ?? empty;
    const state = submission?.selection === selected ? { ...baseState, pendingSend: submission.message } : baseState;
    const setState = (snapshot: Snapshot) => {
        const id = currentSelection.current;
        const previous = viewCache.current.get(id);
        // Retain readable cached history if its background refresh fails.
        const next = snapshot.historyLoaded ? snapshot : { ...(previous?.snapshot ?? snapshot), status: snapshot.status, historyError: snapshot.historyError };
        if (id && next.historyLoaded) viewCache.current.set(id, { ...previous, snapshot: next });
        updateState({ selection: id, snapshot: next });
    };
    useWorkflowResultRefresh(workflow ? `${workflow.stepId}:${workflow.inputRevision}:${selected}` : '', state.runs, workflow?.onChanged);
    const draftMemory = useConversationDraft(memoryScope, selected, !selected || !!state.historyLoaded && !state.messages.length && !state.runs?.length, { key: preferenceKey, provider: conversation?.provider ?? undefined });
    const draft = draftMemory.text;
    const requestContext = draftMemory.context;
    const changeContext = draftMemory.setContext;
    // The persisted history, not component lifetime, decides whether automatic context was consumed.
    const materialReceiptKey = (id: string) => conversationMemoryKey(memoryScope, id, 'workflow-materials-sent');
    const firstWorkflowMessage = !selected || (!readConversationMemory<boolean>(materialReceiptKey(selected)) && Boolean(state.historyLoaded && !state.hasOlder && !state.messages.some(message => message.role === 'user') && !state.runs?.length));
    const automaticDocuments = firstWorkflowMessage ? automaticWorkflowDocuments(workflow?.upstreamDocuments) : [];
    const composerContext = withWorkflowMaterials(requestContext, automaticDocuments);
    const changeComposerContext = (choice: typeof requestContext) => changeContext(withoutWorkflowMaterials(choice));
    useEffect(() => {
        if (manualApprovalOnly && requestContext.permissionMode && requestContext.permissionMode !== 'ask') {
            changeContext({ ...requestContext, permissionMode: 'ask' });
        }
    }, [manualApprovalOnly, requestContext, changeContext]);
    const [loadedSelection, setLoadedSelection] = useState<string>();
    const [loadAttempt, retryHistory] = useState(0);
    const switching = !!selected && (liveState.selection !== selected || loadedSelection !== selected);
    const historyPending = !!selected && !state.historyLoaded && !state.historyError;
    const canShowHistory = !selected || !!state.historyLoaded;
    const [archived, setArchived] = useState(false);
    const [gateway, setGateway] = useState<GatewayStatus>();
    const [localStatus, setLocalStatus] = useState<GatewayStatusData>();
    const [upgradeOpen, setUpgradeOpen] = useState(false);
    const imageDraft = useImageDrafts(selected || 'draft', gateway?.gateway_id, memoryScope);
    const [environmentChecked, setEnvironmentChecked] = useState(false);
    const [environmentProbe, setEnvironmentProbe] = useState(0);
    const [environmentChecking, setEnvironmentChecking] = useState(false);
    const [statusError, setStatusError] = useState(false);
    const providerSelect = useRef<HTMLButtonElement>(null);
    const directories = useTaskWorkspace(memoryScope, gateway?.gateway_id, selected, conversation, environmentProbe, !external);
    const { workspace, missingExecutionAPI } = directories;
    const localOnline = external ? !!localStatus : directories.online;
    const pendingWorkspaceMemory = useRef(new Map<string, { ref: string; key: string }>());
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(true);
    const [mutating, setMutating] = useState(false);
    const [setupOpen, setSetupOpen] = useState(false);
    const [checkingCodex, setCheckingCodex] = useState(false);
    const capabilityCheck = useRef({ busy: false, revision: 0 });
    const [checkMessage, setCheckMessage] = useState('');
    const checkFeedbackRevision = useRef(0);
    // Invalidate old feedback before the child starts its automatic tool probe.
    useLayoutEffect(() => { checkFeedbackRevision.current++; setCheckMessage(''); }, [setupOpen, setupProvider]);
    const checkCodex = async (targetProvider = setupProvider) => {
        if (capabilityCheck.current.busy) return;
        capabilityCheck.current.busy = true; capabilityCheck.current.revision++;
        const feedbackRevision = checkFeedbackRevision.current;
        setCheckingCodex(true); setCheckMessage('');
        try {
            const result = await refreshGatewayCapabilities(targetProvider);
            if (!Array.isArray(result.provider_capabilities)) throw new Error('Codrive CLI 响应格式不兼容，请更新后重试');
            setGateway((current) => current ? { ...current, provider_capabilities: result.provider_capabilities } : current);
            if (feedbackRevision === checkFeedbackRevision.current) setCheckMessage(gatewayToolReadinessMessage(targetProvider, result.provider_capabilities.find(item => item.provider === targetProvider)));
        } catch (error) { if (feedbackRevision === checkFeedbackRevision.current) setCheckMessage(error instanceof LocalGatewayError && [404, 405].includes(error.status) ? '当前 Codrive CLI 不支持按工具检查，请更新 Codrive CLI 后重启再试' : '重新检测失败，请检查 Codrive CLI 连接与版本后重试'); }
        finally { capabilityCheck.current.busy = false; capabilityCheck.current.revision++; setCheckingCodex(false); }
    };
    const [directoryOpen, setDirectoryOpen] = useState(false);
    const [directory, setDirectory] = useState('');
    const [directoryPicking, setDirectoryPicking] = useState(false);
    const [directoryError, setDirectoryError] = useState('');
    const directoryPicker = useRef<AbortController | null>(null);
    useEffect(() => {
        setDirectoryError('');
        return () => { directoryPicker.current?.abort(); directoryPicker.current = null; setDirectoryPicking(false); };
    }, [directoryOpen, selected]);
    const chooseDirectory = async () => {
        if (directoryPicker.current || mutating) return;
        const controller = new AbortController();
        directoryPicker.current = controller;
        setDirectoryPicking(true); setDirectoryError('');
        try {
            const result = await pickLocalDirectory(controller.signal);
            if (!controller.signal.aborted && !result.cancelled) setDirectory(result.path);
        } catch (e) {
            if (!controller.signal.aborted) setDirectoryError(errorText(e));
        } finally {
            if (directoryPicker.current === controller) { directoryPicker.current = null; setDirectoryPicking(false); }
        }
    };

    const [fileToolbar, setFileToolbar] = useState<HTMLDivElement | null>(null);
    const layout = useExecutionLayout(!workflow, false);
    const { leftOpen: historyOpen, rightOpen: filesOpen, setLeftOpen: setHistoryOpen, setRightOpen: setFilesOpen } = layout;
    const resourcePanel = useRef<HTMLElement>(null);
    const resourceToggle = useRef<HTMLButtonElement>(null);
    const [resourceTab, setResourceTab] = useState<'artifacts' | 'changes' | 'files'>('artifacts');
    const [artifactsVisited, setArtifactsVisited] = useState('');
    const [changesVisited, setChangesVisited] = useState(false);
    const [draftArtifactKey, setDraftArtifactKey] = useState(() => `draft:${crypto.randomUUID()}`);
    const artifactDirectories = useRef(new Map<string, Workspace>());
    useEffect(() => { if (filesOpen && resourceTab === 'artifacts') setArtifactsVisited(selected || draftArtifactKey); }, [filesOpen, resourceTab, selected, draftArtifactKey]);
    const [fileWorkspace, setFileWorkspace] = useState<Workspace>();
    const [fileRequest, setFileRequest] = useState<FileRequest>();
    const fileGeneration = useRef(0);
    useEffect(() => { fileGeneration.current++; setFileWorkspace(undefined); setFileRequest(undefined); }, [selected, workspace?.workspace_ref]);
    useEffect(() => { if (filesOpen && workspace && !fileWorkspace) setFileWorkspace(workspace); }, [filesOpen, workspace, fileWorkspace]);
    const showSource = (directory: Workspace, path: string) => {
        setFileWorkspace(directory); setFileRequest({ path, requestID: ++fileGeneration.current }); setResourceTab('files'); setFilesOpen(true);
    };
    const openArtifact = async (directory: Workspace, path: string, preview = false) => {
        if (!preview) { showSource(directory, path); return; }
        let tab: ReturnType<typeof beginHtmlPreview> | undefined;
        try { tab = beginHtmlPreview(); const data = await localGet<{ content: string }>(`/files/content?${new URLSearchParams({ workspace_ref: directory.workspace_ref, path })}`); tab.show(data.content, path.split('/').pop() || path); }
        catch (e) { tab?.close(); setError(errorText(e)); }
    };
    const openFile = async (href: string, runID?: string, workspaceRef?: string, previewHTML = false, previewImage = false) => {
        if (workflow?.onOpenDocument && workflow.onOpenDocument(href, runID) !== false) return;
        const requestID = ++fileGeneration.current;
        let preview: ReturnType<typeof beginHtmlPreview> | undefined;
        try {
            if (previewHTML) preview = beginHtmlPreview();
            if (runID && !workspaceRef) throw new Error('尚未取得该轮工作目录记录，请展开执行过程重试；记录过期时请从文件目录手动打开。');
            const targetWorkspace = runID ? await localGet<Workspace>(`/workspaces/resolve?${new URLSearchParams({ run_id: runID, conversation_id: selected, workspace_ref: workspaceRef! })}`) : workspace;
            if (requestID !== fileGeneration.current) { preview?.close(); return; }
            if (!targetWorkspace) throw new Error('本机工作目录不可用，请检查 Gateway 连接');
            const target = resolveFileLink(href, targetWorkspace.path);
            if (previewImage) {
                const url = await cursorImagePreview(targetWorkspace.workspace_ref, target.path);
                if (requestID === fileGeneration.current) openPreviewModal({ url, fileName: target.path.split('/').pop(), kind: 'image' });
                return;
            }
            if (preview) {
                const data = await localGet<{ content: string }>(`/files/content?${new URLSearchParams({ workspace_ref: targetWorkspace.workspace_ref, path: target.path })}`);
                if (requestID !== fileGeneration.current) { preview.close(); return; }
                preview.show(data.content, target.path.split('/').pop() || target.path);
                return;
            }
            setFileWorkspace(targetWorkspace); setFileRequest({ ...target, requestID }); setResourceTab('files'); setFilesOpen(true);
        } catch (e) { preview?.close(); if (requestID === fileGeneration.current) setError(errorText(e)); }
    };
    useEffect(() => {
        const row = workflowChats?.rows.find(item => item.id === selected);
        if (row && persistedConversation?.id === row.id && row.status !== persistedConversation.status) setConversation({ ...persistedConversation, status: row.status });
    }, [workflowChats?.rows, selected, persistedConversation]);
    const session = useRef<ConversationSession>();
    const generation = useRef(0);
    const choose = (id: string) => { setParams((previous) => { const next = new URLSearchParams(previous); if (id) next.set(selectionParam, id); else next.delete(selectionParam); return next; }, { replace: true }); };
    const reloadList = async () => {
        const rows = await allPages<Conversation>(workflow ? `/conversations?workflow_step_id=${workflow.stepId}` : '/conversations');
        if (workflow) workflowChats?.refresh();
        setConversations(rows.filter(matchesScope));
    };
    useEffect(() => { if (external) { setLoading(false); return; } let disposed = false; setLoading(true); void allPages<Conversation>(workflow ? `/conversations?workflow_step_id=${workflow.stepId}` : '/conversations').then((rows) => { if (!disposed) setConversations(rows.filter(matchesScope)); if (!disposed && workflow && !selected) { const existing = rows.find(row => matchesScope(row) && row.status !== 'archived'); if (existing) choose(existing.id); } }).catch((e) => { if (!disposed) setError(errorText(e)); }).finally(() => { if (!disposed) setLoading(false); }); return () => { disposed = true; }; }, [workItemID, external]);
    useEffect(() => {
        let disposed = false;
        let probing = false;
        const probe = async () => {
            if (probing) return;
            probing = true;
            const revision = capabilityCheck.current.revision;
            try {
                const result = await fetchLocalGateway<GatewayStatusData>('http://127.0.0.1:18082', '/api/gateway/status');
                if (!disposed) setLocalStatus(result?.gateway_version ? result : undefined);
            } catch { if (!disposed) setLocalStatus(undefined); }
            try { const result = await get<GatewayStatus>('/local-gateway/status'); if (!disposed && !capabilityCheck.current.busy && revision === capabilityCheck.current.revision) { setGateway(result); setStatusError(false); } } catch { if (!disposed) setStatusError(true); }
            probing = false;
            if (!disposed) { setEnvironmentChecked(true); setEnvironmentChecking(false); }
        };
        void probe(); const timer = setupOpen || upgradeOpen ? undefined : setInterval(() => { void probe(); }, 5000);
        return () => { disposed = true; clearInterval(timer); };
    }, [environmentProbe, setupOpen, upgradeOpen]);
    useEffect(() => {
        const current = ++generation.current; session.current?.close(); session.current = undefined;
        updateState({ selection: selected, snapshot: viewCache.current.get(selected)?.snapshot ?? empty });
        setError(!selected && firstAttempt ? '上次首次发送结果尚未确认，请重试原消息。' : ''); setLoadedSelection(undefined);
        // Bound the in-memory history cache without persisting message bodies to disk.
        while (viewCache.current.size > 10) {
            const oldest = [...viewCache.current.keys()].find((id) => id !== selected)!;
            viewCache.current.delete(oldest);
        }
        if (!selected) return;
        void (viewCache.current.get(selected)?.conversation?.send_receipt ? Promise.resolve(viewCache.current.get(selected)!.conversation!) : get<Conversation>(`/conversations/${selected}`)).then((row) => {
            if (generation.current !== current) return;
            if ((workflow && row.workflow_step_id !== workflow.stepId) || (!workflow && !!row.workflow_step_id) || (row.work_item_id && row.work_item_id !== workItemID)) throw new Error('该会话不属于当前任务');
            setConversation({ ...row, send_receipt: undefined });
            const active = new ConversationSession(row.id, conversationAPI, openLocalSocket, (snapshot) => { if (generation.current === current && currentSelection.current === selected) { setState(snapshot); if (snapshot.historyLoaded) setLoadedSelection(selected); } }, viewCache.current.get(selected)?.snapshot, createSessionRecovery(conversationMemoryKey(memoryScope, row.id, 'recovery')));
            session.current = active; void active.load();
        }).catch((e: unknown) => {
            if (generation.current !== current || currentSelection.current !== selected) return;
            const failure = e as ApiRequestError | undefined;
            // Only the detail endpoint's explicit missing-conversation response clears a stale URL.
            // Empty lists, generic 404s and history/network/auth failures remain retryable errors.
            if (failure?.httpStatus === 404 && failure.executionCode === 'conversation_not_found') {
                viewCache.current.delete(selected);
                updateConversation(undefined);
                setConversations((rows) => rows.filter((row) => row.id !== selected));
                setParams((previous) => {
                    const next = new URLSearchParams(previous);
                    if (next.get(selectionParam) === selected) next.delete(selectionParam);
                    return next;
                }, { replace: true });
                return;
            }
            setState({ ...empty, historyError: true, status: errorText(e) });
        });
        return () => { generation.current++; session.current?.close(); };
    }, [selected, workItemID, loadAttempt]);
    useEffect(() => {
        const pending = pendingWorkspaceMemory.current.get(selected);
        if (!pending || !state.runs?.some((run) => run.started_at || run.status === 'running' || run.status === 'completed')) return;
        directories.remember(pending.ref, pending.key);
        pendingWorkspaceMemory.current.delete(selected);
    }, [selected, state.runs]);
    const applyDirectory = async () => {
        if (!conversation) return;
        const selection = directories.beginSelection();
        try {
            const binding = await localGet<Workspace>('/workspaces/bind', { path: directory });
            if (!selection.isCurrent()) return;
            if (selected) {
                const updated = await patchConversation(conversation.id, { workspace_ref: binding.workspace_ref });
                if (!selection.isCurrent()) return;
                setConversation(updated);
            }
            directories.accept(binding);
            setDirectoryOpen(false);
        } finally { selection.finish(); }
    };
    const perform = async (action: () => Promise<void>) => { if (mutating) return; setMutating(true); setError(''); try { await action(); } catch (e) { setError(errorText(e)); } finally { setMutating(false); } };
    const create = () => { if (firstSendLock.current || (selected && conversation?.id !== selected)) return; if (!writeConversationMemory(firstAttemptKey, null)) { setError('无法保存发送状态，请检查浏览器存储后重试。'); return; } directories.inherit(); draftMemory.setPermission('', readExecutionPreference(preferenceKey)?.permissionMode ?? 'ask'); setDraftArtifactKey(`draft:${crypto.randomUUID()}`); setFirstAttempt(undefined); setDraftSettings(blankConversation()); setState(empty); setError(''); setArchived(false); choose(''); };
    const remember = (provider: string, model: string, permissionMode = requestContext.permissionMode ?? 'ask') => {
        if (!writeConversationMemory(preferenceKey, { provider, model, permissionMode })) setError('浏览器无法保存执行偏好，下次进入时需重新选择。');
    };
    const patch = (values: { provider?: string; model?: string }) => perform(async () => {
        const targetProvider = values.provider ?? conversation?.provider ?? 'codex';
        const switchingProvider = values.provider !== undefined && values.provider !== conversation?.provider;
        const model = switchingProvider ? '' : values.model ?? conversation?.last_model ?? '';
        const payload = { ...values, model };
        const saved = () => {
            if (switchingProvider) draftMemory.setPermission(selected, 'ask');
            remember(targetProvider, model, switchingProvider ? 'ask' : requestContext.permissionMode ?? 'ask');
        };
        if (!selected) {
            setDraftSettings(value => ({ ...value, ...payload, last_model: model }));
            saved();
            return;
        }
        if (!conversation) return;
        const current = generation.current;
        const updated = await patchConversation(conversation.id, payload);
        if (generation.current === current) { setConversation(updated); saved(); }
        await reloadList();
    });
    const providers = ['codex', 'cursor', 'claude'].map((provider) => gateway?.provider_capabilities?.find((item) => item.provider === provider) ?? { provider, available: false, installed: false, models: [], permission_modes: undefined });
    const provider = providers.find((item) => item.provider === conversation?.provider);
    const gatewayEnvironment = useGatewayEnvironment();
    const blocked = needsBrowserPermission(gatewayEnvironment.permission);
    const canCheckEnvironment = canCheckGatewayEnvironment(localStatus, localOnline, gatewayEnvironment.permission, !!gatewayEnvironment.local);
    const environmentMismatch = canCheckEnvironment && gatewayEnvironment.mismatch;
    const upgradeRequired = !blocked && needsGatewayUpgrade(statusError ? undefined : gateway, localStatus, missingExecutionAPI);
    const upgradeNotice = getGatewayUpgradeNotice(localStatus)?.replace(/\bGateway\b/g, 'Codrive CLI');
    // Account binding is independent of local directory probing, which can be blocked by a stale selection.
    const readinessChecked = environmentChecked && (external || !gateway?.gateway_id || directories.connectionChecked);
    const selectedCLI = cliProviders.find(id => id === conversation?.provider);
    const userID = useCurrentUserStore(state => state.user?.userId);
    const probeSelectedCLI = Boolean(!external && !blocked && conversation?.status !== 'archived' && selectedCLI && gateway?.online && localOnline && !statusError && !upgradeRequired && !environmentMismatch);
    // Subscribe to the dialog's per-tool results. Only the selected CLI starts a probe here.
    const cliQueries = useQueries({ queries: cliProviders.map(id => ({
        ...cliStatusQuery(id, resolveLocalGatewayUrl(), userID),
        enabled: probeSelectedCLI && id === selectedCLI,
        staleTime: 30_000,
    })) });
    const cliStatus = cliQueries[cliProviders.indexOf(selectedCLI ?? 'codex')];
    const nativeTools = probeSelectedCLI ? cliQueries.flatMap(query => query.data && !query.isError ? [query.data] : []) : [];
    const environment = environmentReadiness(gateway, readinessChecked, statusError, localOnline, upgradeRequired, conversation?.provider ?? 'codex', probeSelectedCLI && !cliStatus.isError ? cliStatus.data : undefined, gatewayEnvironment.permission, !external);
    // The platform keeps one active binding per account. Presence is separate:
    // an offline device with the same ID still owns its historical conversations.
    const bindingExpired = !!selected && !!conversation?.gateway_id && environmentChecked && !statusError && !!gateway && conversation.gateway_id !== gateway.gateway_id;
    const showReadinessNotice = blocked || !environmentMismatch && (readinessChecked || statusError) && !environment.ready;
    const setupNoticeActionable = upgradeRequired || Boolean(environmentMismatch && gatewayEnvironment.binding)
        || (showReadinessNotice && !checkingCodex && (environmentChecked || statusError));
    const ready = !environmentMismatch && !bindingExpired && environment.ready && directories.ready && Boolean(provider) && !checkingCodex && !switching;
    const composerPending = switching || !environmentChecked || !directories.connectionChecked || (!directories.checked && !directories.unavailable) || checkingCodex;
    const workflowHasEnvironmentNotice = workflow && (showReadinessNotice || upgradeRequired || (environmentMismatch && gatewayEnvironment.binding));
    const composerAction = blocked ? environment.action : upgradeRequired ? '更新 Codrive CLI' : environmentMismatch ? '授权连接' : composerPending ? '' : directories.unavailable ? '重新选择工作目录' : !environment.ready ? environment.action : !directories.ready ? '正在确认工作目录' : selected && !conversation ? '加载会话中' : !provider ? selected ? '新建会话选择客户端' : '请选择可用执行工具' : '';
    const prepare = () => { if (blocked) { setSetupOpen(true); return; } if (upgradeRequired) { setUpgradeOpen(true); return; } if (environmentMismatch) { setSetupOpen(true); return; } setSetupProvider(conversation?.provider ?? 'codex'); setCheckMessage(''); if (environment.action === '配置环境' || environment.action === '检查安装') setSetupOpen(true); else if (directories.unavailable) { setDirectory(''); setDirectoryOpen(true); } else if (environment.action === '更新 Codrive CLI') setUpgradeOpen(true); else if (environment.action === '检查 Cursor') { setSetupProvider('cursor'); setCheckMessage(''); setSetupOpen(true); } else if (environment.action === '检查 Codex') { setSetupProvider('codex'); setCheckMessage(''); setSetupOpen(true); } else if (!environment.ready) setSetupOpen(true); else if (selected && !provider) create(); else providerSelect.current?.focus(); };
    const active = switching ? undefined : state.runs?.find((run) => !terminal(run.status) && run.status !== 'queued');
    const queue = state.runs?.filter((run) => run.status === 'queued') ?? [];
    const locked = Boolean(switching || active || queue.length || mutating || (!selected && firstAttempt) || conversation?.status === 'archived');
    const canChooseProvider = !locked && !conversation?.provider_locked_at && (!selected || Boolean(workflow?.editable && conversation && state.historyLoaded && !state.messages.length && !state.runs?.length));
    const editDraft = (value: string) => { if (mutating || (!selected && firstAttempt)) return; if (submission?.message.delivery === 'failed') setSubmission(undefined); draftMemory.setText(value); };
    const send = async () => {
        if (workflow && !workflow.editable) return;
        if (workflow?.blockedReason) { setError(workflow.blockedReason); return; }
        if (!ready || (!firstAttempt && !draft.trim() && !imageDraft.references.length) || imageDraft.blocked || state.sending || mutating || firstSendLock.current || conversation?.status === 'archived') return;
        if (isCursor && imageDraft.images.length) { setError('Cursor 暂不支持图片，请移除后重试。'); return; }
        if (isCursor && requestContext.permissionMode && requestContext.permissionMode !== 'ask' && !provider?.permission_modes?.includes(requestContext.permissionMode)) { setError('请更新 Cursor CLI 与 Gateway 后使用所选权限。'); return; }
        const preview: Message['content_meta'] = { selection: selectionPayload(requestContext), images: imageDraft.references,
            agent: requestContext.agent ?? requestContext.configuredResources?.agent,
            skills: [...new Map([...requestContext.skills, ...(requestContext.agent?.skills ?? []), ...(requestContext.configuredResources?.skills ?? [])].map(s => [s.id, s])).values()], materials: requestContext.materials };
        const submissionGeneration = generation.current;
        const pending: Message = { id: `pending:${String(firstAttempt?.client_request_id ?? crypto.randomUUID())}`, role: 'user', content: String(firstAttempt?.initial_content ?? draft), content_meta: preview, delivery: 'sending', deliveryStartedAt: Date.now() };
        const showPending = (message: Message) => { if (submissionGeneration === generation.current) setSubmission({ selection: selected, message }); };
        showPending(pending); conversationPanel.current?.jumpToLatest();
        const sendSelection = { ...selectionPayload(requestContext), ...(workflow ? workflowFields : {}), ...(imageDraft.references.length ? { images: imageDraft.references } : {}) };
        if (automaticDocuments.some((m) => m.sourceType === 'LOCAL_FILE') && !firstAttempt) {
            const checkedGeneration = generation.current;
            firstSendLock.current = true; setMutating(true);
            try { if (!session.current?.hasPendingSend(draft, sendSelection)) await checkWorkflowDocuments(automaticDocuments); if (generation.current !== checkedGeneration) return; }
            catch (e) { showPending({ ...pending, delivery: 'failed', deliveryError: errorText(e) }); return; }
            finally { firstSendLock.current = false; setMutating(false); }
        }
        const sentImageKeys = imageDraft.images.map((item) => item.key);
        if (!selected) {
            firstSendLock.current = true; setMutating(true); setError('');
            const current = generation.current;
            const attempt = firstAttempt ?? { ...selectionPayload(requestContext), ...(workflow ? workflowFields : {}), ...(imageDraft.references.length ? { images: imageDraft.references } : {}), ...(workflow ? { workflow_step_id: workflow.stepId } : {}), requirement_id: requirementID, work_item_id: workItemID, provider: draftSettings.provider, model: draftSettings.last_model, workspace_ref: workspace!.workspace_ref, initial_content: draft, client_request_id: crypto.randomUUID() };
            setFirstAttempt(attempt);
            try {
                if (!writeConversationMemory(firstAttemptKey, attempt)) throw new Error('无法保存发送状态，请检查浏览器存储后重试。');
                const row = await submitWithReceipt(() => createConversation(attempt), async () => {
                    const receipt = await findSendReceipt(String(attempt.client_request_id));
                    return receipt && matchesScope(receipt) ? receipt : undefined;
                }, () => showPending({ ...pending, delivery: 'checking' }), !!firstAttempt);
                workflow?.onChanged();
                if (current !== generation.current) return;
                if (row.send_receipt) {
                    const { message, run } = row.send_receipt;
                    viewCache.current.set(row.id, { conversation: row, snapshot: { ...empty, historyLoaded: true, messages: [message], runs: [run], status: '已发送，等待启动' } });
                }
                const artifactDirectory = artifactDirectories.current.get(draftArtifactKey);
                if (artifactDirectory) {
                    void localGet('/artifacts/directory', { conversation_id: row.id, workspace_ref: workspace?.workspace_ref, path: artifactDirectory.path }).catch(() => showNotification({ type: 'warning', message: '消息已发送，但产物目录未保存，请在会话产物中重新选择目录。' }));
                }
                if (directories.memoryKey && typeof attempt.workspace_ref === 'string') pendingWorkspaceMemory.current.set(row.id, { ref: attempt.workspace_ref, key: directories.memoryKey });
                draftMemory.setPermission(row.id, attempt.permission_mode === 'full' || attempt.permission_mode === 'auto' ? attempt.permission_mode : 'ask');
                if (!writeConversationMemory(firstAttemptKey, null)) throw new Error('请求已受理，但确认状态未能保存；重试不会重复执行。');
                if (workflow) writeConversationMemory(materialReceiptKey(row.id), true);
                draftMemory.clear(''); setFirstAttempt(undefined);
                imageDraft.clear('draft', sentImageKeys);
                setSubmission(undefined); setConversations((rows) => [row, ...rows.filter((item) => item.id !== row.id)]); choose(row.id);
                void suggestConversationTitle(row, String(attempt.initial_content ?? '')).then((updated) => {
                    const merge = (item: Conversation) => item.id === row.id && item.title === '新会话' && item.state_version === 1 ? { ...item, title: updated.title, state_version: updated.state_version } : item;
                    setConversations((rows) => rows.map(merge));
                    updateConversation((item) => item ? merge(item) : item);
                }).catch(() => { /* Title failure must not retry an already accepted message. */ });
             } catch (e) {
                if (current === generation.current) {
                    const status = (e as { httpStatus?: number; status?: number }).httpStatus ?? (e as { status?: number }).status;
                    // A received 4xx rejected this transaction. Unknown outcomes must keep the original key.
                    if (status && status >= 400 && status < 500 && status !== 408) {
                        try { await workflow?.onChanged(); } catch { /* A failed refresh must not discard the editable draft. */ }
                        if (current === generation.current && writeConversationMemory(firstAttemptKey, null)) setFirstAttempt(undefined);
                    }
                    if (current === generation.current) {
                        showPending({ ...pending, delivery: uncertainSend(e) ? 'unknown' : 'failed', deliveryError: errorText(e) });
                        setError('');
                    }
                }
            }
            finally { firstSendLock.current = false; setMutating(false); }
            return;
        }
        if (!session.current) { setSubmission(undefined); return; }
        setSubmission(undefined);
        const id = selected; const content = draft;
        conversationPanel.current?.jumpToLatest();
        if (await session.current.send(content, sendSelection, preview)) {
            if (workflow) writeConversationMemory(materialReceiptKey(id), true);
            if (conversation && !state.messages.length && !state.runs?.length) {
                void suggestConversationTitle(conversation, content).then(() => reloadList()).catch(() => {});
            }
            imageDraft.clear(id, sentImageKeys);
            draftMemory.clearSent(id, { text: content, context: requestContext });
            if (workflow && currentSelection.current === id) changeContext({ ...requestContext, materials: [], configuredResources: undefined, excludedWorkflowAgentIDs: undefined, excludedWorkflowSkillIDs: undefined });
            await reloadList(); workflow?.onChanged();
        }
    };
    const [loadingWorkflowContext, setLoadingWorkflowContext] = useState(false);
    const [preparedWorkflow, setPreparedWorkflow] = useState('');
    const workflowPreparationKey = workflow ? `${workflow.stepId}:${workflow.inputRevision}:${selected}` : '';
    const latestDraft = useRef(draft); latestDraft.current = draft;
    const prepareWorkflowDraft = async () => {
        if (workflow?.blockedReason) { setError(workflow.blockedReason); return; }
        const config = workflow?.config;
        if (!config || loadingWorkflowContext) return;
        const selection = selected;
        const preparationGeneration = generation.current;
        setLoadingWorkflowContext(true); setError('');
        try {
            const configuredAgents = config.capabilities?.agents ?? (config.agentId ? [{ id: config.agentId, sourceAgentId: config.agentId, name: '' }] : []);
            // The page config can predate an AgentHub update; resolve library bindings at the user's click.
            const agents = await Promise.all(configuredAgents.map(async (agent) => {
                if (!agent.sourceAgentId) return agent;
                const current = await get<{ skills: HubItem[] }>(`/agents/${encodeURIComponent(agent.sourceAgentId)}/context`);
                return { ...agent, capabilities: { skills: current.skills.map(skill => ({ skillId: skill.id })) } };
            }));
            const skills = config.capabilities?.skills ?? (config.skillIds || []).map((skillId) => ({ skillId }));
            const ids = [...new Set([...skills.map((s) => s.skillId), ...agents.flatMap((a) => a.capabilities?.skills?.map((s) => s.skillId) || [])])];
            const catalog = ids.length ? await get<{ list: HubItem[] }>('/skills') : { list: [] };
            const agentCatalog = agents.some((a) => !a.name) ? await get<{ list: HubItem[] }>('/agents') : { list: [] };
            if (currentSelection.current !== selection || generation.current !== preparationGeneration) return;
            const contextSkills = ids.map((id) => ({ ...(catalog.list.find((s) => s.id === id) || { id, name: id }), inlineOffset: 0 }));
            changeContext({ ...requestContext, excludedWorkflowAgentIDs: undefined, excludedWorkflowSkillIDs: undefined, configuredResources: { skills: contextSkills, agentIDs: agents.map(agent => agent.id), directSkillIDs: skills.map(skill => skill.skillId), agent: agents.length ? { id: agents[0].id, name: agents.map((a) => a.name || agentCatalog.list.find((item) => item.id === a.id)?.name || a.id).join('、') } : undefined } });
            const instruction = (config.type === 'human-check' ? config.checkInstruction : config.instruction) || '';
            const currentDraft = latestDraft.current;
            editDraft(!instruction || currentDraft.startsWith(instruction) ? currentDraft : currentDraft.trim() ? `${instruction}\n\n${currentDraft}` : instruction);
            setPreparedWorkflow(workflowPreparationKey);
        } catch (e) { if (currentSelection.current === selection && generation.current === preparationGeneration) setError(errorText(e)); }
        finally { setLoadingWorkflowContext(false); }
    };
    const ConnectionDialog = workflow ? WorkflowConnectionDialog : GatewayConnectionDialog;
    const reprocess = workflow && !workflow.editable ? workflowChats?.reprocess : undefined;
    const reprocessButton = reprocess && <button type="button" className="wf-primary wf-start-processing" onClick={reprocess.open}>重新处理此节点</button>;
    const workflowStartButton = workflow?.editable && preparedWorkflow !== workflowPreparationKey && !state.messages.length && !state.runs?.length && <button type="button" className="wf-primary wf-start-processing" disabled={!workflow.editable || loadingWorkflowContext || mutating || !!state.sending || (!selected && !!firstAttempt)} onClick={() => void prepareWorkflowDraft()}>开始处理</button>;
    const leftControl = { label: '会话列表', open: historyOpen, onToggle: () => setHistoryOpen(!historyOpen) };
    const rightControl = { label: '文件面板', open: filesOpen, onToggle: () => setFilesOpen(!filesOpen), buttonRef: resourceToggle };
    return <PanelFrame ref={layout.ref} className="cli-execution" compact={layout.compact} bottom={!workflow ? layout.bottom : undefined} aria-label="本地 CLI 执行">
        {!workflow && <PanelLayoutControls target={controlsTarget} left={leftControl} right={rightControl} />}
        {!workflow && <aside className="cli-history" data-bottom-panel={layout.bottom === 'left' || undefined} hidden={!historyOpen} style={{ width: layout.bottom === 'left' ? '100%' : layout.history }}>
            {layout.bottom !== 'left' && <PanelResizeHandle label="调整会话列表宽度" edge="end" width={layout.history} min={layout.historyMin} max={layout.historyMax} onChange={layout.setHistory} />}
            <ConversationHistoryPanel rows={conversations.filter(row => row.work_item_id === workItemID)} selected={selected} loading={loading} disabled={mutating} archived={archived} onArchiveView={setArchived} onCreate={mutating || !workItemID || (!!selected && conversation?.id !== selected) ? undefined : create} onSelect={choose} running={row => row.id === selected && (!!active || queue.length > 0)} onChanged={async updated => { setConversation(updated); await reloadList(); }} />
        </aside>}
        <WorkflowReplyDocumentsContext.Provider value={workflow?.replyDocuments || []}>
        <ReplyPresentationContext.Provider value={workflow ? (text, runID) => workflowReply(text, runID, workflow.replyDocuments) : (text) => text}>
        <ConversationPanel ref={conversationPanel} selection={selected} readingKey={conversationMemoryKey(memoryScope, selected, 'reading')}
            state={state} onRetrySend={firstAttempt || session.current?.hasPendingSend(draft, { ...selectionPayload(requestContext), ...(workflow ? workflowFields : {}), ...(imageDraft.references.length ? { images: imageDraft.references } : {}) }) ? () => void send() : undefined} historyReady={canShowHistory} historyPending={historyPending} refreshing={switching}
            loadOlder={() => { void session.current?.loadOlder(); }}
            onRetryHistory={() => retryHistory((value) => value + 1)}
            onCheck={() => { setEnvironmentProbe((value) => value + 1); retryHistory((value) => value + 1); }}
            onOpenFile={openFile} onCancel={(run) => perform(async () => { await session.current?.cancel(run.id); })}
            header={<>
            {workflow?.workItem && <WorkflowTaskMetadata workItem={workflow.workItem} />}
            {reprocess && (state.messages.length > 0 || !!state.runs?.length) && <div className="cli-connection"><span>{reprocess.description}</span>{reprocessButton}</div>}
            {error && <div role="alert" className="cli-error">{error}{!selected && firstAttempt ? <><span>{workflow ? '发送结果尚未确认，请重试原消息确认结果。' : '请重试原消息确认结果；如需重新编辑，可点击新建会话。'}</span><button disabled={mutating} onClick={() => void send()}>重试发送</button></> : <button onClick={() => { setError(''); void reloadList().catch((e) => setError(errorText(e))); }}>重试列表</button>}</div>}
            </>}
            empty={external ? externalStart : workflow ? <ConversationWelcome title={workflow.config?.name || taskTitle} description={workflow.editable ? (preparedWorkflow === workflowPreparationKey ? "提示词和能力已加载到输入框，确认后发送。" : "点击开始处理，将本步骤提示词和能力加载到输入框，确认后发送。") : reprocess?.description ?? "当前步骤只读，可查看已有对话和右侧内容。"}>{reprocessButton ?? workflowStartButton}</ConversationWelcome> : <ConversationWelcome title="你想从哪里开始？" description="写文档、做原型、改代码，从一个想法开始。"><div className="cli-starters">{suggestions.map(({ title, text, Icon: SuggestionIcon }) => <button key={title} onClick={() => editDraft(text)}><SuggestionIcon size={16} strokeWidth={1.5} aria-hidden /><span>{title}</span></button>)}</div></ConversationWelcome>}
            composerUnavailable={bindingExpired ? <section className="cli-binding-expired" role="status" aria-label="会话绑定已失效">
                    <Unplug size={20} aria-hidden />
                    <strong>此会话的本机连接已失效</strong>
                    <p>此会话关联的 Codrive CLI 已不再绑定当前账号。历史记录仍可查看，请新建会话继续。</p>
                    <Button className="cli-primary" type="primary" size="sm" disabled={mutating || conversation?.id !== selected || !workItemID} onClick={workflow ? () => workflowChats?.start(workflow.stepId) : create}>新建会话</Button>
                </section> : undefined}
            composerBefore={<>
                <ApprovalPanel runID={gateway?.supports_permissions && active?.status !== 'stopping' && !state.stopPending && !state.localFinished ? active?.id : undefined} />
                {directories.saveFailed && <p className="cli-local-error" role="status">浏览器无法记住工作目录，下次进入任务时需重新选择。</p>}
                {draftMemory.saveFailed && <p className="cli-local-error" role="status">浏览器无法保存草稿，刷新前请复制未发送内容。</p>}
                {canShowHistory && !switching && !state.status.startsWith('执行结束：') && /失败|无法|中断|未连接/.test(state.status) && <p className="cli-local-error" role="alert">{state.status}</p>}
                {canShowHistory && !switching && /正在请求停止|停止请求已确认|停止请求未确认/.test(state.status) && <p role="status">{state.status}</p>}
                <WorkflowEnvironmentSpotlight key={workflow?.stepId} active={Boolean(workflow && conversation?.status !== 'archived' && !setupOpen && !upgradeOpen && !directoryOpen && setupNoticeActionable)}>
                    {upgradeRequired || (environment.ready && (external || directories.ready) && !environmentMismatch && !bindingExpired && upgradeNotice) ? <div className="cli-connection"><span>{upgradeRequired ? '当前 Codrive CLI 版本不支持本地会话执行，请先更新。更新将保留已有配置和绑定，无需卸载。' : upgradeNotice}</span><button className="cli-primary" onClick={() => setUpgradeOpen(true)}>更新 Codrive CLI</button></div> : <>
                        {environmentMismatch && <GatewayEnvironmentNoticeView inline control={gatewayEnvironment} onOpen={() => setSetupOpen(true)} />}
                        {showReadinessNotice && <div className="cli-connection"><span>{environment.message}</span><button className="cli-primary" disabled={!blocked && (checkingCodex || (!environmentChecked && !statusError))} onClick={prepare}>{!blocked && checkingCodex ? '检测中…' : environment.action}</button></div>}
                    </>}
                </WorkflowEnvironmentSpotlight>
                {active?.status === 'running_unconfirmed' && !state.localFinished && <p role="status">执行状态待确认；不会自动重新执行。</p>}
                {!upgradeRequired && !environmentMismatch && gateway?.online && environment.ready && directories.unavailable && <p className="cli-local-error" role="status">原工作目录不可用，请重新选择</p>}
            </>}
            queue={selected && !switching ? {
                provider: conversation?.provider ?? 'codex', runs: state.runs ?? [], messages: state.messages, paused: !!state.queuePaused, workItemID,
                workflowStepID: workflow?.stepId,
                disabled: mutating || conversation?.status === 'archived',
                onPause: async (paused) => { await session.current?.pause(paused); },
                onCancel: async (id) => { await session.current?.cancel(id); },
                onSave: async (id, version, content, selection) => { if (workflow?.blockedReason) throw new Error(workflow.blockedReason); await session.current?.edit(id, version, content, workflow ? { ...selection, ...workflowFields } : selection); workflow?.onChanged(); },
            } : undefined}
            composer={external ? undefined : {
                directory: {
                    label: workspace?.display_name ?? (directories.unavailable ? '目录不可用' : !directories.checked ? '—' : '本机默认目录'),
                    tooltip: directories.inherited ? '已沿用上一会话的工作目录' : workspace?.path,
                    tooltipOpened: directoryOpen || !workspace ? false : directories.inherited ? true : undefined,
                    disabled: locked || (!!selected && !conversation),
                    onChoose: () => { setDirectory(workspace?.path ?? ''); setDirectoryOpen(true); },
                    popup: {
                        open: directoryOpen,
                        onOpenChange: (open) => { if (open) setDirectory(workspace?.path ?? ''); setDirectoryOpen(open); },
                        content: <div className="cli-directory-panel">
                            <strong>选择工作目录</strong>
                            <input className="cli-path-input cli-path-picker" aria-label="选择本机工作目录" aria-haspopup="dialog" aria-busy={directoryPicking} readOnly disabled={mutating || directoryPicking} value={directory} placeholder="点击选择工作目录" onClick={() => void chooseDirectory()} onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); void chooseDirectory(); } }} />{directoryError && <p role="alert">{directoryError}</p>}
                            <div className="cli-action-group cli-dialog-actions"><Button type="secondary" className="cli-directory-action" onClick={() => setDirectoryOpen(false)}>取消</Button><Button type="primary" className="cli-directory-action" disabled={mutating || directoryPicking || !directory.startsWith('/')} onClick={() => perform(applyDirectory)}>确认</Button></div>
                        </div>,
                    },
                },
                client: {
                    triggerRef: providerSelect, value: conversation?.provider ?? '', capabilities: gateway?.provider_capabilities, nativeTools,
                    warning: showReadinessNotice ? environment.toolWarning : undefined,
                    disabled: !canChooseProvider,
                    disabledReason: selected ? '已有对话，无法切换客户端。请新建会话后选择。' : '当前状态无法切换客户端，请稍后重试。',
                    model: conversation?.last_model ?? '', onSelect: (provider) => {
                        if (!canChooseProvider || conversation?.provider === provider) return;
                        if (provider === 'cursor' && imageDraft.images.length) { setError('Cursor 暂不支持图片。请先移除已选内容，或新建会话。'); return; }
                        void patch({ provider });
                    },
                },
                resources: { workflowStepID: workflow?.stepId, workItemID, value: composerContext, provider: conversation?.provider ?? 'codex', disabled: !!workflow && !workflow.editable || mutating || !!state.sending || (!selected && !!firstAttempt) || conversation?.status === 'archived', onChange: changeComposerContext },
                resourceActions: workflow && <WorkflowReferenceHistory messages={state.messages} workItemID={workItemID} stepID={workflow.stepId} documentURL={workflow.documentURL} documents={workflow.referenceDocuments} />,
                permission: { value: requestContext.permissionMode, onChange: (mode) => { draftMemory.choosePermission(mode); remember(conversation?.provider ?? 'codex', conversation?.last_model ?? '', mode); }, disabled: mutating || state.sending || (!selected && !!firstAttempt) || conversation?.status === 'archived', provider: conversation?.provider ?? 'codex', supportsAuto: isCursor ? provider?.permission_modes?.includes('auto') : !manualApprovalOnly && gateway?.supports_auto_review, supportsFull: isCursor ? provider?.permission_modes?.includes('full') ?? false : !manualApprovalOnly, needsUpgrade: !gateway?.supports_permissions },
                model: { models: provider?.models, value: conversation?.last_model ?? '', disabled: locked || (!!selected && !conversation), onChange: (model) => patch({ model }) },
                status: conversation?.status === 'archived' ? '会话已归档，恢复后可继续' : workflow && !workflow.editable ? '当前节点只读' : '',
                input: {
                    resourceShortcuts: true, workflowStepID: workflow?.stepId, workItemID, scope: selected || 'draft', context: composerContext, onContextChange: changeComposerContext,
                    'aria-label': '消息', placeholder: isCursor ? '随心输入' : '随心输入，也可粘贴图片', value: draft, onChange: editDraft,
                    disabled: (workflow && !workflow.editable) || !environment.ready || mutating || (!selected && !!firstAttempt) || conversation?.status === 'archived',
                    onPaste: (e) => {
                        const images = Array.from(e.clipboardData!.items).filter((item) => item.kind === 'file' && item.type.startsWith('image/')).flatMap((item) => { const file = item.getAsFile(); return file ? [file] : []; });
                        if (!images.length) return;
                        e.preventDefault(); if (state.sending) return;
                        if (isCursor) { setError('Cursor 暂不支持图片，请切换到 Codex。'); return; }
                        imageDraft.add(images);
                    },
                },
                beforeInput: <>
                    <DraftImages images={imageDraft.images} disabled={mutating || !!state.sending || (!selected && !!firstAttempt)} onRemove={imageDraft.remove} />
                    {imageDraft.error && <p role="alert">{imageDraft.error}</p>}
                    <div className="cli-composer-resources">
                        {<RequestContextChips inlineSkills workflowStepID={workflow?.stepId} workItemID={workItemID} value={composerContext} disabled={!!workflow && !workflow.editable || mutating || !!state.sending || (!selected && !!firstAttempt) || conversation?.status === 'archived'} onChange={changeComposerContext} />}
                    </div>
                </>,
                active: !!active, pending: composerPending, sending: !!state.sending || mutating,
                sendDisabled: (workflow && !workflow.editable) || !ready || (!draft.trim() && !imageDraft.references.length) || imageDraft.blocked || mutating || !!state.sending || conversation?.status === 'archived',
                onSend: () => { void send(); }, onStop: () => { void session.current?.stop(); },
                action: composerAction && !workflowHasEnvironmentNotice ? <button type="button" className="cli-primary" disabled={mutating || (!blocked && (checkingCodex || (!environmentChecked && !statusError) || (environment.ready && !directories.ready && !directories.unavailable) || (environment.ready && !!selected && !conversation)))} onClick={prepare}>{composerAction}</button> : undefined,
            }}
        />
        </ReplyPresentationContext.Provider>
        </WorkflowReplyDocumentsContext.Provider>
        {!workflow && <aside ref={resourcePanel} className="cli-resource-panel" hidden={!filesOpen} data-bottom-panel={layout.bottom === 'right' || undefined} onKeyDown={event => { if (layout.bottom === 'right' && event.key === 'Escape' && !event.defaultPrevented) { event.stopPropagation(); setFilesOpen(false); resourceToggle.current?.focus(); } }} aria-label="会话资源" style={{ width: layout.bottom === 'right' ? '100%' : layout.resources }}>
            {layout.bottom !== 'right' && <PanelResizeHandle label="调整资源面板宽度" edge="start" width={layout.resources} min={layout.resourcesMin} max={layout.resourcesMax} onChange={layout.setResources} />}
            <div className="cli-resource-tabs">
                <Tabs type="primary" size={MANAGEMENT_PRIMARY_TAB_SIZE} removeTabsPx removeAnimation classNames={MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES} value={resourceTab} onChange={(id) => {
                    if (id !== 'artifacts' && id !== 'changes' && id !== 'files') return;
                    setResourceTab(id);
                    if (id === 'changes') setChangesVisited(true);
                }}>
                    <Tabs.List aria-label="资源类型">{([['artifacts', '产物'], ['changes', '改动'], ['files', '目录']] as const).map(([id, label]) => <Tabs.Tab key={id} value={id}>{label}</Tabs.Tab>)}</Tabs.List>
                </Tabs>
                <div className="cli-file-toolbar" ref={setFileToolbar} hidden={resourceTab !== 'files'} />
            </div>
            {!workspace ? <div className="cli-resource-content">
                {!directories.checked && !(selected && !conversation && state.historyError)
                    ? <ExecutionResourceLoading kind={resourceTab === 'changes' ? 'changes' : 'tree'} label="正在加载工作目录" />
                    : selected && !conversation && state.historyError
                        ? <p role="alert">会话信息加载失败，请重新加载会话后查看资源。</p>
                        : <div role="alert"><p>本机目录暂不可用，请检查 Gateway 连接；历史对话仍可查看。</p><button type="button" onClick={() => setEnvironmentProbe((value) => value + 1)}>重新加载工作目录</button></div>}
            </div> : <>
                <div className="cli-resource-body" hidden={resourceTab !== 'artifacts'}>{artifactsVisited === (selected || draftArtifactKey) && <ConversationArtifacts key={selected || draftArtifactKey} conversationID={selected || draftArtifactKey} workspace={workspace} state={state} gatewayID={gateway?.gateway_id} context={{ requirementID, workItemID, taskTitle, nodeID, canUpload: canUpload && !!conversation?.work_item_id, disabledReason: !conversation?.work_item_id ? '首次发送并关联当前任务后可上传；历史未关联会话不支持上传到此任务。' : uploadDisabledReason }} onDirectory={(dir) => artifactDirectories.current.set(selected || draftArtifactKey, dir)} onOpen={openArtifact} />}</div>
                <div className="cli-resource-body" hidden={resourceTab !== 'changes'}>{changesVisited && directories.ready && <GitChanges key={selected} workspace={workspace} visible={filesOpen && resourceTab === 'changes'} revision={(state.runs ?? []).filter((run) => terminal(run.status)).map((run) => `${run.id}:${run.status}`).join('|')} />}</div>
                <div className="cli-resource-body" hidden={resourceTab !== 'files'}>{(fileWorkspace || filesOpen) && <SourceFilePanel hideClose toolbar={fileToolbar} key={`${selected}:${(fileWorkspace || workspace).workspace_ref}`} workspace={fileWorkspace || workspace} request={fileRequest} onClose={() => setFilesOpen(false)} />}</div>
            </>}
        </aside>}
        {workflow && filesOpen && (fileWorkspace || workspace) && <Dialog open onOpenChange={setFilesOpen}><Dialog.Content type="lg" title="文档预览" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body><SourceFilePanel documentPreview workspace={(fileWorkspace || workspace)!} request={fileRequest} onClose={() => setFilesOpen(false)} /></Dialog.Body></Dialog.Content></Dialog>}
        <ConnectionDialog entry="execution" open={setupOpen || upgradeOpen}
            onClose={() => { checkFeedbackRevision.current++; setCheckMessage(''); setSetupOpen(false); setUpgradeOpen(false); }} initialView={upgradeOpen ? 'update' : 'setup'}
            checked={environmentChecked} platformError={statusError} localStatus={localStatus} localOnline={localOnline}
            gateway={gateway} upgradeRequired={upgradeRequired} checking={environmentChecking} checkingTools={checkingCodex}
            provider={setupProvider} checkMessage={checkMessage} onCheckTools={() => Promise.all([checkCodex(), !workflow && probeSelectedCLI && cliStatus.refetch({ cancelRefetch: false })])}
            onRecheck={() => { setEnvironmentChecking(true); setEnvironmentProbe(value => value + 1); }} />
    </PanelFrame>;
}
