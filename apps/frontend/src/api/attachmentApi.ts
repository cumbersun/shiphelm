import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export const REQUIREMENT_ATTACHMENT_ENTITY_TYPE = 'requirement';
export const REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY = 'requirement-attachment';
export const REQUIREMENT_ATTACHMENT_MAX_COUNT = 10;
export const PROJECT_ATTACHMENT_ENTITY_TYPE = 'project';
export const PROJECT_ATTACHMENT_UPLOAD_CATEGORY = 'project-attachment';

export interface AttachmentItem {
    id: string;
    entityType: string;
    entityId: string;
    fileUrl: string;
    fileName?: string;
    createdAt: string;
}

export interface AttachmentsPageData {
    list: AttachmentItem[];
    total: number;
}

export interface CreateAttachmentInput {
    entityType: string;
    entityId: string;
    fileUrl: string;
    fileName?: string;
}

const attachmentDeleteRequests = new Map<string, Promise<void>>();
const deletedAttachmentIds = new Set<string>();

export async function fetchAttachments(params: {
    entityType: string;
    entityId: string;
    page?: number;
    pageSize?: number;
}): Promise<AttachmentsPageData> {
    const sp = new URLSearchParams();
    sp.set('entityType', params.entityType);
    sp.set('entityId', params.entityId);
    if (params.page != null) sp.set('page', String(params.page));
    if (params.pageSize != null) sp.set('pageSize', String(params.pageSize));
    const { data } = await request.get<AttachmentsPageData>(`/api/attachments?${sp.toString()}`);
    return data;
}

export async function createAttachment(input: CreateAttachmentInput): Promise<AttachmentItem> {
    const { data } = await request.post<AttachmentItem>('/api/attachments', input);
    return data;
}

/**
 * 全局合并同一附件的并发删除。
 * 组件重挂载或页面存在多个附件列表实例时，也只会发送一次 DELETE。
 */
export function deleteAttachment(id: string): Promise<void> {
    if (deletedAttachmentIds.has(id)) return Promise.resolve();

    const existing = attachmentDeleteRequests.get(id);
    if (existing) return existing;

    const pending = request
        .delete(`/api/attachments/${encodeURIComponent(id)}`)
        .then(() => {
            deletedAttachmentIds.add(id);
        })
        .finally(() => {
            attachmentDeleteRequests.delete(id);
        });
    attachmentDeleteRequests.set(id, pending);
    return pending;
}

export function getAttachmentContentUrl(id: string): string {
    return `/api/attachments/${encodeURIComponent(id)}/content`;
}

export function attachmentsQueryKey(entityType: string, entityId: string) {
    return ['attachments', entityType, entityId] as const;
}

export function useAttachmentsQuery(entityType: string, entityId: string, options?: { enabled?: boolean }) {
    return useQuery({
        queryKey: attachmentsQueryKey(entityType, entityId),
        queryFn: () => fetchAttachments({
            entityType,
            entityId,
            pageSize: REQUIREMENT_ATTACHMENT_MAX_COUNT,
        }),
        enabled: Boolean(entityType) && Boolean(entityId) && (options?.enabled ?? true),
        staleTime: 10_000,
    });
}

export function useDeleteAttachmentsMutation(entityType: string, entityId: string) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: (attachmentId: string) => deleteAttachment(attachmentId),
        onSuccess: async () => {
            await queryClient.invalidateQueries({ queryKey: attachmentsQueryKey(entityType, entityId) });
        },
    });
}

export function requirementAttachmentsQueryKey(requirementId: string) {
    return attachmentsQueryKey(REQUIREMENT_ATTACHMENT_ENTITY_TYPE, requirementId);
}

export function useRequirementAttachmentsQuery(requirementId: string, options?: { enabled?: boolean }) {
    return useAttachmentsQuery(REQUIREMENT_ATTACHMENT_ENTITY_TYPE, requirementId, options);
}

export function useDeleteRequirementAttachmentMutation(requirementId: string) {
    return useDeleteAttachmentsMutation(REQUIREMENT_ATTACHMENT_ENTITY_TYPE, requirementId);
}
