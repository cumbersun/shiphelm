/**
 * Bug 附件上传规则（REQ-4156）：创建页与详情页共用，保证两个入口一致。
 * 类型判定优先按扩展名，因为浏览器对 mov / rar / 7z 常给空 MIME 或 octet-stream。
 */

export const BUG_ATTACHMENT_MAX_COUNT = 50;
export const BUG_ATTACHMENT_MAX_BYTES = 50 * 1024 * 1024;
export const BUG_ATTACHMENT_MAX_SIZE_LABEL = '50MB';
export const BUG_ATTACHMENT_FORMAT_HINT = '图片、MP4及常见视频';
export const BUG_ATTACHMENT_ACCEPT = 'image/*,.mp4,video/mp4,.mov,video/quicktime,.txt,.md,.zip,.rar,.7z';

const IMAGE_EXTENSION_PATTERN = /\.(png|jpe?g|gif|webp|bmp|svg|avif)$/i;
const VIDEO_EXTENSION_PATTERN = /\.(mp4|mov)$/i;
const DOCUMENT_EXTENSION_PATTERN = /\.(txt|md)$/i;
const ARCHIVE_EXTENSION_PATTERN = /\.(zip|rar|7z)$/i;

export type BugAttachmentKind = 'image' | 'video' | 'document' | 'archive' | 'unsupported';

export function isSupportedBugAttachment(file: File): boolean {
    if (file.type.startsWith('image/')) return true;
    if (file.type === 'video/mp4' || file.type === 'video/quicktime') return true;
    return IMAGE_EXTENSION_PATTERN.test(file.name)
        || VIDEO_EXTENSION_PATTERN.test(file.name)
        || DOCUMENT_EXTENSION_PATTERN.test(file.name)
        || ARCHIVE_EXTENSION_PATTERN.test(file.name);
}

/** 选文件时即校验类型与大小，超限不发请求；返回 null 表示通过。 */
export function validateBugAttachmentFile(file: File): string | null {
    if (!isSupportedBugAttachment(file)) {
        return `「${file.name}」格式不支持，仅支持${BUG_ATTACHMENT_FORMAT_HINT}`;
    }
    if (file.size > BUG_ATTACHMENT_MAX_BYTES) {
        return `「${file.name}」超过 ${BUG_ATTACHMENT_MAX_SIZE_LABEL}，请重新上传`;
    }
    return null;
}

/** 按已上传的 fileUrl 判定展示类型；压缩包无预览，走下载。 */
export function getBugAttachmentKind(fileUrl: string): BugAttachmentKind {
    const cleanUrl = fileUrl.split('?')[0]?.toLowerCase() ?? '';
    if (/\.(png|jpe?g|gif|webp|bmp|svg|avif)$/.test(cleanUrl)) return 'image';
    if (/\.(mp4|webm|ogg|mov|m4v)$/.test(cleanUrl)) return 'video';
    if (/\.(txt|md)$/.test(cleanUrl)) return 'document';
    if (/\.(zip|rar|7z)$/.test(cleanUrl)) return 'archive';
    return 'unsupported';
}
