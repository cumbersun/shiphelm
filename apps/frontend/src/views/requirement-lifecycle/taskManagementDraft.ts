import type { WorkItemReleaseTag } from '@/types/requirementWorkflow';
import type { WorkItemInteractionType } from './workItemInteractionType';
import { serializeWorkItemScheduleDate } from './workItemScheduleDate';

export interface InlineTaskAssigneeOption {
    value: string;
    username: string;
    userKey?: string;
}

export interface InlineTaskSeedItem {
    assigneeUserId?: string;
    assigneeName?: string;
    assigneeUserKey?: string;
    assigneeAvatarUrl?: string;
}

export interface InlineTaskDraft {
    reviewResult?: 'passed' | 'failed' | null;
    releaseTag?: WorkItemReleaseTag | null;
    id: string;
    title: string;
    assigneeUserId?: string;
    assigneeName?: string;
    assigneeUserKey?: string;
    /** 负责人头像，仅用于草稿恢复后的回显；提交时不参与 payload。 */
    assigneeAvatarUrl?: string;
    plannedStartAt?: string | null;
    plannedEndAt?: string | null;
}

export interface InlineTaskCreatePayload {
    review_result?: 'passed' | 'failed' | null;
    release_tag?: WorkItemReleaseTag | null;
    estimate_days?: number;
    requirement_id: string;
    requirement_node_id: string;
    work_item_type: string;
    title: string;
    assignee_user_id: string;
    planned_start_at?: string | null;
    planned_end_at?: string | null;
}

export interface WorkItemSchedulePatchPayload {
    estimate_days?: number | null;
    planned_start_at: string | null;
    planned_end_at: string | null;
}

export interface WorkItemTitlePatchPayload {
    title: string;
}

export interface WorkItemAssigneePatchPayload {
    assignee_user_id: string;
}

export type InlineTaskPayloadResult =
    | { ok: true; payload: InlineTaskCreatePayload }
    | { ok: false; message: string };

export type WorkItemSchedulePatchPayloadResult =
    | WorkItemSchedulePatchPayload
    | { ok: false; message: string };

export type WorkItemTitlePatchPayloadResult =
    | WorkItemTitlePatchPayload
    | { ok: false; message: string };

export type WorkItemAssigneePatchPayloadResult =
    | WorkItemAssigneePatchPayload
    | { ok: false; message: string };

export interface SelectedRequirementNodeLike {
    requirementNodeId?: unknown;
    requirement_node_id?: unknown;
    nodeId?: unknown;
    node_id?: unknown;
    id?: unknown;
    cardId?: unknown;
    card_id?: unknown;
    nodeCode?: unknown;
    node_code?: unknown;
}

function normalizeId(value: unknown): string {
    if (value == null) return '';
    return String(value).trim();
}

export function resolveSelectedRequirementNodeId(card?: SelectedRequirementNodeLike | null): string {
    if (!card) return '';
    const requirementNodeId = normalizeId(card.requirementNodeId) || normalizeId(card.requirement_node_id);
    if (requirementNodeId) return requirementNodeId;

    const nodeId = normalizeId(card.nodeId) || normalizeId(card.node_id);
    if (nodeId) return nodeId;

    const id = normalizeId(card.id);
    const cardIds = [
        normalizeId(card.cardId),
        normalizeId(card.card_id),
        normalizeId(card.nodeCode),
        normalizeId(card.node_code),
    ].filter(Boolean);
    if (id && cardIds.length > 0 && !cardIds.includes(id)) return id;
    return '';
}

export function findRequirementNodeByCode<T extends SelectedRequirementNodeLike>(
    nodes: T[],
    nodeCode?: string | null,
): T | undefined {
    const targetCode = normalizeId(nodeCode);
    if (!targetCode) return undefined;
    return nodes.find((node) => {
        const code = normalizeId(node.nodeCode)
            || normalizeId(node.node_code)
            || normalizeId(node.cardId)
            || normalizeId(node.card_id);
        return code === targetCode;
    });
}

