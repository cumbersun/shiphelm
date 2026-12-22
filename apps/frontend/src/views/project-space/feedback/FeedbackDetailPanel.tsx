import { useDetailArrival, sourcedUrl } from '@/lib/analytics/navigationUsage';
import { feedbackValidationMessage, notifyFeedbackValidation } from './feedbackValidation';
import { DangerConfirmDialog } from '@/ui/DangerConfirmDialog';
import { FeedbackSuspensionDialog } from './FeedbackSuspensionDialog';
import { FeedbackHistoryPanel } from './FeedbackHistoryPanel';
import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query';
import { Alert, Button, showNotification } from '@gate/gate-ui';
import { IconLink, IconPaperclip } from '@/ui/icons';
import { associateFeedback, bindFeedbackAttachment, deleteFeedback, dissociateFeedback, executeFeedbackAction, fetchFeedbackAttachmentDownloadURL, fetchFeedbackDetail, saveFeedbackDraft, unbindFeedbackAttachment, type FeedbackAttachmentModule, type FeedbackDetail, type FeedbackNodeResult } from '@/api/feedbackApi';
import { FeedbackAttachmentPreview } from './FeedbackAttachmentPreview';
import { FeedbackDetailSidebar } from './FeedbackDetailSidebar';
import { resolveRequirementAttachmentKind } from '@/views/requirement-lifecycle/requirementAttachmentModel';
import { useEnumsQuery } from '@/api/enumApi';
import { uploadActivityAttachment } from '@/api/projectMaterialsApi';
import { REQUIREMENT_ATTACHMENT_MAX_COUNT, REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY } from '@/api/attachmentApi';
import { REQUIREMENT_ATTACHMENT_ACCEPT, REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES, REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB, isAllowedRequirementAttachmentFile } from '@/views/requirement-lifecycle/requirementAttachmentModel';
import { FeedbackAssociationDrawer, type FeedbackLinkChanges } from './FeedbackAssociationDrawer';
import { FeedbackRequirementLinkTable } from './FeedbackRequirementLinkTable';
import { FeedbackBugLinksPanel } from './FeedbackBugLinksPanel';
import { ActivityTimelinePanel } from '@/components/activity/ActivityTimelinePanel';
import { DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS, invalidateActivityTimeline, type ActivityTimelineResponse } from '@/api/activityApi';
import { DetailLoadState } from '@/ui/DetailLoadState';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
import { copyText } from '@/utils/clipboard';
import { DetailNumberCopy, copyDetailNumber } from '@/views/requirement-lifecycle/DetailNumberCopy';
import { RequirementDetailV5Layout, RequirementPropertiesToggle } from '@/views/requirement-lifecycle/RequirementDetailV5Layout';
import { Tag } from '@/ui/Tag';
import { FeedbackModulesPanel } from './FeedbackModulesPanel';
import { FeedbackStageProgress } from './FeedbackStageProgress';
import { FeedbackNodeOperations } from './FeedbackNodeOperations';
import { FeedbackHandlingDuration } from './FeedbackHandlingDuration';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { FeedbackContentInlineField } from './FeedbackContentInlineField';
import { FEEDBACK_STAGE_LABELS, feedbackDefaultModuleData, feedbackShowsAssociation, feedbackCleanAssessment, feedbackActionInput, feedbackActionsForDraft, feedbackCurrentModule, feedbackStageAssigneeRole, type FeedbackModuleData, type FeedbackModuleView } from './feedbackModules';
import { feedbackParticipantsForRole, type FeedbackParticipantField, type FeedbackParticipantRole } from './feedbackParticipants';
import { feedbackWriteFailureCode, feedbackWriteFailureStatus, readFeedbackWriteAttempt, rememberFeedbackWriteAttempt, type FeedbackWriteAttempt, type FeedbackWriteInput } from './feedbackWriteAttempt';
import { hasDraftChanges } from '@/utils/formDraft';
import { rememberFeedbackNodeDraft, restoreFeedbackNodeDraft, sameFeedbackNode } from './feedbackNodeDraft';
import styles from './FeedbackDetail.module.css';
import '@/ui/detailHeader.css';

const ACTION_LABELS: Record<string, string> = { accept: '受理', submit_issue_evaluation: '提交评估', submit_processing: '提交处理', confirm_pass: '通过', return_processing: '退回处理', close: '关闭', return_confirmation: '退回确认', suspend: '挂起', resume: '继续处理' };
const FEEDBACK_ACTIVITY_RECEIPT_ACTIONS = new Set(['rollback_node', 'return_confirmation', 'return_processing', 'terminate', 'restart']);
const FEEDBACK_ACTIVITY_RECEIPT_TIMEOUT_MS = 60_000;
const SECONDARY_ACTIONS = new Set(['return_processing', 'return_confirmation', 'suspend']);
function currentData(detail: FeedbackDetail): FeedbackModuleData {
    const module = feedbackCurrentModule(detail);
    return feedbackDefaultModuleData(detail, module ? { ...((detail.nodeData as Record<string, FeedbackModuleData>)[module] ?? (module === 'issueEvaluation' && detail.currentStep === 'issue_processing' ? (detail.nodeResults as Record<string, FeedbackNodeResult<FeedbackModuleData>>).issueEvaluation?.data : undefined) ?? {}) } : {});
}

