import { request } from '@/utils/request';
import { getAttachmentContentUrl } from './attachmentApi';
import type { BugDetail, CreateBugInput } from '@/types/bug';

export type FeedbackStage = 'pending_acceptance' | 'processing' | 'pending_confirmation' | 'pending_review' | 'closed';
export type FeedbackSource = '客户' | '问题转建议' | '咨询转建议';
export type FeedbackStep = 'acceptance' | 'suggestion_evaluation' | 'issue_evaluation' | 'issue_processing' | 'ts_confirmation' | 'ts_review' | 'closed';
export type FeedbackUserInfo = {
    uid?: string; timeZone?: string; occurredAt?: string; userVersion?: string; market?: string;
    walletAddress?: string; transactionHash?: string; contractAddress?: string; chain?: string;
};
export type SuggestionEvaluation = { conclusion?: string; suggestionType?: string; priority?: string; complexity?: string; reply?: string };
export type IssueEvaluation = { engineeringConclusion?: string; issueType?: string; comment?: string; qcConclusion?: string };
export type IssueProcessing = { hasFinancialLoss?: boolean; financialLossAmount?: string; needsRetrospective?: boolean; retrospectiveUrl?: string; rootCause?: string };
export type SuggestionConfirmation = { passed?: boolean; completed?: boolean; comment?: string };
export type IssueConfirmation = { passed?: boolean; completed?: boolean; comment?: string };
export type SuggestionReview = { timeliness?: string; accuracy?: string; resolutionRate?: string; timelinessDescription?: string; accuracyDescription?: string; resolutionRateDescription?: string };
export type QualityDimension = { result?: string; problemDescription?: string };
export type IssueReview = {
    timeliness?: QualityDimension; analysis?: QualityDimension; accuracy?: QualityDimension;
    reasonableness?: QualityDimension; productSuggestion?: string;
};
export type FeedbackResultValidity = { submissionId: string; submittedVersion: number; cycleNo: number; nodeAttempt: number; valid: boolean };
export type FeedbackNodeResult<T> = { submissionId: string; submittedBy: string; submittedAt: string; data: T; attachmentIds: string[] };
export type FeedbackParticipant = { id: string; roleCode: string; userId: string; name?: string; avatarUrl?: string };
export type FeedbackAttributes = { site: string[] | string; businessModule: string; businessModuleId?: string; collaborationBusinessIds: string[]; clientTypes: string[]; tagIds: string[] };
export type FeedbackCreateInput = { spaceId: string; feedbackType: 'suggestion' | 'issue'; feedbackSource?: FeedbackSource; title: string; description: string; businessId: string; attributes: FeedbackAttributes; userInfo: FeedbackUserInfo; participants?: NonNullable<FeedbackDraftInput['participants']>; attachmentIds?: string[] };
export type FeedbackLink = { id: string; targetType: 'requirement' | 'bug'; targetId: string; source: 'existing' | 'created'; canOpen: boolean; number?: string; title?: string; status?: string };
export type FeedbackAttachment = { id: string; storageObjectId: string; moduleKey: string; fileName: string; sizeBytes: number | null; contentType: string | null; createdAt: string };
type FeedbackDetailBase = {
    feedbackSource?: FeedbackSource | null;
    collaborationGroups?: Array<{ chatId: string; name: string; chatUrl: string }>;
    isTerminated?: boolean; terminatedAt?: string | null;
    handlingDurationMs?: number; handlingMeasuredAt?: string; handlingRunning?: boolean;
    progression?: { status: 'pending' | 'waiting' | 'retry' | 'blocked' | 'done' | 'obsolete'; processingGeneration: number; retryCount: number; lastError?: string; requestId?: string };
    id: string; feedbackNo: string; spaceId: string; title: string; description: string; businessId: string | null;
    userInfo: FeedbackUserInfo; stage: FeedbackStage; currentStep: FeedbackStep; isSuspended: boolean;
    suspension?: { nextFollowUpAt: string; handlerIds: string[] }; suspendReason: string | null; resolution: string | null; version: number; cycleNo: number; nodeAttempt: number;
    createdBy: string; updatedBy: string; createdAt: string; updatedAt: string; closedAt: string | null;
    participants: FeedbackParticipant[]; currentAssignees: FeedbackParticipant[]; links: FeedbackLink[]; attachments: FeedbackAttachment[];
    allowedActions: Array<{ code: string; requiredFields: string[] }>;
    fieldRules: Record<string, { visible: boolean; readOnly: boolean; required: boolean }>;
    blockedReasons: Array<{ code: string; message: string }>;
    permissions?: { editBasics: boolean; manageParticipants: boolean; delete?: boolean };
    attributes?: FeedbackAttributes;
};
export type SuggestionDetail = FeedbackDetailBase & {
    feedbackType: 'suggestion';
    nodeData: { suggestionEvaluation?: SuggestionEvaluation; confirmation?: SuggestionConfirmation; review?: SuggestionReview };
    nodeResults: { suggestionEvaluation?: FeedbackNodeResult<SuggestionEvaluation>; confirmation?: FeedbackNodeResult<SuggestionConfirmation>; review?: FeedbackNodeResult<SuggestionReview> };
    nodeResultValidity: Partial<Record<'suggestionEvaluation' | 'confirmation' | 'review', FeedbackResultValidity>>;
};
export type IssueDetail = FeedbackDetailBase & {
    feedbackType: 'issue';
    nodeData: { issueEvaluation?: IssueEvaluation; issueProcessing?: IssueProcessing; confirmation?: IssueConfirmation; review?: IssueReview };
    nodeResults: { issueEvaluation?: FeedbackNodeResult<IssueEvaluation>; issueProcessing?: FeedbackNodeResult<IssueProcessing>; confirmation?: FeedbackNodeResult<IssueConfirmation>; review?: FeedbackNodeResult<IssueReview> };
    nodeResultValidity: Partial<Record<'issueEvaluation' | 'issueProcessing' | 'confirmation' | 'review', FeedbackResultValidity>>;
};
export type FeedbackDetail = SuggestionDetail | IssueDetail;
type Snapshot<T> = { data: T; attachmentIds: string[]; linkIds?: string[]; links?: FeedbackLink[]; participants?: FeedbackParticipant[]; handlers?: FeedbackParticipant[] };
type SubmissionBase = { id: string; action: string; submittedBy: string; submittedAt: string; submittedVersion: number; displayVersion?: number; cycleNo: number; nodeAttempt: number; valid: boolean };
export type FeedbackSubmission = SubmissionBase & (
    { moduleKey: 'suggestionEvaluation'; snapshot: Snapshot<SuggestionEvaluation> } |
    { moduleKey: 'issueEvaluation'; snapshot: Snapshot<IssueEvaluation> } |
    { moduleKey: 'issueProcessing'; snapshot: Snapshot<IssueProcessing> } |
    { moduleKey: 'confirmation'; snapshot: Snapshot<SuggestionConfirmation | IssueConfirmation> } |
    { moduleKey: 'review'; snapshot: Snapshot<SuggestionReview | IssueReview> }
);
export type FeedbackHistory = { items: FeedbackSubmission[]; nextCursor: string };
export type FeedbackAttachmentModule = 'description' | 'suggestionEvaluation' | 'issueEvaluation' | 'issueProcessing' | 'confirmation' | 'review';
export type FeedbackAttachmentPage = { list: FeedbackAttachment[]; total: number };
export type FeedbackAttachmentDownload = { url: string; fileName: string; expiresIn: number };
export type FeedbackReturnProcessing = {
    action: 'return_processing';
    expectedVersion: number;
    fields?: { confirmation?: { comment?: string; passed?: false; completed?: boolean } };
};
export type FeedbackActionInput = FeedbackReturnProcessing | {
    action: 'accept';
    expectedVersion: number;
    fields?: { acceptorUserIds: string[] };
} | {
    action: 'resume' | 'terminate' | 'restart' | 'rollback_node';
    expectedVersion: number;
    fields?: never;
} | {
    action: 'submit_processing'; expectedVersion: number;
    fields: { suggestionEvaluation: SuggestionEvaluation; issueProcessing?: never } | { issueProcessing: IssueProcessing; suggestionEvaluation?: never };
} | {
    action: 'submit_issue_evaluation'; expectedVersion: number; fields: { issueEvaluation: IssueEvaluation };
} | {
    action: 'confirm_pass'; expectedVersion: number; fields?: { confirmation?: SuggestionConfirmation | IssueConfirmation };
} | {
    action: 'close'; expectedVersion: number; fields: { review: SuggestionReview | IssueReview };
} | {
    action: 'return_confirmation'; expectedVersion: number; fields?: { review?: SuggestionReview | IssueReview };
} | {
    action: 'suspend'; expectedVersion: number; fields: { suspendReason: string; nextFollowUpAt?: string; issueEvaluation?: IssueEvaluation; suggestionEvaluation?: SuggestionEvaluation };
};
export type FeedbackActionResponse = { operationId: string; detail: FeedbackDetail };
export async function deleteFeedback(id: string, expectedVersion: number, operationKey: string): Promise<{ operationId: string; id: string; deleted: true }> {
    if (!id.trim() || !operationKey.trim()) throw new Error('反馈和操作标识不能为空');
    const { data } = await request.delete<{ operationId: string; id: string; deleted: true }>(`/api/feedbacks/${encodeURIComponent(id)}`, { data: { expectedVersion }, headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true });
    if (!data?.operationId || data.id !== id || data.deleted !== true) throw new Error('反馈删除响应不匹配');
    return data;
}
export type FeedbackBugCreateInput = { bug: CreateBugInput; expectedVersion: number };
export type FeedbackBugCreateResponse = FeedbackActionResponse & { bug: BugDetail; linkId: string };

