import type { BugProgressActivity } from './bugProgressTypes';
import { useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type ActivityObjectType = 'requirement' | 'task' | 'project' | 'bug' | 'mission' | 'feedback';
export type ActivityItemType = 'comment' | 'topic' | 'reply' | 'system_event';
export type ActivityReplyParentItemType = 'comment' | 'topic' | 'reply';
export type ActivityContentFormat = 'markdown';
export const ACTIVITY_COMMENT_CONTENT_MAX_LENGTH = 5000;
export const ACTIVITY_TOPIC_CONTENT_MAX_LENGTH = 2000;
export const ACTIVITY_TOPIC_TITLE_MAX_LENGTH = 100;

export type ActivityCollabTargets = {
    state: 'bound' | 'unbound' | 'unavailable';
    groups: { chatId: string; name: string }[];
};
export type ActivityCollabStatus = {
    failure?: string;
    targets: { chatId: string; name: string; generation: number; state: 'pending' | 'sending' | 'sent' | 'failed' | 'unknown'; sentAt?: number; failure?: string }[];
};
export type ActivityCollabPublishInput = {
    clientRequestId?: string;
    collabSync?: { targetChatIds: string[] };
};

export type ActivityActor = {
    id: string;
    type: 'user' | 'system' | string;
    name: string;
    avatarUrl?: string;
    userKey?: string;
    systemKey?: string;
};

export type ActivityMentionUser = {
    id: string;
    userKey?: string;
    username: string;
    avatarUrl?: string;
};

export type ActivityRichTextContent = {
    format: ActivityContentFormat;
    raw: string;
};

export type ActivityAttachmentInput = {
    storageObjectId: string;
    fileName: string;
    fileSize: number;
    contentType: string;
    /** 预上传返回的 CDN URL；仅前端用于 @Abee limen 桥接，提交评论 API 时不传。 */
    sourceUrl?: string;
    /** 预上传返回的平台 URL，仅前端用于 @Abee 图片 platform_url；不提交 activity API。 */
    downloadUrl?: string;
    /** 用户选中的原始 File，仅前端用于 @Abee 直传 limen；不提交 activity API。 */
    localFile?: File;
};

export type ActivityAttachment = {
    id: string;
    storageObjectId?: string;
    fileName: string;
    fileSize: number;
    contentType: string;
    createdAt: number;
};

export type ActivityItemPermissions = {
    canReply: boolean;
    canEdit: boolean;
    canDelete: boolean;
};

export type ActivityReplyTarget = {
    id: string;
    author: ActivityActor;
};

export type ActivityReply = {
    id: string;
    parentItemId: string;
    parentItemType: ActivityReplyParentItemType | 'system_event';
    objectType: ActivityObjectType;
    objectId: string;
    author: ActivityActor;
    content: ActivityRichTextContent;
    mentionedUsers?: ActivityMentionUser[];
    attachments?: ActivityAttachment[];
    createdAt: number;
    updatedAt: number;
    edited?: boolean;
    deletedAt?: number | null;
    replyTo?: ActivityReplyTarget;
    permissions: ActivityItemPermissions;
};

export type ActivityDisplayValueType =
    | 'text'
    | 'status'
    | 'priority'
    | 'user'
    | 'date'
    | 'date_range'
    | 'iteration'
    | 'relation'
    | 'reason';

export type ActivityDisplayUser = {
    id?: string;
    name: string;
    avatarUrl?: string;
    userKey?: string;
};

export type ActivityDisplaySnapshot = {
    type: ActivityDisplayValueType | string;
    raw?: unknown;
    display: string;
    colorToken?: string;
    icon?: string;
    user?: ActivityDisplayUser;
    users?: ActivityDisplayUser[];
    startAt?: string;
    endAt?: string;
    /** Feedback relation navigation, revalidated by the server for this viewer. */
    relationTarget?: { objectType: 'requirement' | 'bug'; objectId: string; spaceId: string };
};

export type ActivityEventSentenceTemplate = 'action' | 'from_to' | 'set' | 'clear' | 'range' | 'append';

export type ActivityEventSentence = {
    template: ActivityEventSentenceTemplate | string;
    verb: string;
    connector?: string;
};

export type ActivityFieldChange = {
    field: string;
    label?: string;
    oldValue?: unknown;
    newValue?: unknown;
    oldDisplay?: ActivityDisplaySnapshot;
    newDisplay?: ActivityDisplaySnapshot;
};

export type ActivityEventDetail = {
    sentence?: ActivityEventSentence;
    changes?: ActivityFieldChange[];
    detailTarget?: Record<string, unknown>;
    /** 项目进展 topic 的健康度，后端以 detail.riskType 返回。 */
    riskType?: string;
};

export type ActivityTimelineItem = {
    collabSync?: ActivityCollabStatus;
    id: string;
    objectType: ActivityObjectType;
    objectId: string;
    itemType: ActivityItemType;
    occurredAt: number;
    createdAt: number;
    sequence?: number;
    visibility?: {
        visible: boolean;
        hiddenReason?: string;
    };
    permissions?: ActivityItemPermissions;
    replyCount?: number;
    replyPreview?: ActivityReply[];
    author?: ActivityActor;
    actor?: ActivityActor;
    content?: ActivityRichTextContent;
    mentionedUsers?: ActivityMentionUser[];
    attachments?: ActivityAttachment[];
    updatedAt?: number;
    edited?: boolean;
    deletedAt?: number | null;
    title?: string;
    /** 话题子类型；项目进展固定为 progress。 */
    subType?: string;
    status?: 'open' | 'resolved' | string;
    eventType?: string;
    actionType?: string;
    summary?: string;
    detail?: ActivityEventDetail;
    detailTarget?: unknown;
    reason?: string;
    source?: string;
    origin?: {
        type: 'task_progress_comment' | 'task_progress_daily' | string;
        refId: string;
    };
    taskProgress?: {
        resultId: string;
        resultType: string;
        urgency: 'RED' | 'YELLOW' | 'GREEN' | 'NONE' | string;
        nextHandlerUserId: string;
        actionRequired: boolean;
        actionCode: string;
        actionText: string;
        reasonText: string;
        evidenceCommentIds: string[];
        evaluatedAt: string;
        triggerLocalDate?: string;
        aiPluginStatus: string;
        feedback?: 'AGREE' | 'DISAGREE' | null;
    };
    bugProgress?: BugProgressActivity;
};

export type ActivityTimelinePermissions = {
    canView: boolean;
    canComment: boolean;
    canCreateTopic: boolean;
    canReply: boolean;
    canMention: boolean;
    canViewSystemEvents: boolean;
};

export type ActivityTimelineResponse = {
    collabSyncTargets?: ActivityCollabTargets;
    objectType: ActivityObjectType;
    objectId: string;
    requirementId?: string;
    spaceId?: string;
    items: ActivityTimelineItem[];
    nextCursor?: string;
    hasMore: boolean;
    permissions: ActivityTimelinePermissions;
    serverTime?: number;
};

export type ActivityRepliesResponse = {
    parentItemType: ActivityReplyParentItemType;
    itemId: string;
    replies: ActivityReply[];
    nextCursor?: string;
    hasMore: boolean;
};

export type ActivityAttachmentURLResponse = {
    url: string;
};

export async function fetchActivityAttachmentDownloadURL(attachmentId: string) {
    const encodedId = encodeURIComponent(attachmentId);
    const { data } = await request.get<ActivityAttachmentURLResponse>(
        `/api/activity/attachments/${encodedId}/download-url`,
    );
    return data;
}

/** 同源拉取附件字节（避免浏览器直连签名 CDN URL 的 CORS）。 */
export async function fetchActivityAttachmentContentAsFile(
    attachmentId: string,
    fileName: string,
    contentType?: string,
): Promise<File> {
    const encodedId = encodeURIComponent(attachmentId);
    const { data } = await request.get<Blob>(
        `/api/activity/attachments/${encodedId}/content`,
        {
            responseType: 'blob',
            skipErrorToast: true,
            // 编辑评论把已有附件转给 Abee 时可能较大，略放宽超时。
            timeout: 120_000,
        },
    );
    const type = (data.type && data.type !== 'application/octet-stream'
        ? data.type
        : contentType)
        || 'application/octet-stream';
    return new File([data], fileName, { type });
}

export type ActivityStorageObjectStatus = {
    id: string;
    status: string;
};

/** 查询当前用户拥有的 storage object 状态（提交前判断是否仍为 draft）。 */
export async function fetchActivityStorageObjectStatus(
    storageObjectId: string,
): Promise<ActivityStorageObjectStatus> {
    const encodedId = encodeURIComponent(storageObjectId);
    const { data } = await request.get<ActivityStorageObjectStatus>(
        `/api/activity/storage-objects/${encodedId}`,
        { skipErrorToast: true },
    );
    return data;
}

export type ActivityTimelineQueryOptions = {
    includeCollabSyncTargets?: boolean;
    includeSystemEvents?: boolean;
    includeReplyPreview?: boolean;
    replyPreviewLimit?: number;
    itemTypes?: ActivityItemType[];
    pageSize?: number;
};

export type ActivityTimelineQueryInput = ActivityTimelineQueryOptions & {
    objectType: ActivityObjectType;
    objectId: string;
    cursor?: string;
};

export type CreateActivityCommentInput = ActivityCollabPublishInput & {
    objectType: ActivityObjectType;
    objectId: string;
    content: string;
    contentFormat: 'markdown';
    mentionedUserIds: string[];
    attachments?: ActivityAttachmentInput[];
    /** 为 abee 时后端将作者记为系统角色 Abee */
    userType?: 'abee' | string;
};

export type CreateActivityTopicInput = CreateActivityCommentInput & {
    title: string;
    subType?: string;
    riskType?: string;
};

export type CreateActivityReplyInput = {
    clientRequestId?: string;
    parentItemType: ActivityReplyParentItemType;
    itemId: string;
    objectType: ActivityObjectType;
    objectId: string;
    content: string;
    contentFormat: 'markdown';
    mentionedUserIds: string[];
    attachments?: ActivityAttachmentInput[];
    /** 为 abee 时后端将作者记为系统角色 Abee */
    userType?: 'abee' | string;
};

export type UpdateActivityCommentInput = CreateActivityCommentInput & {
    id: string;
    retainedAttachmentIds?: string[];
};

export type UpdateActivityTopicInput = {
    id: string;
    objectType: ActivityObjectType;
    objectId: string;
    title?: string;
    content?: string;
    contentFormat?: 'markdown';
    mentionedUserIds?: string[];
    /** 项目进展 topic 的健康度 */
    riskType?: string;
    status?: 'open' | 'resolved';
};

export type UpdateActivityReplyInput = {
    id: string;
    objectType: ActivityObjectType;
    objectId: string;
    parentItemType: ActivityReplyParentItemType;
    parentItemId: string;
    content: string;
    contentFormat: 'markdown';
    mentionedUserIds: string[];
    attachments?: ActivityAttachmentInput[];
    retainedAttachmentIds?: string[];
};

export type ActivityItemReference = {
    id: string;
    objectType: ActivityObjectType;
    objectId: string;
};

export type ActivityReplyReference = ActivityItemReference & {
    parentItemType: ActivityReply['parentItemType'];
    parentItemId: string;
};

export type ListActivityRepliesInput = {
    parentItemType: ActivityReplyParentItemType;
    itemId: string;
    cursor?: string;
    pageSize?: number;
};

export const DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS = 6_000;

const REQUIREMENT_PATCH_ACTIVITY_REFRESH_FIELDS = [
    'status',
    'members',
    'creatorId',
    'owner_user_id',
    'ownerUserId',
    'priority',
    'iterationId',
    'expectedGoLive',
    'relatedRequirementIds',
] as const;

const BUG_PATCH_ACTIVITY_REFRESH_FIELDS = [
    'severity',
    'bugType',
    'clientType',
    'discoveryMethod',
    'discoveryPhase',
    'reproducible',
    'autoSource',
    'requirementId',
    'iterationId',
    'primaryBusinessId',
    'assigneeUserIds',
    'watchers',
    'note',
    'retrospective',
] as const;

export function bugPatchShouldRefreshActivityTimeline(patch: object): boolean {
    return BUG_PATCH_ACTIVITY_REFRESH_FIELDS.some((field) => field in patch);
}

export function requirementPatchShouldRefreshActivityTimeline(patch: object): boolean {
    return REQUIREMENT_PATCH_ACTIVITY_REFRESH_FIELDS.some((field) => field in patch);
}

const DEFAULT_ACTIVITY_PAGE_SIZE = 20;

function activityTimelineOptionsKey(options: ActivityTimelineQueryOptions = {}) {
    return {
        ...(options.includeCollabSyncTargets ? { includeCollabSyncTargets: true } : {}),
        includeSystemEvents: options.includeSystemEvents ?? true,
        includeReplyPreview: options.includeReplyPreview ?? true,
        replyPreviewLimit: options.replyPreviewLimit ?? 3,
        itemTypes: options.itemTypes?.join(',') ?? '',
        pageSize: options.pageSize ?? DEFAULT_ACTIVITY_PAGE_SIZE,
    };
}

export function activityTimelineKey(
    objectType: ActivityObjectType,
    objectId: string,
    options: ActivityTimelineQueryOptions = {},
) {
    return ['activity-timeline', objectType, objectId, activityTimelineOptionsKey(options)] as const;
}

export function activityRepliesKey(parentItemType: ActivityReplyParentItemType, itemId: string, pageSize = DEFAULT_ACTIVITY_PAGE_SIZE) {
    return ['activity-replies', parentItemType, itemId, { pageSize }] as const;
}

function buildActivityTimelineParams(input: ActivityTimelineQueryInput) {
    const params: Record<string, string | number | boolean> = {
        objectType: input.objectType,
        objectId: input.objectId,
        includeSystemEvents: input.includeSystemEvents ?? true,
        includeReplyPreview: input.includeReplyPreview ?? true,
        replyPreviewLimit: input.replyPreviewLimit ?? 3,
        pageSize: input.pageSize ?? DEFAULT_ACTIVITY_PAGE_SIZE,
    };
    if (input.includeCollabSyncTargets) params.includeCollabSyncTargets = 'true';
    if (input.cursor) params.cursor = input.cursor;
    if (input.itemTypes?.length) params.itemTypes = input.itemTypes.join(',');
    return params;
}

export async function fetchActivityTimeline(input: ActivityTimelineQueryInput) {
    const { data } = await request.get<ActivityTimelineResponse>('/api/activity/timeline', {
        params: buildActivityTimelineParams(input),
    });
    return data;
}

export function useActivityTimelineQuery(
    objectType: ActivityObjectType,
    objectId: string,
    options: ActivityTimelineQueryOptions = {},
) {
    return useQuery({
        queryKey: activityTimelineKey(objectType, objectId, options),
        queryFn: () => fetchActivityTimeline({ objectType, objectId, ...options }),
        enabled: Boolean(objectId),
        // C-1（REQ-3774）：协作型数据逐个打开聚焦刷新。
        // 全局默认仍是 refetchOnWindowFocus:false，不在这里翻全局开关——
        // 那会让每一个 query 都在切回标签页时重打一遍，代价远大于收益。
        // 这一条是止血：真正的外部变更感知走 SSE（C-3），探针（C-2）兜底；
        // 三档都在，用户切走再切回来这个最常见的场景不必等 30 秒。
        refetchOnWindowFocus: true,
    });
}

function isActivityCollabSending(status?: ActivityCollabStatus) {
    return Boolean(status?.targets.some((target) => target.state === 'pending' || target.state === 'sending'));
}

export function useActivityTimelineInfiniteQuery(
    input: Omit<ActivityTimelineQueryInput, 'cursor'>,
    enabled = true,
) {
    return useInfiniteQuery({
        queryKey: activityTimelineKey(input.objectType, input.objectId, input),
        queryFn: ({ pageParam }) => fetchActivityTimeline({ ...input, cursor: pageParam }),
        initialPageParam: undefined as string | undefined,
        getNextPageParam: (lastPage) => (lastPage.hasMore ? lastPage.nextCursor : undefined),
        refetchInterval: (query) => input.includeCollabSyncTargets && query.state.data?.pages.some((page) =>
            page.items.some((item) => isActivityCollabSending(item.collabSync))) ? 3000 : false,
        enabled: Boolean(input.objectId) && enabled,
    });
}

export async function listActivityReplies(input: ListActivityRepliesInput) {
    const params: Record<string, string | number> = {
        pageSize: input.pageSize ?? DEFAULT_ACTIVITY_PAGE_SIZE,
    };
    if (input.cursor) params.cursor = input.cursor;
    const { data } = await request.get<ActivityRepliesResponse>(
        `/api/activity/items/${encodeURIComponent(input.parentItemType)}/${encodeURIComponent(input.itemId)}/replies`,
        { params },
    );
    return data;
}

export async function fetchAllActivityTimeline(
    objectType: ActivityObjectType,
    objectId: string,
    options: ActivityTimelineQueryOptions = {},
): Promise<ActivityTimelineItem[]> {
    const all: ActivityTimelineItem[] = [];
    let cursor: string | undefined;
    do {
        const page = await fetchActivityTimeline({
            objectType,
            objectId,
            cursor,
            pageSize: 50,
            ...options,
        });
        all.push(...(page.items ?? []));
        cursor = page.hasMore ? page.nextCursor : undefined;
    } while (cursor);
    return all;
}

export async function fetchAllActivityReplies(
    parentItemType: ActivityReplyParentItemType,
    itemId: string,
): Promise<ActivityReply[]> {
    const all: ActivityReply[] = [];
    let cursor: string | undefined;
    do {
        const page = await listActivityReplies({ parentItemType, itemId, cursor, pageSize: 50 });
        all.push(...(page.replies ?? []));
        cursor = page.hasMore ? page.nextCursor : undefined;
    } while (cursor);
    return all;
}

export function useActivityRepliesInfiniteQuery(
    input: Omit<ListActivityRepliesInput, 'cursor'>,
    enabled = true,
) {
    const pageSize = input.pageSize ?? DEFAULT_ACTIVITY_PAGE_SIZE;
    return useInfiniteQuery({
        queryKey: activityRepliesKey(input.parentItemType, input.itemId, pageSize),
        queryFn: ({ pageParam }) => listActivityReplies({ ...input, cursor: pageParam }),
        initialPageParam: undefined as string | undefined,
        getNextPageParam: (lastPage) => (lastPage.hasMore ? lastPage.nextCursor : undefined),
        enabled: Boolean(input.itemId) && enabled,
    });
}

export function invalidateActivityTimeline(queryClient: QueryClient, objectType: ActivityObjectType, objectId: string) {
    if (!objectId) return;
    void queryClient.invalidateQueries({
        queryKey: ['activity-timeline', objectType, objectId],
    });
}

type ProjectDetailCache = import('@/api/requirementApi').Project;

/** 项目进展写入后仅合并 healthStatus，避免整包 refetch 覆盖侧栏其它字段。 */
export function patchProjectDetailHealthStatus(
    queryClient: QueryClient,
    projectId: string,
    healthStatus?: string | null,
) {
    const normalized = healthStatus?.trim();
    if (!projectId.trim() || !normalized) return;
    queryClient.setQueryData<ProjectDetailCache>(['project-detail', projectId], (current) => (
        current && current.id === projectId
            ? { ...current, healthStatus: normalized }
            : current
    ));
}

/** 删除进展后从详情接口读取最新 healthStatus，仍只回写该字段。 */
export async function refreshProjectDetailHealthStatusOnly(
    queryClient: QueryClient,
    projectId: string,
) {
    if (!projectId.trim()) return;
    const { fetchProjectDetail } = await import('@/api/requirementApi');
    const fresh = await fetchProjectDetail(projectId);
    queryClient.setQueryData<ProjectDetailCache>(['project-detail', projectId], (current) => {
        if (!current || current.id !== projectId) return fresh;
        return { ...current, healthStatus: fresh.healthStatus };
    });
}

export function scheduleActivityTimelineRefresh(
    queryClient: QueryClient,
    objectType: ActivityObjectType,
    objectId: string | undefined | null,
    delayMs = DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS,
) {
    if (!objectId) return undefined;
    const queryKey = ['activity-timeline', objectType, objectId] as const;
    return globalThis.setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey, refetchType: 'none' });
        void queryClient.refetchQueries({ queryKey, type: 'active' });
    }, delayMs);
}

