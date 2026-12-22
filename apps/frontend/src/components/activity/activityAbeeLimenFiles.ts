import type { ActivityAttachmentInput } from '@/api/activityApi';
import type { FileInMessage } from '@/hooks/useLimenThreadStream';
import { uploadSingleFileToLimen } from '@/utils/limenUploadFileInMessage';

const MARKDOWN_IMAGE_URL_RE = /!\[[^\]]*\]\(([^)]+)\)/g;

export function toActivityAttachmentApiPayload(attachments: ActivityAttachmentInput[]) {
    return attachments.map(({ storageObjectId, fileName, fileSize, contentType }) => ({
        storageObjectId,
        fileName,
        fileSize,
        contentType,
    }));
}

export function extractMarkdownImageUrls(markdown: string): string[] {
    const urls = new Set<string>();
    for (const match of markdown.matchAll(MARKDOWN_IMAGE_URL_RE)) {
        const raw = match[1]?.trim().replace(/^<|>$/g, '');
        if (raw) urls.add(raw);
    }
    return [...urls];
}

async function fetchUrlAsFile(url: string, fileName: string): Promise<File> {
    const response = await fetch(url);
    if (!response.ok) throw new Error(`fetch failed: ${response.status}`);
    const blob = await response.blob();
    const type = blob.type || 'application/octet-stream';
    return new File([blob], fileName, { type });
}

function filenameFromUrl(url: string, fallback = 'file') {
    try {
        const pathname = new URL(url).pathname;
        const base = pathname.split('/').pop();
        if (base) return base;
    } catch {
        // ignore invalid URL parsing
    }
    return fallback;
}

/**
 * 动态区 @Abee 提交前：把评论附件 chip 与正文内嵌图片 URL 转成 limen FileInMessage。
 * 失败项跳过，不阻断整条消息。
 */
export async function buildLimenFilesFromActivityAttachments(
    content: string,
    attachments: ActivityAttachmentInput[] = [],
): Promise<FileInMessage[]> {
    const filesToUpload: File[] = [];
    const seenUrls = new Set<string>();

    for (const attachment of attachments) {
        const url = attachment.sourceUrl?.trim();
        if (!url || seenUrls.has(url)) continue;
        seenUrls.add(url);
        try {
            filesToUpload.push(await fetchUrlAsFile(url, attachment.fileName || filenameFromUrl(url, 'attachment')));
        } catch (err) {
            console.warn('[buildLimenFilesFromActivityAttachments] attachment fetch failed', url, err);
        }
    }

    for (const url of extractMarkdownImageUrls(content)) {
        if (seenUrls.has(url)) continue;
        seenUrls.add(url);
        try {
            filesToUpload.push(await fetchUrlAsFile(url, filenameFromUrl(url, 'image.png')));
        } catch (err) {
            console.warn('[buildLimenFilesFromActivityAttachments] inline image fetch failed', url, err);
        }
    }

    const uploaded: FileInMessage[] = [];
    for (const file of filesToUpload) {
        try {
            uploaded.push(await uploadSingleFileToLimen(file));
        } catch (err) {
            console.warn('[buildLimenFilesFromActivityAttachments] limen upload failed', file.name, err);
        }
    }
    return uploaded;
}
