/** 预览来源：任务结果（MCP/Cursor 回传）与归档/上游文档等。 */
export type ArtifactPreviewSource = 'task-result' | 'document';
export type ArtifactPreviewKind = 'markdown' | 'html' | 'image' | 'video' | 'plain' | 'unsupported';

export interface ShouldRenderMarkdownPreviewOptions {
    /** 未传时按 `document` 处理（仅扩展名）。 */
    previewSource?: ArtifactPreviewSource;
    format?: string;
    mimeType?: string;
}

const PLAIN_TEXT_FILE_EXTENSIONS = new Set([
    'txt',
    'text',
    'log',
]);

function artifactBaseName(fileName: string): string {
    return fileName.trim().split(/[/\\]/).pop() ?? '';
}

function artifactExtension(fileName: string): string {
    return artifactBaseName(fileName).match(/\.([A-Za-z0-9]+)$/)?.[1]?.toLowerCase() ?? '';
}

function normalizeMimeType(mimeType?: string): string {
    return (mimeType ?? '').trim().split(';', 1)[0].trim().toLowerCase();
}

function normalizeFormat(format?: string): string {
    return (format ?? '').trim().toLowerCase();
}

function fileNameLooksLikeMarkdown(fileName: string): boolean {
    return ['md', 'markdown'].includes(artifactExtension(fileName));
}

function fileNameLooksLikeHtml(fileName: string): boolean {
    return ['html', 'htm'].includes(artifactExtension(fileName));
}

function fileNameLooksLikePlainText(fileName: string): boolean {
    return PLAIN_TEXT_FILE_EXTENSIONS.has(artifactExtension(fileName));
}

function hasKnownFileExtension(fileName: string): boolean {
    return Boolean(artifactExtension(fileName));
}

function fileNameLooksLikeImage(fileName: string): boolean {
    const base = artifactBaseName(fileName);
    return /\.(png|jpe?g|gif|webp|bmp|svg|avif|ico)$/i.test(base);
}

function fileNameLooksLikeVideo(fileName: string): boolean {
    const base = artifactBaseName(fileName);
    return /\.mp4$/i.test(base);
}

function mimeTypeLooksLikeMarkdown(mimeType?: string): boolean {
    const normalized = normalizeMimeType(mimeType);
    return normalized === 'text/markdown' || normalized === 'text/x-markdown';
}

function mimeTypeLooksLikeHtml(mimeType?: string): boolean {
    const normalized = normalizeMimeType(mimeType);
    return normalized === 'text/html' || normalized === 'application/xhtml+xml';
}

function mimeTypeLooksPlainText(mimeType?: string): boolean {
    const normalized = normalizeMimeType(mimeType);
    return normalized === 'text/plain';
}

function mimeTypeLooksLikeImage(mimeType?: string): boolean {
    return (mimeType ?? '').trim().toLowerCase().startsWith('image/');
}

function mimeTypeLooksLikeVideo(mimeType?: string): boolean {
    return (mimeType ?? '').trim().toLowerCase().startsWith('video/');
}