/**
 * 兜底刷新：不指定对象，把所有动态时间线整组重取。
 *
 * REQ-2847 发布后实测：Abee 走 limen 发评论时，`codrive.activity.save` 的 `object_id`
 * 传的是**编号**（`REQ-2382`），而这里的 queryKey 用的是稳定 UUID，
 * 精确失效（scheduleActivityTimelineRefresh）永远打不中，评论必须手动刷新才出现。
 *
 * 编号→UUID 的反查要在前端再造一套解析，代价和风险都比"多刷一次"大得多：
 * 页面上同时挂着的动态时间线通常只有一条（当前抽屉/详情页），
 * 整组重取的实际开销约等于精确重取。所以这里选择宁可多刷。
 *
 * 仍然只对 active 查询 refetch，后台缓存只标脏不请求，避免把不在屏幕上的实体也拉一遍。
 */
export function scheduleAllActivityTimelinesRefresh(
    queryClient: QueryClient,
    delayMs = DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS,
) {
    const queryKey = ['activity-timeline'] as const;
    return globalThis.setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey, refetchType: 'none' });
        void queryClient.refetchQueries({ queryKey, type: 'active' });
    }, delayMs);
}

export async function syncActivityCollab(
    itemId: string,
    targetChatIds: string[],
    retryGenerations?: Record<string, number>,
) {
    const { data } = await request.post<ActivityCollabStatus>(
        `/api/activity/items/comment/${encodeURIComponent(itemId)}/collab-sync`,
        { targetChatIds, retryGenerations },
    );
    return data;
}