export async function createFeedbackBug(id: string, input: FeedbackBugCreateInput, operationKey: string): Promise<FeedbackBugCreateResponse> {
    if (!id.trim() || !operationKey.trim()) throw new Error('反馈和操作标识不能为空');
    const { data } = await request.post<FeedbackBugCreateResponse>(`/api/feedbacks/${encodeURIComponent(id)}/bugs`, input, { headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true });
    if (!data?.operationId || data.detail?.id !== id || data.detail.feedbackType !== 'issue' || !data.bug?.id || !data.linkId) throw new Error('反馈 Bug 创建响应不匹配');
    return data;
}
export type FeedbackDraftInput = {
    feedbackSource?: FeedbackSource;
    expectedVersion: number;
    clearLinks?: boolean;
    title?: string;
    description?: string;
    userInfo?: FeedbackUserInfo;
    businessId?: string;
    attributes?: FeedbackAttributes;
    nodeData?: SuggestionDetail['nodeData'] | IssueDetail['nodeData'];
    participants?: Array<{ roleCode: 'TS' | 'PD' | 'QC' | 'TSCheck' | 'PMO' | 'WATCHER'; userId: string }>;
};
export type FeedbackAttachmentWriteResponse = FeedbackActionResponse & { attachment?: FeedbackAttachment };