type FeedbackDetailNavigationProps = {
    initialCommentId?: string;
    initialParentCommentId?: string;
    onClose?: () => void;
    fullscreen?: boolean;
    onToggleFullscreen?: () => void;
};

export function FeedbackDetailPanel({ id, currentUserId, onClose, fullscreen, onToggleFullscreen, onChanged, initialCommentId, initialParentCommentId }: { id: string; currentUserId: string; onChanged?: () => void } & FeedbackDetailNavigationProps) {
    const query = useQuery({ queryKey: ['feedback-detail', currentUserId, id], queryFn: ({ signal }) => fetchFeedbackDetail(id, signal), enabled: Boolean(id && currentUserId), retry: false });
    useDetailArrival('feedback', id, Boolean(query.data), query.error);
    if (query.isPending || query.isError || !query.data) return <DetailLoadState entity="反馈" loading={query.isPending} error={query.error} permissionDeniedLabel="暂无权限访问该页面，请联系管理员开通权限。" retrying={query.isFetching} onRetry={() => void query.refetch()} onClose={onClose ?? (() => window.history.back())} fullscreen={fullscreen} onToggleFullscreen={onToggleFullscreen} headerHeight={40} />;
    return <FeedbackDetailSurface initialCommentId={initialCommentId} initialParentCommentId={initialParentCommentId} key={`${currentUserId}:${id}`} initialDetail={query.data} currentUserId={currentUserId} onClose={onClose} fullscreen={fullscreen} onToggleFullscreen={onToggleFullscreen} onChanged={onChanged} />;
}

