import {
    fetchActivityStorageObjectStatus,
    type ActivityAttachmentInput,
} from '@/api/activityApi';
import { uploadActivityAttachment } from '@/api/projectMaterialsApi';

export type EnsureActivityAttachmentDraftOptions = {
    objectType?: string;
    objectId?: string;
};

function isDraftStatus(status: string): boolean {
    return status.trim().toLowerCase() === 'draft';
}

async function rePreUploadAttachment(
    attachment: ActivityAttachmentInput,
    options: EnsureActivityAttachmentDraftOptions,
): Promise<ActivityAttachmentInput> {
    const file = attachment.localFile;
    if (!file) {
        throw new Error(`附件 ${attachment.fileName} 已被使用，请重新上传后再发送`);
    }
    const uploaded = await uploadActivityAttachment(file, {
        entityType: options.objectType,
        entityId: options.objectId,
    });
    return {
        storageObjectId: uploaded.storage_object_id,
        fileName: uploaded.file_name || attachment.fileName,
        fileSize: uploaded.size_bytes || attachment.fileSize,
        contentType: uploaded.content_type || attachment.contentType,
        localFile: file,
        ...(uploaded.url ? { downloadUrl: uploaded.url, sourceUrl: uploaded.url } : {}),
    };
}

/**
 * 提交评论/回复前：已绑定（非 draft）的 storage object 不能再次 bind。
 * 有 localFile 时强制重新 pre-upload 拿新的 draft id；否则提示用户重选文件。
 */
export async function ensureActivityAttachmentsAreDraft(
    attachments: ActivityAttachmentInput[],
    options: EnsureActivityAttachmentDraftOptions = {},
): Promise<ActivityAttachmentInput[]> {
    if (attachments.length === 0) return [];
    const refreshed: ActivityAttachmentInput[] = [];
    for (const attachment of attachments) {
        const storageObjectId = attachment.storageObjectId?.trim();
        if (!storageObjectId) {
            refreshed.push(attachment);
            continue;
        }
        let status = '';
        try {
            const remote = await fetchActivityStorageObjectStatus(storageObjectId);
            status = remote.status ?? '';
        } catch {
            // 查不到（已删 / 无权限）时也走重新上传，避免把失效 id 交给 bind。
            refreshed.push(await rePreUploadAttachment(attachment, options));
            continue;
        }
        if (isDraftStatus(status)) {
            refreshed.push(attachment);
            continue;
        }
        refreshed.push(await rePreUploadAttachment(attachment, options));
    }
    return refreshed;
}