export async function createFeedback(input: FeedbackCreateInput, operationKey: string): Promise<FeedbackActionResponse> {
    if (!input.spaceId.trim() || !operationKey.trim()) throw new Error('空间和操作标识不能为空');
    const { data } = await request.post<FeedbackActionResponse>('/api/feedbacks', input, { headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true });
    if (!data?.operationId || !data.detail?.id || data.detail.spaceId !== input.spaceId || data.detail.feedbackType !== input.feedbackType) throw new Error('反馈创建响应不匹配');
    return data;
}

export async function bindFeedbackAttachment(id: string, input: { storageObjectId: string; moduleKey: FeedbackAttachmentModule; fileName: string; expectedVersion: number }, operationKey: string): Promise<FeedbackAttachmentWriteResponse> {
    if (!id.trim() || !input.storageObjectId.trim() || !operationKey.trim()) throw new Error('反馈、文件和操作标识不能为空');
    const { data } = await request.post<FeedbackAttachmentWriteResponse>('/api/attachments', { ...input, entityType: 'feedback', entityId: id }, { headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true });
    if (!data?.operationId || data.detail?.id !== id || !data.attachment?.id) throw new Error('反馈附件绑定响应不匹配');
    return data;
}

export async function unbindFeedbackAttachment(id: string, attachmentId: string, expectedVersion: number, operationKey: string): Promise<FeedbackActionResponse> {
    if (!id.trim() || !attachmentId.trim() || !operationKey.trim()) throw new Error('反馈、附件和操作标识不能为空');
    const { data } = await request.delete<FeedbackActionResponse>(`/api/attachments/${encodeURIComponent(attachmentId)}`, { data: { expectedVersion }, headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true });
    if (!data?.operationId || data.detail?.id !== id) throw new Error('反馈附件解绑响应不匹配');
    return data;
}

export async function saveFeedbackDraft(id: string, input: FeedbackDraftInput, operationKey: string): Promise<FeedbackActionResponse> {
    if (!id.trim() || !operationKey.trim()) throw new Error('反馈和操作标识不能为空');
    const { data } = await request.patch<FeedbackActionResponse>(`/api/feedbacks/${encodeURIComponent(id)}`, input, {
        headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true,
    });
    if (!data?.operationId || data.detail?.id !== id) throw new Error('反馈保存响应不匹配');
    return data;
}

export async function fetchFeedbackDetail(id: string, signal?: AbortSignal): Promise<FeedbackDetail> {
    if (!id.trim()) throw new Error('反馈 ID 不能为空');
    const { data } = await request.get<FeedbackDetail>(`/api/feedbacks/${encodeURIComponent(id)}`, { signal, skipErrorToast: true });
    if (!data || data.id !== id || !['suggestion', 'issue'].includes(data.feedbackType)) throw new Error('反馈详情响应不匹配');
    return data;
}

