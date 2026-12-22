import {
    fetchActivityAttachmentContentAsFile,
    fetchActivityAttachmentDownloadURL,
    type ActivityAttachment,
    type ActivityAttachmentInput,
} from '@/api/activityApi';
import { uploadLimenFiles, type UploadedFileId } from '@/api/limen/uploads';
import type { FileInMessage } from '@/hooks/useLimenThreadStream';
import { isActivityImageUpload } from './activityEditorPayload';

function inferFileExtension(filename: string): string {
    const ext = filename.includes('.') ? `.${filename.split('.').pop()?.toLowerCase() ?? ''}` : '';
    return ext === '.' ? '' : ext;
}

function toFileInMessage(uploaded: UploadedFileId, file: File, platformUrl?: string): FileInMessage {
    const displayName = uploaded.filename || file.name;
    const virtualPath = uploaded.virtual_path || uploaded.path || `/mnt/user-data/uploads/${displayName}`;
    return {
        file_id: uploaded.file_id,
        filename: displayName,
        size: uploaded.size ?? file.size,
        path: uploaded.path || virtualPath,
        virtual_path: virtualPath,
        extension: uploaded.extension ?? inferFileExtension(displayName),
        is_current_turn_upload: uploaded.is_current_turn_upload ?? true,
        is_file_id_consumed: uploaded.is_file_id_consumed ?? false,
        ...(platformUrl ? { platform_url: platformUrl } : {}),
    };
}

/** 合并附件栏文件与编辑器内嵌媒体，供 @Abee limen 直传（按 storageObjectId 去重）。 */
export function mergeActivityAttachmentsForLimen(
    fileAttachments: ActivityAttachmentInput[],
    mediaAttachments: ActivityAttachmentInput[] = [],
): ActivityAttachmentInput[] {
    const merged = new Map<string, ActivityAttachmentInput>();
    for (const item of [...fileAttachments, ...mediaAttachments]) {
        if (item.storageObjectId) merged.set(item.storageObjectId, item);
    }
    return [...merged.values()];
}

/** 去掉前端-only 字段，避免写入 activity API。 */
export function stripAttachmentClientFields(attachments: ActivityAttachmentInput[]): ActivityAttachmentInput[] {
    return attachments.map(({ storageObjectId, fileName, fileSize, contentType }) => ({
        storageObjectId,
        fileName,
        fileSize,
        contentType,
    }));
}

/** 动态区附件直传 limen 沙箱（优先用本地 File，避免 fetch S3 公网 URL 的 CORS 问题）。 */
export async function uploadActivityAttachmentsToLimen(
    attachments: ActivityAttachmentInput[],
): Promise<FileInMessage[]> {
    const results: FileInMessage[] = [];
    for (const attachment of attachments) {
        const file = attachment.localFile;
        if (!file) {
            throw new Error(`附件 ${attachment.fileName} 缺少本地文件，请重新上传后再 @Abee`);
        }
        results.push(await uploadLocalFileToLimen(file, attachment.fileName, attachment.contentType, attachment.downloadUrl));
    }
    return results;
}

/**
 * 编辑评论时已有附件没有 localFile：经同源 `/content` 代理拉字节再传 limen，
 * 避免浏览器直连签名 CDN URL 被 CORS 拦截。
 */
export async function uploadRetainedActivityAttachmentsToLimen(
    attachments: ActivityAttachment[],
): Promise<FileInMessage[]> {
    const results: FileInMessage[] = [];
    for (const attachment of attachments) {
        let file: File;
        try {
            file = await fetchActivityAttachmentContentAsFile(
                attachment.id,
                attachment.fileName,
                attachment.contentType,
            );
        } catch {
            throw new Error(`附件 ${attachment.fileName} 无法读取，请重新上传后再 @Abee`);
        }
        // 图片仍尽量带上可直链的签名 URL，供 limen/平台侧展示；失败则仅传文件字节。
        let platformUrl: string | undefined;
        if (isActivityImageUpload(file, attachment.contentType)) {
            try {
                const { url } = await fetchActivityAttachmentDownloadURL(attachment.id);
                platformUrl = url.trim() || undefined;
            } catch {
                platformUrl = undefined;
            }
        }
        results.push(await uploadLocalFileToLimen(file, attachment.fileName, attachment.contentType, platformUrl));
    }
    return results;
}

async function uploadLocalFileToLimen(
    file: File,
    fileName: string,
    contentType: string,
    downloadUrl?: string,
): Promise<FileInMessage> {
    const uploaded = await uploadLimenFiles([file]);
    const item = uploaded.file_ids[0];
    if (!item?.file_id) {
        throw new Error(`附件 ${fileName} 上传到 Abee 失败`);
    }
    const platformUrl = isActivityImageUpload(file, contentType)
        ? downloadUrl?.trim()
        : undefined;
    return toFileInMessage(item, file, platformUrl || undefined);
}
