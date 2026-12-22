import { resolveAttachmentFileName } from '@/utils/attachmentFileName';
export { resolveAttachmentFileName };

export const REQUIREMENT_ATTACHMENT_ACCEPT = 'image/*,video/*,.mp4,.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.txt,.md,.csv,.html,.htm,.zip,.rar,.7z';
/** 与后端物料上传上限 maxProjectMaterialBytes（50 MiB）一致。 */
export const REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES = 50 * 1024 * 1024;
export const REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB = REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES / 1024 / 1024;
export const REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION = '图片、视频（MP4、WebM、MOV 等）、PDF、Word（DOC/DOCX）、Excel（XLS/XLSX）、PowerPoint（PPT/PPTX）、TXT、Markdown（MD）、CSV、HTML、压缩包（ZIP/RAR/7Z）';

export type RequirementAttachmentKind = 'image' | 'video' | 'document' | 'archive' | 'unsupported';

/** 与 BUG 详情附件 `getAttachmentKind` 保持一致。 */
export function resolveRequirementAttachmentKind(fileName: string): RequirementAttachmentKind {
    const cleanUrl = resolveAttachmentFileName(fileName).toLowerCase();
    if (/\.(png|jpe?g|gif|webp|bmp|svg|avif)$/.test(cleanUrl)) return 'image';
    if (/\.(mp4|webm|ogg|mov|m4v)$/.test(cleanUrl)) return 'video';
    if (/\.(txt|md|markdown|html|htm|csv)$/.test(cleanUrl)) return 'document';
    // 压缩包无预览能力，调用方走下载。
    if (/\.(zip|rar|7z)$/.test(cleanUrl)) return 'archive';
    return 'unsupported';
}

export function isAllowedRequirementAttachmentFile(file: File): boolean {
    const isImage = file.type.startsWith('image/')
        || /\.(png|jpe?g|gif|webp|bmp|svg|avif)$/i.test(file.name);
    const isVideo = file.type.startsWith('video/') || /\.(mp4|webm|ogg|mov|m4v|avi|mkv)$/i.test(file.name);
    const isDocument = /\.(pdf|doc|docx|xls|xlsx|ppt|pptx|txt|md|csv|html|htm)$/i.test(file.name);
    const isArchive = /\.(zip|rar|7z)$/i.test(file.name);
    return isImage || isVideo || isDocument || isArchive;
}

export function supportsRequirementAttachmentInlinePreview(fileName: string): boolean {
    const kind = resolveRequirementAttachmentKind(fileName);
    return kind === 'image' || kind === 'video';
}

export function resolveRequirementAttachmentInlinePreviewKind(fileName: string): 'image' | 'video' | null {
    const kind = resolveRequirementAttachmentKind(fileName);
    return kind === 'image' || kind === 'video' ? kind : null;
}