function formatToPreviewKind(format?: string): ArtifactPreviewKind | null {
    const normalized = normalizeFormat(format);
    if (['html', 'htm', 'text/html'].includes(normalized)) {
        return 'html';
    }
    if (['markdown', 'md', 'text/markdown', 'text/x-markdown'].includes(normalized)) {
        return 'markdown';
    }
    if (['image', 'png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'svg', 'avif', 'ico'].includes(normalized)) {
        return 'image';
    }
    if (['video', 'mp4', 'video/mp4'].includes(normalized)) {
        return 'video';
    }
    if (['text', 'plain', 'txt', 'plaintext', 'plain_text', 'text/plain'].includes(normalized)) {
        return 'plain';
    }
    if (['binary', 'file', 'blob'].includes(normalized)) {
        return 'unsupported';
    }
    return null;
}

export function getArtifactPreviewKind(
    fileName: string,
    options?: ShouldRenderMarkdownPreviewOptions,
): ArtifactPreviewKind {
    const formatKind = formatToPreviewKind(options?.format);
    if (formatKind && formatKind !== 'unsupported') {
        return formatKind;
    }
    if (fileNameLooksLikeHtml(fileName)) {
        return 'html';
    }
    if (fileNameLooksLikeImage(fileName)) {
        return 'image';
    }
    if (fileNameLooksLikeVideo(fileName)) {
        return 'video';
    }
    if (fileNameLooksLikeMarkdown(fileName)) {
        return 'markdown';
    }
    if (mimeTypeLooksLikeHtml(options?.mimeType)) {
        return 'html';
    }
    if (mimeTypeLooksLikeImage(options?.mimeType)) {
        return 'image';
    }
    if (mimeTypeLooksLikeVideo(options?.mimeType)) {
        return 'video';
    }
    if (mimeTypeLooksLikeMarkdown(options?.mimeType)) {
        return 'markdown';
    }
    if (fileNameLooksLikePlainText(fileName)) {
        return 'plain';
    }

    // Some binary artifacts are returned through text/plain transport. If the
    // file has a concrete non-text extension, do not render the payload inline.
    if (mimeTypeLooksPlainText(options?.mimeType) && !hasKnownFileExtension(fileName)) {
        return 'plain';
    }

    if (!hasKnownFileExtension(fileName) && !normalizeFormat(options?.format) && !normalizeMimeType(options?.mimeType)) {
        return 'plain';
    }

    if (formatKind === 'unsupported') {
        return 'unsupported';
    }

    return 'unsupported';
}

export function isArtifactPreviewSupported(
    fileName: string,
    options?: ShouldRenderMarkdownPreviewOptions,
): boolean {
    return getArtifactPreviewKind(fileName, options) !== 'unsupported';
}

export function canCopyArtifactDocumentContent(
    fileName: string,
    options?: ShouldRenderMarkdownPreviewOptions,
): boolean {
    return isArtifactPreviewSupported(fileName, options);
}

export function canEditArtifactTextContent(
    fileName: string,
    options?: ShouldRenderMarkdownPreviewOptions,
): boolean {
    const previewKind = getArtifactPreviewKind(fileName, options);
    if (previewKind === 'html') {
        return false;
    }
    if (previewKind === 'markdown') {
        return true;
    }
    return previewKind === 'plain';
}

function contentTypeForFile(fileName: string, mimeType?: string): string {
    const normalizedMimeType = normalizeMimeType(mimeType);
    const hasMisleadingPlainMimeType = normalizedMimeType === 'text/plain'
        && hasKnownFileExtension(fileName)
        && !fileNameLooksLikePlainText(fileName);
    if (mimeType?.trim() && !hasMisleadingPlainMimeType) {
        return mimeType;
    }
    const base = fileName.trim().split(/[/\\]/).pop() ?? '';
    if (/\.png$/i.test(base)) return 'image/png';
    if (/\.jpe?g$/i.test(base)) return 'image/jpeg';
    if (/\.gif$/i.test(base)) return 'image/gif';
    if (/\.webp$/i.test(base)) return 'image/webp';
    if (/\.bmp$/i.test(base)) return 'image/bmp';
    if (/\.svg$/i.test(base)) return 'image/svg+xml';
    if (/\.avif$/i.test(base)) return 'image/avif';
    if (/\.ico$/i.test(base)) return 'image/x-icon';
    if (/\.(html|htm)$/i.test(base)) return 'text/html;charset=utf-8';
    if (/\.(md|markdown)$/i.test(base)) return 'text/markdown;charset=utf-8';
    if (/\.txt$/i.test(base)) return 'text/plain;charset=utf-8';
    if (/\.json$/i.test(base)) return 'application/json;charset=utf-8';
    if (/\.pdf$/i.test(base)) return 'application/pdf';
    if (/\.mov$/i.test(base)) return 'video/quicktime';
    if (/\.mp4$/i.test(base)) return 'video/mp4';
    if (/\.webm$/i.test(base)) return 'video/webm';
    if (/\.png$/i.test(base)) return 'image/png';
    if (/\.jpe?g$/i.test(base)) return 'image/jpeg';
    if (/\.gif$/i.test(base)) return 'image/gif';
    if (/\.webp$/i.test(base)) return 'image/webp';
    return 'text/plain;charset=utf-8';
}

function normalizeBase64Payload(body: string): string {
    const trimmed = body.trim();
    const dataUrlMatch = trimmed.match(/^data:[^,]*,(.*)$/is);
    return (dataUrlMatch?.[1] ?? trimmed).replace(/\s+/g, '');
}

function tryDecodeBase64Payload(body: string): ArrayBuffer | null {
    const payload = normalizeBase64Payload(body);
    if (payload.length < 4 || payload.length % 4 === 1 || !/^[A-Za-z0-9+/]*={0,2}$/.test(payload)) {
        return null;
    }

    try {
        const binary = window.atob(payload);
        const buffer = new ArrayBuffer(binary.length);
        const bytes = new Uint8Array(buffer);
        for (let index = 0; index < binary.length; index += 1) {
            bytes[index] = binary.charCodeAt(index);
        }
        return buffer;
    } catch {
        return null;
    }
}

function shouldTryDecodeDownloadBody(fileName: string, mimeType?: string, format?: string): boolean {
    return getArtifactPreviewKind(fileName, { format, mimeType }) === 'unsupported';
}

export function downloadArtifactPreviewFile(
    fileName: string,
    body: string,
    mimeType?: string,
    format?: string,
) {
    const fallbackExt = formatToPreviewKind(format) === 'html'
        ? '.html'
        : formatToPreviewKind(format) === 'markdown'
            ? '.md'
            : formatToPreviewKind(format) === 'image'
                ? '.png'
                : '.txt';
    const baseFileName = artifactBaseName(fileName) || `artifact${fallbackExt}`;
    const hasExt = /\.[A-Za-z0-9]+$/.test(baseFileName);
    const safeFileName = hasExt ? baseFileName : `${baseFileName}${fallbackExt}`;
    const decodedBody = shouldTryDecodeDownloadBody(safeFileName, mimeType, format)
        ? tryDecodeBase64Payload(body)
        : null;
    const blob = new Blob([decodedBody ?? body], { type: contentTypeForFile(safeFileName, mimeType) });
    const href = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = href;
    a.download = safeFileName;
    a.style.display = 'none';
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(href);
}

/**
 * Detect whether an artifact file should be shown as Markdown in the in-app preview.
 * - `format=markdown/md`：走 Markdown。
 * - 未返回 `format` 时，`.md` / `.markdown`：走 Markdown。
 * - 其它：纯文本。
 */
export function shouldRenderMarkdownPreview(
    fileName: string,
    options?: ShouldRenderMarkdownPreviewOptions,
): boolean {
    return getArtifactPreviewKind(fileName, options) === 'markdown';
}