export function FeedbackDetailSurface({ initialDetail, currentUserId, onClose, fullscreen = false, onToggleFullscreen, onChanged, initialCommentId, initialParentCommentId }: { initialDetail: FeedbackDetail; currentUserId: string; onChanged?: () => void } & FeedbackDetailNavigationProps) {
    const client = useQueryClient();
    const [restored] = useState(() => restoreFeedbackNodeDraft(currentUserId, initialDetail));
    const [selectedStage, setSelectedStage] = useState<FeedbackDetail['stage'] | null>(null);
    const [detail, setDetail] = useState(initialDetail);
    const publishedDetail = useRef(initialDetail);
    const activityRefresh = useRef<{ timer?: ReturnType<typeof setTimeout>; receipts: Map<string, number> }>({ receipts: new Map() });
    useEffect(() => () => {
        clearTimeout(activityRefresh.current.timer);
        activityRefresh.current = { receipts: new Map() };
    }, []);
    const [draft, setDraft] = useState(() => feedbackDefaultModuleData(initialDetail, restored.draft ?? currentData(initialDetail)));
    const [busy, setBusy] = useState(false);
    const [lifecycleConfirm, setLifecycleConfirm] = useState<'terminate' | 'restart' | 'rollback_node' | 'delete' | null>(null);
    const [error, setError] = useState('');
    const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
    const [handoffAcceptorIds, setHandoffAcceptorIds] = useState<string[] | null>(null);
    const [participantPreview, setParticipantPreview] = useState<{ role: FeedbackParticipantRole; ids: string[] } | null>(null);
    const [conflictDetail, setConflictDetail] = useState<FeedbackDetail | null>(null);
    useEffect(() => { if (error && !conflictDetail) notifyFeedbackValidation(error); }, [error, conflictDetail]);
    const [suspensionOpen, setSuspensionOpen] = useState(false);
    const suspensionTrigger = useRef<HTMLButtonElement | null>(null);
    useEffect(() => {
        if (suspensionOpen) return;
        const trigger = suspensionTrigger.current;
        suspensionTrigger.current = null;
        if (trigger?.isConnected && document.activeElement === document.body) trigger.focus({ preventScroll: true });
    }, [suspensionOpen]);
    const [assessmentChange, setAssessmentChange] = useState<FeedbackModuleData | null>(null);
    const [pending, setPending] = useState(() => readFeedbackWriteAttempt(currentUserId, initialDetail.id));
    const writeBusy = useRef(false);
    const [associationOpen, setAssociationOpen] = useState(false);
    const [draftReference, setDraftReference] = useState<{ detail: FeedbackDetail; draft: FeedbackModuleData } | null>(restored.reference);
    const [preview, setPreview] = useState<{ id: string; fileName: string; submissionId?: string } | null>(null);
    const targetType = detail.feedbackType === 'suggestion' ? 'requirement' : 'bug';
    const canEditBasics = detail.stage !== 'closed' && !detail.isTerminated && !detail.isSuspended && (detail.permissions?.editBasics ?? (detail.createdBy === currentUserId || detail.participants.some((person) => person.userId === currentUserId)));
    const canManageParticipants = detail.stage !== 'closed' && !detail.isTerminated && !detail.isSuspended && detail.permissions?.manageParticipants === true;
    const disabled = busy || Boolean(conflictDetail);
    const actions = feedbackActionsForDraft(detail, draft).filter(item => !['terminate', 'restart', 'rollback_node'].includes(item.code)).sort((a, b) => Number(SECONDARY_ACTIONS.has(b.code)) - Number(SECONDARY_ACTIONS.has(a.code)));
    const canSuspend = !selectedStage && actions.some(({ code }) => code === 'suspend');
    useEffect(() => { if (!canSuspend) setSuspensionOpen(false); }, [canSuspend]);
    const acceptorRole = detail.feedbackType === 'suggestion' ? 'PD' : 'QC';
    const awaitingAcceptance = detail.stage === 'pending_acceptance' && detail.currentStep === 'acceptance';
    // Some operators can perform the handoff but cannot edit the ticket's roster.
    const handoffOnly = awaitingAcceptance && !canManageParticipants && actions.some(item => item.code === 'accept');
    const savedAcceptorIds = feedbackParticipantsForRole(detail, acceptorRole).map(person => person.userId);
    const dictionaries = useEnumsQuery({ entityType: 'feedback', keys: ['suggestion_type', 'issue_type'] });
    const options = { suggestionTypes: dictionaries.data?.suggestion_type?.map((entry) => entry.cnValue) ?? [], issueTypes: dictionaries.data?.issue_type?.map((entry) => entry.cnValue) ?? [], reviewResults: ['检查通过', '持续提升'] };
    useEffect(() => { rememberFeedbackNodeDraft(currentUserId, detail, hasDraftChanges(draft, currentData(detail)) ? draft : null); }, [currentUserId, detail, draft]);
    useEffect(() => { if (draftReference) rememberFeedbackNodeDraft(currentUserId, draftReference.detail, draftReference.draft, true); }, [currentUserId, draftReference]);
    const refreshActivityAfterDelivery = (feedbackId: string, operationId?: string) => {
        const refresh = activityRefresh.current;
        if (operationId) refresh.receipts.set(operationId, Date.now() + FEEDBACK_ACTIVITY_RECEIPT_TIMEOUT_MS);
        if (refresh.timer !== undefined) return;
        const queryKey = ['activity-timeline', 'feedback', feedbackId] as const;
        refresh.timer = setTimeout(async () => {
            void client.invalidateQueries({ queryKey, refetchType: 'none' });
            await client.refetchQueries({ queryKey, type: 'active' });
            if (activityRefresh.current !== refresh) return;
            refresh.timer = undefined;
            if (!refresh.receipts.size) return;
            // A state change commits before the outbox worker publishes its dynamic entry.
            const seen = new Set(client.getQueriesData<InfiniteData<ActivityTimelineResponse> | ActivityTimelineResponse>({ queryKey }).flatMap(([, data]) => {
                const pages = data ? 'pages' in data ? data.pages : [data] : [];
                return pages.flatMap(page => (page.items ?? []).map(item => item.detail?.detailTarget?.sourceEventId));
            }));
            for (const [id, deadline] of refresh.receipts) {
                if (seen.has(id) || Date.now() >= deadline) refresh.receipts.delete(id);
            }
            if (refresh.receipts.size) refreshActivityAfterDelivery(feedbackId);
        }, DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS);
    };
    const publish = (next: FeedbackDetail, preserveDraft = false, activityOperationId?: string) => {
        publishedDetail.current = next;
        setDetail(next);
        if (!sameFeedbackNode(next, detail)) {
            setParticipantPreview(null);
            setHandoffAcceptorIds(null);
            setSelectedStage(stage => stage === next.stage ? null : stage);
        }
        if (!preserveDraft || !sameFeedbackNode(next, detail)) setDraft(feedbackDefaultModuleData(next, currentData(next)));
        setConflictDetail(null);
        client.setQueryData(['feedback-detail', currentUserId, detail.id], next);
        void client.invalidateQueries({ queryKey: ['query-platform', 'feedback'] });
        invalidateActivityTimeline(client, 'feedback', next.id);
        refreshActivityAfterDelivery(next.id, activityOperationId);
        onChanged?.();
    };
    useEffect(() => {
        if (detail.stage !== 'processing' || detail.isTerminated || !detail.progression || conflictDetail) return;
        const controller = new AbortController();
        let inFlight = false;
        const timer = setInterval(async () => {
            if (writeBusy.current || pending || inFlight || document.visibilityState === 'hidden') return;
            inFlight = true;
            try {
                const latest = await fetchFeedbackDetail(detail.id, controller.signal);
                if (controller.signal.aborted || writeBusy.current || latest.version < publishedDetail.current.version) return;
                if (latest.version !== detail.version && (suspensionOpen || hasDraftChanges(draft, feedbackDefaultModuleData(detail, currentData(detail))))) {
                    setConflictDetail(latest);
                    setError('关联项状态已更新，请核对最新详情。当前填写内容已保留。');
                } else if (latest.version !== detail.version) publish(latest);
                else if (JSON.stringify(latest.progression) !== JSON.stringify(detail.progression)) setDetail(latest);
            } catch { /* A temporary read failure must not discard the form. */ }
            finally { inFlight = false; }
        }, 5000);
        return () => { controller.abort(); clearInterval(timer); };
    }, [detail, draft, pending, conflictDetail, suspensionOpen]);
    const reviewLatest = () => {
        if (!conflictDetail) return;
        if (!sameFeedbackNode(conflictDetail, detail)) {
            setSuspensionOpen(false);
            setDraftReference({ detail: { ...detail, fieldRules: Object.fromEntries(Object.entries(detail.fieldRules).map(([key, rule]) => [key, { ...rule, readOnly: true }])) }, draft });
        }
        publish(conflictDetail, true); setError('');
    };
    const run = async (attempt: FeedbackWriteAttempt, reportFailure = notifyFeedbackValidation, onTargetRejected?: (id: string) => void) => {
        if (writeBusy.current) return false;
        // Retry unchanged requests with their original key, without locking edits
        // after a transport/server failure. Changed input is a new operation.
        if (pending && JSON.stringify(pending.request) === JSON.stringify(attempt.request)) attempt = pending;
        writeBusy.current = true; setBusy(true); setError(''); setFieldErrors({});
        setPending(attempt); rememberFeedbackWriteAttempt(currentUserId, detail.id, attempt);
        try {
            const request = attempt.request;
            if (request.kind === 'delete') {
                await deleteFeedback(detail.id, request.expectedVersion, attempt.key);
                rememberFeedbackWriteAttempt(currentUserId, detail.id, null); setPending(null);
                client.removeQueries({ queryKey: ['feedback-detail', currentUserId, detail.id] });
                void client.invalidateQueries({ queryKey: ['query-platform', 'feedback'] });
                onChanged?.();
                if (onClose) onClose(); else window.history.back();
                return true;
            }
            const result = request.kind === 'save' ? await saveFeedbackDraft(detail.id, request.input, attempt.key)
                : request.kind === 'action' ? await executeFeedbackAction(detail.id, request.input, attempt.key)
                    : request.kind === 'link' ? await associateFeedback(detail.id, request.input, attempt.key)
                        : request.kind === 'unlink' ? await dissociateFeedback(detail.id, request.linkId, request.expectedVersion, attempt.key)
                            : request.kind === 'unbind' ? await unbindFeedbackAttachment(detail.id, request.attachmentId, request.expectedVersion, attempt.key)
                                : await bindFeedbackAttachment(detail.id, request.input, attempt.key);
            rememberFeedbackWriteAttempt(currentUserId, detail.id, null); setPending(null);
            if (request.kind === 'action') setHandoffAcceptorIds(null);
            const activityOperationId = request.kind === 'action' && FEEDBACK_ACTIVITY_RECEIPT_ACTIONS.has(request.input.action) ? result.operationId : undefined;
            publish(result.detail, request.kind !== 'action' && !(request.kind === 'save' && request.input.nodeData), activityOperationId);
            return true;
        } catch (failure) {
            if (failure && typeof failure === 'object' && 'fieldErrors' in failure) setFieldErrors((failure as { fieldErrors: Record<string, string> }).fieldErrors);
            const status = feedbackWriteFailureStatus(failure);
            if (status && status >= 400 && status < 500) { rememberFeedbackWriteAttempt(currentUserId, detail.id, null); setPending(null); }
            const code = feedbackWriteFailureCode(failure);
            if (attempt.request.kind === 'link' && (status === 403 || (status === 400 && code === 'INVALID_REQUEST'))) {
                onTargetRejected?.(attempt.request.input.targetId);
            }
            if (status === 400 && failure && typeof failure === 'object' && 'fieldErrors' in failure && (failure as { fieldErrors: Record<string, string> }).fieldErrors.acceptorUserIds) {
                setError(''); // Required acceptors are reported beside the field.
            } else if (status === 400) {
                setError(''); reportFailure(feedbackValidationMessage(failure, '请检查填写内容'));
            } else if (status === 409 && (!code || code === 'VERSION_CONFLICT' || code === 'INVALID_ACTION')) {
                setError('反馈已被更新，请核对最新详情后重新提交。当前填写内容已保留。');
                try { const latest = await fetchFeedbackDetail(detail.id); setConflictDetail(latest); } catch { setConflictDetail(detail); }
            } else {
                setError('');
                reportFailure(code === 'OPERATION_CONFLICT' ? '操作标识与提交内容冲突，请核对本次输入后重新提交。当前填写内容已保留。' : feedbackValidationMessage(failure, '操作失败，当前填写内容已保留'));
            }
            return false;
        } finally { writeBusy.current = false; setBusy(false); }
    };
    const start = (request: FeedbackWriteInput) => { if (!disabled) void run({ key: crypto.randomUUID(), request }); };
    const participantField = (role: FeedbackParticipantRole): FeedbackParticipantField => {
        const acceptor = awaitingAcceptance && role === acceptorRole;
        const handoff = acceptor && handoffOnly;
        const clearAcceptorError = (ids: string[] | null) => {
            if (acceptor && ids?.length) setFieldErrors(previous => ({ ...previous, acceptorUserIds: '' }));
        };
        return {
            value: handoff ? handoffAcceptorIds ?? savedAcceptorIds : feedbackParticipantsForRole(detail, role).map(person => person.userId),
            displayedUserIds: handoff ? handoffAcceptorIds ?? undefined : participantPreview?.role === role ? participantPreview.ids : undefined,
            disabled: disabled || (!canManageParticipants && !handoff),
            required: acceptor,
            error: acceptor ? fieldErrors.acceptorUserIds : undefined,
            onDraftChange: handoff ? ids => { setHandoffAcceptorIds(ids); clearAcceptorError(ids); } : undefined,
            onSelectionPreview: canManageParticipants ? ids => {
                setParticipantPreview(previous => ids ? { role, ids } : previous?.role === role ? null : previous);
                clearAcceptorError(ids);
            } : undefined,
            onSave: ids => canManageParticipants && !disabled ? run({ key: crypto.randomUUID(), request: { kind: 'save', input: {
                expectedVersion: detail.version,
                participants: [
                    ...detail.participants.filter(person => person.roleCode.toLowerCase() !== role.toLowerCase()).map(person => ({ roleCode: person.roleCode as FeedbackParticipantRole, userId: person.userId })),
                    ...ids.map(userId => ({ roleCode: role, userId })),
                ],
            } } }) : Promise.resolve(false),
        };
    };
    const saveLinks = async (changes: FeedbackLinkChanges, onTargetRejected: (id: string) => void) => {
        if (writeBusy.current) return false;
        for (const targetId of changes.addIds) {
            const current = publishedDetail.current;
            if (current.links.some((link) => link.targetType === targetType && link.targetId === targetId)) continue;
            if (!await run({ key: crypto.randomUUID(), request: { kind: 'link', input: { targetType, targetId, expectedVersion: current.version } } }, notifyFeedbackValidation, onTargetRejected)) return false;
        }
        for (const targetId of changes.removeIds) {
            const current = publishedDetail.current;
            const link = current.links.find((entry) => entry.targetType === targetType && entry.targetId === targetId);
            if (link && !await run({ key: crypto.randomUUID(), request: { kind: 'unlink', linkId: link.id, expectedVersion: current.version } })) return false;
        }
        return true;
    };
    const changeAssessment = async (data: FeedbackModuleData, clearLinks: boolean) => {
        const module = feedbackCurrentModule(detail);
        if (!module) return;
        const cleaned = feedbackCleanAssessment(detail.feedbackType, data);
        if (await run({ key: crypto.randomUUID(), request: { kind: 'save', input: { expectedVersion: detail.version, nodeData: { [module]: cleaned }, clearLinks } } })) setAssessmentChange(null);
    };
    const changeDraft = (module: string, data: FeedbackModuleData) => {
        if (module === 'suggestionEvaluation' && data.conclusion === '有效建议' && draft.conclusion !== '有效建议' && feedbackShowsAssociation(detail, data)) setAssociationOpen(true);
        if (['suggestionEvaluation', 'issueEvaluation'].includes(module)) {
            const changesConclusion = module === 'suggestionEvaluation' ? data.conclusion !== draft.conclusion || data.suggestionType !== draft.suggestionType : data.engineeringConclusion !== draft.engineeringConclusion;
            if (changesConclusion && !feedbackShowsAssociation(detail, data) && detail.links.length) { setAssessmentChange(data); return; }
            setDraft(feedbackCleanAssessment(detail.feedbackType, data));
        } else setDraft(data);
        setFieldErrors({});
    };
    const action = (code: string, trigger: HTMLButtonElement) => {
        if (code === 'submit_issue_evaluation' && isRichTextBlank(String(draft.comment ?? ''))) { setFieldErrors(previous => ({ ...previous, 'issueEvaluation.comment': '请填写补充意见' })); return; }
        const requiresSuggestionReply = detail.feedbackType === 'suggestion'
            && ((code === 'submit_processing' && ['无效建议', '无法判断'].includes(String(draft.conclusion)))
                || (code === 'suspend' && draft.conclusion === '无法判断'));
        if (requiresSuggestionReply && isRichTextBlank(String(draft.reply ?? ''))) {
            setFieldErrors(previous => ({ ...previous, 'suggestionEvaluation.reply': '请填写回复内容' }));
            return;
        }
        if (code === 'suspend') {
            suspensionTrigger.current = trigger;
            setSuspensionOpen(true);
            return;
        }
        if (code === 'accept') {
            const pendingAcceptorIds = participantPreview?.role === acceptorRole ? participantPreview.ids : undefined;
            const acceptorIds = (handoffOnly ? handoffAcceptorIds : pendingAcceptorIds) ?? savedAcceptorIds;
            if (!acceptorIds.length) {
                setFieldErrors((previous) => ({ ...previous, acceptorUserIds: `请选择${acceptorRole}受理人` }));
                return;
            }
            start({ kind: 'action', input: { action: 'accept', expectedVersion: detail.version,
                ...(handoffOnly || pendingAcceptorIds ? { fields: { acceptorUserIds: acceptorIds } } : {}),
            } });
            return;
        }
        try { start({ kind: 'action', input: feedbackActionInput(detail, code, draft) }); }
        catch (failure) { setError(failure instanceof Error ? failure.message : '无法提交操作'); }
    };
    const confirmSuspension = (reason: string, followUpAt: string, reportFailure: (message: string) => void) => {
        if (disabled || !canSuspend) return;
        const input = feedbackActionInput(detail, 'suspend', draft, reason, followUpAt);
        void run({ key: crypto.randomUUID(), request: { kind: 'action', input } }, reportFailure).then((ok) => {
            if (ok) setSuspensionOpen(false);
        });
    };
    const upload = async (file: File, moduleKey: FeedbackAttachmentModule) => {
        if (disabled || !canEditBasics || moduleKey !== 'description') return;
        if (file.size > REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES || !isAllowedRequirementAttachmentFile(file)) { setError(`请按需求附件支持的格式上传，单个文件不超过 ${REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB}MB`); return; }
        if (detail.attachments.length >= REQUIREMENT_ATTACHMENT_MAX_COUNT) { setError(`最多添加 ${REQUIREMENT_ATTACHMENT_MAX_COUNT} 个附件`); return; }
        setBusy(true); setError('');
        try {
            const uploaded = await uploadActivityAttachment(file, { category: REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY });
            await run({ key: crypto.randomUUID(), request: { kind: 'bind', input: { expectedVersion: detail.version, moduleKey, storageObjectId: uploaded.storage_object_id, fileName: uploaded.file_name } } });
        } catch (failure) { setError(failure instanceof Error ? failure.message : '附件上传失败'); }
        finally { setBusy(false); }
    };
    const download = async (attachmentId: string, submissionId?: string) => {
        try { const result = await fetchFeedbackAttachmentDownloadURL(attachmentId, submissionId); window.open(result.url, '_blank', 'noopener,noreferrer'); }
        catch (failure) { setError(failure instanceof Error ? failure.message : '文件下载失败'); }
    };
    const renderAttachments = (moduleKey: FeedbackAttachmentModule, ids?: string[], submissionId?: string) => {
        const files = ids ? ids.map((id) => ({ id, fileName: detail.attachments.find((file) => file.id === id)?.fileName ?? '历史附件' })) : detail.attachments.filter((file) => file.moduleKey === moduleKey);
        const canManage = moduleKey === 'description' && canEditBasics && !submissionId;
        if (!files.length && !canManage) return null;
        return <div className="flex flex-col gap-2" aria-label={`${moduleKey}附件`}>
            {files.length ? <div className={styles.attachmentList}>{files.map((file) => <span key={file.id} className={styles.attachment}><Button type="text" size="xxs" onClick={() => void download(file.id, submissionId)}><span className={styles.attachmentName} title={file.fileName}>{file.fileName}</span></Button>{!['unsupported', 'archive'].includes(resolveRequirementAttachmentKind(file.fileName)) || file.fileName === '历史附件' ? <Button type="text" size="xxs" aria-label={`预览附件 ${file.fileName}`} onClick={() => setPreview({ ...file, submissionId })}>预览</Button> : null}{canManage ? <Button type="text" size="xxs" disabled={disabled} aria-label={`移除附件 ${file.fileName}`} onClick={() => start({ kind: 'unbind', attachmentId: file.id, expectedVersion: detail.version })}>移除</Button> : null}</span>)}</div> : null}
            {canManage ? <div className={styles.attachmentList}>
                <input hidden aria-label={`添加 ${moduleKey} 附件`} type="file" accept={REQUIREMENT_ATTACHMENT_ACCEPT} disabled={disabled} onChange={(event) => { const file = event.currentTarget.files?.[0]; event.currentTarget.value = ''; if (file) void upload(file, moduleKey); }} />
                <Button type="text" size="xxs" className={styles.attachmentAction} disabled={disabled} aria-label="添加描述附件" onClick={(event) => event.currentTarget.parentElement?.querySelector<HTMLInputElement>('input[type="file"]')?.click()}><IconPaperclip size={14} stroke={1.5} aria-hidden />添加附件</Button>
            </div> : null}
        </div>;
    };
    const renderModuleAttachments = (view: FeedbackModuleView) => {
        const result = (detail.nodeResults as Record<string, FeedbackNodeResult<unknown>>)[view.key];
        return renderAttachments(view.key, view.source === 'formal' ? result?.attachmentIds ?? [] : undefined, view.submissionId);
    };
    const requirementLinks = detail.links.filter((link) => link.targetType === 'requirement');
    const evaluation = ['suggestion_evaluation', 'issue_evaluation', 'issue_processing'].includes(detail.currentStep) ? draft : (detail.feedbackType === 'suggestion' ? detail.nodeResults.suggestionEvaluation?.data : (detail.nodeResults as Record<string, FeedbackNodeResult<FeedbackModuleData>>).issueEvaluation?.data) ?? {};
    const associations = feedbackShowsAssociation(detail, evaluation) ? <section className="flex flex-col gap-3" aria-label="关联对象">
        {targetType === 'requirement' ? <><span className={styles.moduleLabel}>关联需求</span>{detail.currentStep !== 'suggestion_evaluation' || !canEditBasics || requirementLinks.length ? <FeedbackRequirementLinkTable links={requirementLinks} spaceId={detail.spaceId} /> : null}{canEditBasics ? <div><Button type="secondary" size="xs" className={styles.associationAction} disabled={disabled} onClick={() => { setError(''); setAssociationOpen(true); }}><IconLink size={14} stroke={1.5} aria-hidden />关联已有需求或新建需求</Button></div> : null}</> : <FeedbackBugLinksPanel detail={detail} disabled={disabled} canEdit={canEditBasics} onAssociate={() => { setError(''); setAssociationOpen(true); }} onRemove={(link) => start({ kind: 'unlink', linkId: link.id, expectedVersion: detail.version })} />}
        {fieldErrors.links ? <p role="alert" className="text-[var(--color-text-error)]">{fieldErrors.links}</p> : null}
    </section> : null;
    const copyFeedbackLink = () => {
        const url = new URL(window.location.href);
        if (onClose) { url.searchParams.set('feedbackId', detail.id); url.searchParams.set('spaceId', detail.spaceId); }
        void copyText(sourcedUrl(url.toString(), 'share')).then(success => showNotification({ type: success ? 'success' : 'error', message: success ? '链接已复制' : '复制失败，请重试' }));
    };
    const lifecycleLabels = { terminate: '终止反馈单', restart: '重启反馈单', rollback_node: '回滚节点', delete: '删除反馈单' };
    const headerMenu = [
        { key: 'copy', label: '复制链接', onClick: copyFeedbackLink },
        ...(['terminate', 'restart'] as const).filter(code => detail.allowedActions.some(item => item.code === code)).map(code => ({ key: code, label: lifecycleLabels[code], disabled, onClick: () => setLifecycleConfirm(code) })),
        ...(detail.permissions?.delete ? [{ key: 'delete', label: lifecycleLabels.delete, disabled, onClick: () => setLifecycleConfirm('delete') }] : []),
    ];
    const refreshTiming = () => {
        if (writeBusy.current || pending) return;
        void fetchFeedbackDetail(detail.id).then(latest => {
            if (writeBusy.current || latest.version < publishedDetail.current.version) return;
            if (latest.version !== detail.version && (suspensionOpen || hasDraftChanges(draft, currentData(detail)))) setConflictDetail(latest);
            else if (latest.version !== detail.version) publish(latest, true);
            else { publishedDetail.current = latest; setDetail(latest); }
        }).catch(() => undefined);
    };
    const nodeActions = selectedStage
        ? <Button type="secondary" size="sm" onClick={() => setSelectedStage(null)}>返回当前节点</Button>
        : actions.length > 0 && actions.map(({ code }) => (
            <Button key={code} type={SECONDARY_ACTIONS.has(code) ? 'secondary' : 'primary'} size="sm"
                disabled={disabled} onClick={(event) => action(code, event.currentTarget)}>
                {ACTION_LABELS[code] ?? code}
            </Button>
        ));
    const shownStage = selectedStage ?? detail.stage;
    const shownRole = feedbackStageAssigneeRole(detail.feedbackType, shownStage);
    const progression = detail.stage === 'processing' && !detail.isTerminated && !detail.isSuspended ? detail.progression : undefined;
    const progressionBlocked = progression?.status === 'blocked';
    const progressionRetrying = progression?.status === 'retry';
    const hasOpenBug = detail.links.some(link => link.targetType === 'bug' && link.status && link.status.toLowerCase() !== 'closed');
    const progressionWaitMessage = detail.feedbackType !== 'issue'
        ? '处理信息已保存，等待关联项全部完成后自动进入确认中'
        : hasOpenBug ? 'BUG状态未关闭，请先关闭BUG再提交'
            : '处理信息已保存，关联 Bug 全部关闭后自动进入确认中';
    return <div className={`${styles.surface} feedback-detail-surface`} data-embedded={Boolean(onClose)}>
        <RequirementDetailV5Layout propertiesStorageKey="feedback-properties" flow={<div className="flex min-w-0 flex-col gap-2"><FeedbackStageProgress currentStage={detail.stage} isSuspended={detail.isSuspended} isTerminated={detail.isTerminated} selectedStage={shownStage} onSelect={(stage) => setSelectedStage(stage === detail.stage ? null : stage)} />
            <div aria-hidden="true" className={styles.stageDivider} />
            <FeedbackNodeOperations detail={detail} stage={shownStage} disabled={disabled}
                assignee={shownRole ? { role: shownRole, field: participantField(shownRole) } : undefined}
                onRollback={detail.allowedActions.some(item => item.code === 'rollback_node') ? () => setLifecycleConfirm('rollback_node') : undefined}>{nodeActions}</FeedbackNodeOperations></div>} sidebarLabel="反馈属性"
            header={<header data-detail-header="" className={`${styles.header} requirement-detail-header detail-header-compact`}>
                <div className={styles.heading}><FeedbackContentInlineField kind="title" value={detail.title} disabled={disabled || !canEditBasics} onSave={(title) => run({ key: crypto.randomUUID(), request: { kind: 'save', input: { expectedVersion: detail.version, title } } })} /><DetailNumberCopy value={detail.feedbackNo} label="反馈编号" /><FeedbackHandlingDuration detail={detail} onRefresh={refreshTiming} /><Tag variant="status" tone={detail.isTerminated || detail.isSuspended || detail.stage === 'closed' ? 'muted' : detail.stage === 'pending_acceptance' ? 'warning' : 'success'}>{detail.isTerminated ? '已终止' : detail.isSuspended ? '已挂起' : FEEDBACK_STAGE_LABELS[detail.stage]}</Tag></div>
                <div className={styles.headerActions}><DetailHeaderActions numberCopy={{ label: '复制反馈编号', onClick: () => copyDetailNumber(detail.feedbackNo) }} propertiesToggle={<RequirementPropertiesToggle />} more={{ items: headerMenu }} fullscreen={onToggleFullscreen ? { expanded: fullscreen, onToggle: onToggleFullscreen } : undefined} close={{ label: onClose ? '关闭详情' : '返回', onClick: onClose ?? (() => window.history.back()) }} /></div>
            </header>}
            details={<div className={styles.content}>
                {error && conflictDetail ? <Alert type="warning" title={error}><Button type="secondary" size="sm" onClick={reviewLatest}>核对最新版本</Button></Alert> : null}
                {progression ? (
                    <Alert type={progressionBlocked || progressionRetrying ? 'warning' : 'info'}
                        title={progressionBlocked ? '关联异常，暂不能自动推进' : progressionRetrying ? '自动推进失败，正在重试' : progressionWaitMessage}>
                        {progression.lastError ? <p>{progression.lastError}{progression.requestId ? `（追踪编号：${progression.requestId}）` : ''}</p> : null}
                    </Alert>
                ) : null}
                {detail.isSuspended ? <Alert title={`挂起原因：${detail.suspendReason ?? ''}`}>{FEEDBACK_STAGE_LABELS[detail.stage]}{detail.suspension?.nextFollowUpAt ? ` · 下次跟进：${new Date(detail.suspension.nextFollowUpAt).toLocaleString()}` : ''}</Alert> : null}
                {draftReference ? <section aria-label="未提交内容参考" className="rounded border border-[var(--color-line-divider-strong)] p-3"><p className="mb-3 text-sm">节点已更新，以下保留旧节点尚未提交的填写内容，供核对参考。</p><FeedbackModulesPanel detail={draftReference.detail} draft={draftReference.draft} options={options} disabled onChange={() => undefined} /></section> : null}
                <div role="region" aria-label="反馈描述">
                    <FeedbackContentInlineField
                        kind="description"
                        ownerId={detail.id}
                        value={detail.description}
                        disabled={disabled || !canEditBasics}
                        onSave={(description) => run({ key: crypto.randomUUID(), request: { kind: 'save', input: { expectedVersion: detail.version, description } } })}
                    >
                        <div className={styles.sectionBody}>{renderAttachments('description')}</div>
                    </FeedbackContentInlineField>
                </div>
                {selectedStage ? <p role="status">正在查看{FEEDBACK_STAGE_LABELS[selectedStage]}节点（只读）</p> : null}
                <FeedbackModulesPanel viewStage={selectedStage ?? undefined} detail={detail} draft={selectedStage ? undefined : draft} options={options} disabled={disabled} onChange={changeDraft} renderAttachments={renderModuleAttachments} fieldErrors={fieldErrors} associations={selectedStage ? undefined : associations} />
                <FeedbackHistoryPanel detail={detail} currentUserId={currentUserId} options={options} />
                <ActivityTimelinePanel initialCommentId={initialCommentId} initialParentCommentId={initialParentCommentId} objectType="feedback" objectId={detail.id} embedded emptyVariant="compact" />
            </div>}
            sidebar={<FeedbackDetailSidebar detail={detail} disabled={disabled} canEditBasics={canEditBasics} participantField={participantField} onSave={(input) => disabled ? Promise.resolve(false) : run({ key: crypto.randomUUID(), request: { kind: 'save', input } })} />}

        />
        {suspensionOpen && canSuspend ? <FeedbackSuspensionDialog busy={busy} fieldErrors={fieldErrors}
            conflictMessage={conflictDetail ? error || '反馈已更新，请核对最新版本后再挂起。' : undefined}
            onReviewLatest={reviewLatest} onCancel={() => setSuspensionOpen(false)} onConfirm={confirmSuspension} /> : null}
        {associationOpen ? <FeedbackAssociationDrawer detail={detail} targetType={targetType} currentUserId={currentUserId} disabled={disabled} error={error} pending={Boolean(pending && (pending.request.kind === 'link' || pending.request.kind === 'unlink'))} hasConflict={Boolean(conflictDetail)} onClose={() => setAssociationOpen(false)} onConfirm={saveLinks} onReviewVersion={reviewLatest} onCreated={(next) => publish(next, true)} onRequirementCreated={() => { setAssociationOpen(false); void fetchFeedbackDetail(detail.id).then((next) => publish(next, true)).catch(() => setError('需求创建成功，反馈刷新失败，请重新打开详情')); }} onReviewCreateVersion={async () => { const next = await fetchFeedbackDetail(detail.id); publish(next, true); }} /> : null}
        <DangerConfirmDialog open={Boolean(assessmentChange)} onOpenChange={(open) => { if (!open) setAssessmentChange(null); }} title="确认解除关联" description={`切换后将解除全部关联${targetType === 'bug' ? ' Bug' : '需求'}，并清空不再适用的评估字段。取消将保留当前内容。`} confirmText="解除关联并切换" loading={busy} onConfirm={() => { if (assessmentChange) void changeAssessment(assessmentChange, true); }} />
        <DangerConfirmDialog open={lifecycleConfirm !== null} onOpenChange={open => { if (!open) setLifecycleConfirm(null); }} title={lifecycleConfirm ? lifecycleLabels[lifecycleConfirm] : ''}
            description={lifecycleConfirm === 'delete' ? '删除后该反馈单将不可访问，关联的 Bug、需求和历史记录会保留。' : lifecycleConfirm === 'rollback_node' ? '退回上一主阶段，保留原填写内容和提交历史，下游结果将失效。' : lifecycleConfirm === 'terminate' ? '终止后暂停流转和计时，重启时恢复原节点。' : '恢复原节点和挂起状态，处理时长将接着累计。'}
            confirmText="确认" loading={busy} onConfirm={() => {
                if (!lifecycleConfirm) return;
                const request: FeedbackWriteInput = lifecycleConfirm === 'delete' ? { kind: 'delete', expectedVersion: detail.version } : { kind: 'action', input: { action: lifecycleConfirm, expectedVersion: detail.version } };
                void run({ key: crypto.randomUUID(), request }).then(ok => { if (ok) setLifecycleConfirm(null); });
            }} />
        {preview ? <FeedbackAttachmentPreview {...preview} onClose={() => setPreview(null)} /> : null}
    </div>;
}