export async function fetchFeedbackHistory(id: string, params: { pageSize?: number; cursor?: string } = {}, signal?: AbortSignal): Promise<FeedbackHistory> {
    if (!id.trim()) throw new Error('反馈 ID 不能为空');
    const { data } = await request.get<FeedbackHistory>(`/api/feedbacks/${encodeURIComponent(id)}/history`, { params, signal, skipErrorToast: true });
    return data;
}

export async function fetchFeedbackAttachments(id: string, params: { moduleKey?: FeedbackAttachmentModule; page?: number; pageSize?: number } = {}, signal?: AbortSignal): Promise<FeedbackAttachmentPage> {
    if (!id.trim()) throw new Error('反馈 ID 不能为空');
    const { data } = await request.get<FeedbackAttachmentPage>('/api/attachments', {
        params: { ...params, entityType: 'feedback', entityId: id }, signal, skipErrorToast: true,
    });
    return data;
}

export async function fetchFeedbackAttachmentDownloadURL(id: string, submissionId?: string, signal?: AbortSignal): Promise<FeedbackAttachmentDownload> {
    if (!id.trim()) throw new Error('附件 ID 不能为空');
    const { data } = await request.get<FeedbackAttachmentDownload>(`/api/attachments/${encodeURIComponent(id)}/download-url`, {
        params: submissionId ? { submissionId } : undefined, signal, skipErrorToast: true,
    });
    return data;
}

export function getFeedbackAttachmentContentUrl(id: string, submissionId?: string): string {
    if (!id.trim()) throw new Error('附件 ID 不能为空');
    const url = getAttachmentContentUrl(id);
    return submissionId ? `${url}?${new URLSearchParams({ submissionId })}` : url;
}

export async function fetchFeedbackAttachmentPreview(id: string, submissionId?: string, signal?: AbortSignal): Promise<{ body: string; mimeType: string }> {
    const { data, headers } = await request.get<Blob>(getFeedbackAttachmentContentUrl(id, submissionId), { responseType: 'blob', signal, skipErrorToast: true });
    const mimeType = String(headers['content-type'] ?? data.type).split(';', 1)[0];
    if (data.size > 20 * 1024 * 1024) throw new Error('附件过大，无法预览');
    const body = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result ?? ''));
        reader.onerror = () => reject(new Error('无法读取附件内容'));
        if (/^(image|video)\//.test(mimeType)) reader.readAsDataURL(data);
        else reader.readAsText(data);
    });
    return { body, mimeType };
}

export async function executeFeedbackAction(id: string, input: FeedbackActionInput, operationKey: string, signal?: AbortSignal): Promise<FeedbackActionResponse> {
    if (!id.trim()) throw new Error('反馈 ID 不能为空');
    if (!operationKey.trim()) throw new Error('操作标识不能为空');
    const { data } = await request.post<FeedbackActionResponse>(`/api/feedbacks/${encodeURIComponent(id)}/actions`, input, {
        headers: { 'Idempotency-Key': operationKey }, signal, skipErrorToast: true,
    });
    if (!data?.operationId || data.detail?.id !== id) throw new Error('反馈动作响应不匹配');
    return data;
}

export async function associateFeedback(id: string, input: { targetType: 'requirement' | 'bug'; targetId: string; expectedVersion: number }, operationKey: string): Promise<FeedbackActionResponse> {
    if (!id.trim() || !input.targetId.trim() || !operationKey.trim()) throw new Error('反馈、关联对象和操作标识不能为空');
    const { data } = await request.post<FeedbackActionResponse>(`/api/feedbacks/${encodeURIComponent(id)}/links`, input, { headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true });
    if (!data?.operationId || data.detail?.id !== id) throw new Error('反馈关联响应不匹配');
    return data;
}

export async function dissociateFeedback(id: string, linkId: string, expectedVersion: number, operationKey: string): Promise<FeedbackActionResponse> {
    if (!id.trim() || !linkId.trim() || !operationKey.trim()) throw new Error('反馈、关联记录和操作标识不能为空');
    const { data } = await request.delete<FeedbackActionResponse>(`/api/feedbacks/${encodeURIComponent(id)}/links/${encodeURIComponent(linkId)}`, { data: { expectedVersion }, headers: { 'Idempotency-Key': operationKey }, skipErrorToast: true });
    if (!data?.operationId || data.detail?.id !== id) throw new Error('反馈解除关联响应不匹配');
    return data;
}
