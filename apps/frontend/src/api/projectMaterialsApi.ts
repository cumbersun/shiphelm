import { useMutation } from '@tanstack/react-query';
import { request } from '@/utils/request';

/** 与后端 maxProjectMaterialBytes（50 MiB）一致。 */
export const PROJECT_MATERIAL_MAX_UPLOAD_BYTES = 50 * 1024 * 1024;
export const PROJECT_MATERIAL_MAX_UPLOAD_SIZE_LABEL = '50MB';

/**
 * 物料上传响应（POST /api/projects/materials）。
 * 后端把文件落到 S3，前端拿到 `url`（CDN/S3 公开直链）即可直接插入富文本。
 */
export interface UploadProjectMaterialResponse {
    url: string;
    object_key: string;
    bucket: string;
    file_name: string;
    content_type: string;
    size_bytes: number;
    checksum: string;
    storage_object_id: string;
    project_id: string;
}

type UploadActivityAttachmentOptions = Pick<UploadProjectMaterialOptions, 'projectId' | 'entityType' | 'entityId'> & {
    category?: string | null;
    signal?: AbortSignal;
};

/**
 * Uploads activity attachments and inline media through the unified pre-upload
 * endpoint. Backend routing distinguishes true attachments from inline media by
 * `category`.
 */
export async function uploadActivityAttachment(
    file: File,
    options: UploadActivityAttachmentOptions = {},
): Promise<UploadProjectMaterialResponse> {
    const form = new FormData();
    form.append('file', file);
    form.append('category', options.category?.trim() || 'activity-attachment');
    const projectId = options.projectId?.trim();
    if (projectId) form.append('projectId', projectId);
    const entityType = options.entityType?.trim();
    if (entityType) form.append('entityType', entityType);
    const entityId = options.entityId?.trim();
    if (entityId) form.append('entityId', entityId);
    const { data } = await request.post<UploadProjectMaterialResponse>(
        '/api/activity/attachments:pre-upload',
        form,
        { headers: { 'Content-Type': 'multipart/form-data' }, signal: options.signal },
    );
    return data;
}

export interface UploadProjectMaterialOptions {
    projectId?: string | null;
    category?: string | null;
    entityType?: string | null;
    entityId?: string | null;
}

type UploadProjectMaterialRequestOptions = UploadProjectMaterialOptions & {
    signal?: AbortSignal;
};

/** 上传单个文件到通用物料桶；传入 projectId 时后端默认会按项目归属发 webhook。 */
export async function uploadProjectMaterial(
    file: File,
    options: UploadProjectMaterialRequestOptions | string = {},
): Promise<UploadProjectMaterialResponse> {
    const form = new FormData();
    form.append('file', file);
    const normalized = typeof options === 'string' ? { projectId: options } : options;
    const signal = typeof options === 'string' ? undefined : options.signal;
    const projectId = normalized.projectId?.trim();
    if (projectId) form.append('projectId', projectId);
    const category = normalized.category?.trim();
    if (category) form.append('category', category);
    const entityType = normalized.entityType?.trim();
    if (entityType) form.append('entityType', entityType);
    const entityId = normalized.entityId?.trim();
    if (entityId) form.append('entityId', entityId);
    const { data } = await request.post<UploadProjectMaterialResponse>(
        '/api/projects/materials',
        form,
        { headers: { 'Content-Type': 'multipart/form-data' }, signal },
    );
    return data;
}

/** @deprecated 使用 uploadProjectMaterial 直接调用，避免 useMutation 单实例并发回调丢失问题。 */
export function useUploadProjectMaterialMutation() {
    return useMutation({ mutationFn: (file: File) => uploadProjectMaterial(file) });
}