export function shouldPromptCurrentUserTaskCreation({
    enabled,
    currentUserId,
    items,
}: {
    enabled: boolean;
    currentUserId?: string | null;
    items: Array<{ assigneeUserId?: string }>;
}): boolean {
    const userId = normalizeId(currentUserId);
    return Boolean(
        enabled &&
        userId &&
        !items.some((item) => normalizeId(item.assigneeUserId) === userId),
    );
}

export function resolveInlineTaskNodeId({
    currentItemNodeId,
    selectedNodeId,
    selectedCardDetailNodeId,
}: {
    currentItemNodeId?: unknown;
    selectedNodeId?: unknown;
    selectedCardDetailNodeId?: unknown;
}): string {
    return normalizeId(currentItemNodeId)
        || normalizeId(selectedNodeId)
        || normalizeId(selectedCardDetailNodeId);
}

export function buildWorkItemSchedulePatchPayload({
    plannedStartAt,
    plannedEndAt,
    estimateDays,
}: {
    plannedStartAt?: string | null;
    plannedEndAt?: string | null;
    estimateDays?: string | number | null;
}): WorkItemSchedulePatchPayloadResult {
    const start = plannedStartAt?.trim() || null;
    const end = plannedEndAt?.trim() || null;
    if ((start && !end) || (!start && end)) return { ok: false, message: '请选择完整排期' };
    if (!start && !end) return { planned_start_at: null, planned_end_at: null, estimate_days: null };
    const startAt = serializeWorkItemScheduleDate(start, 'start');
    const endAt = serializeWorkItemScheduleDate(end, 'end');
    const days = startAt && endAt ? (Date.parse(endAt.slice(0, 10)) - Date.parse(startAt.slice(0, 10))) / 86_400_000 + 1 : NaN;
    return {
        planned_start_at: startAt,
        planned_end_at: endAt,
        ...(estimateDays == null && Number.isFinite(days) && days >= 1 ? { estimate_days: days } : {}),
    };
}

export function buildWorkItemTitlePatchPayload({
    title,
}: {
    title?: string | null;
}): WorkItemTitlePatchPayloadResult {
    const nextTitle = title?.trim() ?? '';
    if (!nextTitle) return { ok: false, message: '请输入任务名称' };
    return { title: nextTitle };
}

export function buildWorkItemAssigneePatchPayload({
    assigneeUserId,
}: {
    assigneeUserId?: string | null;
}): WorkItemAssigneePatchPayloadResult {
    const nextAssigneeUserId = assigneeUserId?.trim() ?? '';
    if (!nextAssigneeUserId) return { ok: false, message: '请选择负责人' };
    return { assignee_user_id: nextAssigneeUserId };
}

export function createInlineTaskDraft({
    draftId,
    prefillPreferredAssignee = false,
    preferredAssignee,
}: {
    draftId: string;
    prefillPreferredAssignee?: boolean;
    preferredAssignee?: InlineTaskSeedItem;
    fallbackAssignee?: InlineTaskAssigneeOption;
}): InlineTaskDraft {
    return {
        id: draftId,
        title: '',
        ...(prefillPreferredAssignee && preferredAssignee?.assigneeUserId
            ? {
                assigneeUserId: preferredAssignee.assigneeUserId,
                assigneeName: preferredAssignee.assigneeName,
                assigneeUserKey: preferredAssignee.assigneeUserKey,
                ...(preferredAssignee.assigneeAvatarUrl
                    ? { assigneeAvatarUrl: preferredAssignee.assigneeAvatarUrl }
                    : {}),
            }
            : {}),
    };
}