export function useCreateActivityCommentMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: CreateActivityCommentInput) => {
            const { data } = await request.post<{ item: ActivityTimelineItem }>('/api/activity/comments', input);
            return data;
        },
        onSuccess: (_data, input) => invalidateActivityTimeline(queryClient, input.objectType, input.objectId),
    });
}

export function useCreateActivityTopicMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: CreateActivityTopicInput) => {
            const { data } = await request.post<{ item: ActivityTimelineItem }>('/api/activity/topics', input);
            return data;
        },
        onSuccess: (_data, input) => {
            invalidateActivityTimeline(queryClient, input.objectType, input.objectId);
            if (input.objectType === 'project' && input.subType === 'progress') {
                patchProjectDetailHealthStatus(queryClient, input.objectId, input.riskType);
            }
        },
    });
}

export function useCreateActivityReplyMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: CreateActivityReplyInput) => {
            const { parentItemType, itemId, objectType: _objectType, objectId: _objectId, ...payload } = input;
            const { data } = await request.post<{ reply: ActivityReply }>(
                `/api/activity/items/${encodeURIComponent(parentItemType)}/${encodeURIComponent(itemId)}/replies`,
                payload,
            );
            return data;
        },
        onSuccess: (_data, input) => {
            invalidateActivityTimeline(queryClient, input.objectType, input.objectId);
            void queryClient.refetchQueries({
                queryKey: ['activity-replies', input.parentItemType, input.itemId],
                type: 'active',
            });
        },
    });
}