export function buildInlineTaskCreatePayload({
    reqId,
    nodeId,
    draft,
    interactionType,
}: {
    reqId: string;
    nodeId: string;
    draft: InlineTaskDraft;
    interactionType?: WorkItemInteractionType;
}): InlineTaskPayloadResult {
    const title = draft.title.trim();
    const assigneeUserId = draft.assigneeUserId?.trim() ?? '';
    if (!nodeId) return { ok: false, message: '请选择节点' };
    if (!title) return { ok: false, message: '请输入任务名称' };
    if (!assigneeUserId) return { ok: false, message: '请选择负责人' };

    const payload: InlineTaskCreatePayload = {
        requirement_id: reqId,
        requirement_node_id: nodeId,
        work_item_type: 'requirement',
        title,
        assignee_user_id: assigneeUserId,
    };
    if ((!interactionType || interactionType === 'release') && draft.releaseTag !== undefined) payload.release_tag = draft.releaseTag;
    if (interactionType === 'review' && draft.reviewResult !== undefined) payload.review_result = draft.reviewResult;
    if (interactionType === 'release' && draft.plannedEndAt) payload.planned_start_at = serializeWorkItemScheduleDate(draft.plannedEndAt, 'start');
    else if ((!interactionType || interactionType === 'delivery') && draft.plannedStartAt) payload.planned_start_at = serializeWorkItemScheduleDate(draft.plannedStartAt, 'start');
    if (draft.plannedEndAt) payload.planned_end_at = serializeWorkItemScheduleDate(draft.plannedEndAt, 'end');
    const schedule = buildWorkItemSchedulePatchPayload({ plannedStartAt: draft.plannedStartAt, plannedEndAt: draft.plannedEndAt });
    if ((!interactionType || interactionType === 'delivery') && 'estimate_days' in schedule && typeof schedule.estimate_days === 'number') payload.estimate_days = schedule.estimate_days;
    return { ok: true, payload };
}

/** 存进本地草稿的字段。id 是每次新建时现生成的，不进草稿。 */
export type InlineTaskDraftSnapshot = Omit<InlineTaskDraft, 'id'>;

export function toInlineTaskDraftSnapshot(draft: InlineTaskDraft): InlineTaskDraftSnapshot {
    return {
        title: draft.title,
        releaseTag: draft.releaseTag,
        reviewResult: draft.reviewResult,
        assigneeUserId: draft.assigneeUserId,
        assigneeName: draft.assigneeName,
        assigneeUserKey: draft.assigneeUserKey,
        assigneeAvatarUrl: draft.assigneeAvatarUrl,
        plannedStartAt: draft.plannedStartAt,
        plannedEndAt: draft.plannedEndAt,
    };
}

export function fromInlineTaskDraftSnapshot(
    snapshot: InlineTaskDraftSnapshot,
    draftId: string,
): InlineTaskDraft {
    return { ...snapshot, id: draftId, title: snapshot.title ?? '' };
}

/**
 * 判断草稿是否值得保存。
 *
 * 与 baseline（点「新增任务」时生成的初始草稿）比较，而不是简单看字段是否为空：
 * 预填了当前用户做负责人的场景下，一行没动过的草稿同样是「空」的，
 * 存下来会让下次进来凭空多出一行并弹「已恢复」提示。
 */
export function hasInlineTaskDraftContent(
    draft: InlineTaskDraft,
    baseline?: InlineTaskDraftSnapshot,
): boolean {
    const snapshot = toInlineTaskDraftSnapshot(draft);
    if (snapshot.title.trim()) return true;
    if (!baseline) {
        return Boolean(snapshot.assigneeUserId || snapshot.plannedStartAt || snapshot.plannedEndAt || snapshot.releaseTag);
    }
    return (
        (snapshot.assigneeUserId ?? '') !== (baseline.assigneeUserId ?? '')
        || (snapshot.releaseTag ?? '') !== (baseline.releaseTag ?? '')
        || (snapshot.plannedStartAt ?? '') !== (baseline.plannedStartAt ?? '')
        || (snapshot.plannedEndAt ?? '') !== (baseline.plannedEndAt ?? '')
    );
}

export function isInlineTaskDraftSnapshot(value: unknown): value is InlineTaskDraftSnapshot {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
    const snapshot = value as Partial<InlineTaskDraftSnapshot>;
    return typeof snapshot.title === 'string';
}