export function useUpdateActivityCommentMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, objectType: _objectType, objectId: _objectId, ...payload }: UpdateActivityCommentInput) => {
            const { data } = await request.patch<{ item: ActivityTimelineItem }>(
                `/api/activity/comments/${encodeURIComponent(id)}`,
                payload,
            );
            return data;
        },
        onSuccess: (_data, input) => invalidateActivityTimeline(queryClient, input.objectType, input.objectId),
    });
}

export function useUpdateActivityTopicMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, objectType: _objectType, objectId: _objectId, ...payload }: UpdateActivityTopicInput) => {
            const { data } = await request.patch<{ item: ActivityTimelineItem }>(
                `/api/activity/topics/${encodeURIComponent(id)}`,
                payload,
            );
            return data;
        },
        onSuccess: (_data, input) => {
            invalidateActivityTimeline(queryClient, input.objectType, input.objectId);
            if (input.objectType === 'project' && input.riskType !== undefined) {
                patchProjectDetailHealthStatus(queryClient, input.objectId, input.riskType);
            }
        },
    });
}

export function useResolveActivityTopicMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: ActivityItemReference) => {
            const { data } = await request.patch<{ item: ActivityTimelineItem }>(
                `/api/activity/topics/${encodeURIComponent(input.id)}`,
                { status: 'resolved' },
            );
            return data;
        },
        onSuccess: (_data, input) => invalidateActivityTimeline(queryClient, input.objectType, input.objectId),
    });
}

export function useUpdateActivityReplyMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, objectType: _objectType, objectId: _objectId, parentItemType: _parentItemType, parentItemId: _parentItemId, ...payload }: UpdateActivityReplyInput) => {
            const { data } = await request.patch<{ reply: ActivityReply }>(
                `/api/activity/replies/${encodeURIComponent(id)}`,
                payload,
            );
            return data;
        },
        onSuccess: (_data, input) => {
            invalidateActivityTimeline(queryClient, input.objectType, input.objectId);
            void queryClient.invalidateQueries({
                queryKey: ['activity-replies', input.parentItemType, input.parentItemId],
            });
        },
    });
}

export function useDeleteActivityCommentMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: ActivityItemReference) => {
            await request.delete(`/api/activity/comments/${encodeURIComponent(input.id)}`);
            return input;
        },
        onSuccess: (input) => invalidateActivityTimeline(queryClient, input.objectType, input.objectId),
    });
}

export function useDeleteActivityTopicMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: ActivityItemReference) => {
            await request.delete(`/api/activity/topics/${encodeURIComponent(input.id)}`);
            return input;
        },
        onSuccess: (input) => {
            invalidateActivityTimeline(queryClient, input.objectType, input.objectId);
            if (input.objectType === 'project') {
                void refreshProjectDetailHealthStatusOnly(queryClient, input.objectId);
            }
        },
    });
}

export function useDeleteActivityReplyMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: ActivityReplyReference) => {
            await request.delete(`/api/activity/replies/${encodeURIComponent(input.id)}`);
            return input;
        },
        onSuccess: (input) => {
            invalidateActivityTimeline(queryClient, input.objectType, input.objectId);
            void queryClient.invalidateQueries({
                queryKey: ['activity-replies', input.parentItemType, input.parentItemId],
            });
        },
    });
}

export function useTaskProgressFeedbackMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: { commentId: string; value: 'AGREE' | 'DISAGREE' | null; objectType: ActivityObjectType; objectId: string }) => {
            await request.put(`/api/task-progress/comments/${encodeURIComponent(input.commentId)}/feedback`, { value: input.value });
            return input;
        },
        onSuccess: (input) => invalidateActivityTimeline(queryClient, input.objectType, input.objectId),
    });
}
