/**
 * 全局预览弹窗的资源类型判定与文件名派生。
 *
 * 判定优先级：显式 kind > mimeType > 文件名/URL 后缀。
 */

export type PreviewKind = 'image' | 'video' | 'markdown' | 'html' | 'text' | 'unsupported';

const IMAGE_EXT = /\.(png|jpe?g|gif|webp|bmp|svg|avif|ico)$/i;
const VIDEO_EXT = /\.(mp4|webm|ogg|mov|m4v)$/i;
const MARKDOWN_EXT = /\.(md|markdown|mdx)$/i;
const HTML_EXT = /\.html?$/i;
const TEXT_EXT = /\.(txt|log|json|ya?ml|csv|ini|conf)$/i;

/** 去掉 query / hash，取 URL 末段作为文件名；无法解析时回退 `附件`。 */
export function getPreviewFileNameFromUrl(url: string): string {
    const cleanUrl = url.split(/[?#]/)[0] ?? url;
    const name = cleanUrl.split('/').pop();
    if (!name) return '附件';
    try {
        return decodeURIComponent(name);
    } catch {
        return name;
    }
}

export function getPreviewKind({
    url,
    fileName,
    mimeType,
}: {
    url: string;
    fileName?: string;
    mimeType?: string;
}): PreviewKind {
    const normalizedMimeType = (mimeType ?? '').trim().toLowerCase();
    if (normalizedMimeType.startsWith('image/')) return 'image';
    if (normalizedMimeType.startsWith('video/')) return 'video';
    if (normalizedMimeType === 'text/markdown') return 'markdown';
    if (normalizedMimeType === 'text/html' || normalizedMimeType === 'application/xhtml+xml') return 'html';
    if (normalizedMimeType.startsWith('text/')) return 'text';

    const target = fileName?.trim() || getPreviewFileNameFromUrl(url);
    if (IMAGE_EXT.test(target)) return 'image';
    if (VIDEO_EXT.test(target)) return 'video';
    if (MARKDOWN_EXT.test(target)) return 'markdown';
    if (HTML_EXT.test(target)) return 'html';
    if (TEXT_EXT.test(target)) return 'text';
    return 'unsupported';
}

export async function fetchPreviewText(url: string, maxBytes?: number): Promise<string> {
    const response = await fetch(url);
    if (!response.ok) {
        throw new Error(`预览内容加载失败（${response.status}）`);
    }
    if (maxBytes === undefined) return response.text();
    // Attachment metadata has no size. Avoid reading an entire large file just for a thumbnail.
    if (!response.body) return '';
    const reader = response.body.getReader();
    if (Number(response.headers.get('content-length')) > maxBytes) {
        await reader.cancel();
        return '';
    }
    const decoder = new TextDecoder();
    let text = '';
    let size = 0;
    while (true) {
        const { done, value } = await reader.read();
        if (done) return text + decoder.decode();
        size += value.byteLength;
        if (size > maxBytes) {
            await reader.cancel();
            return '';
        }
        text += decoder.decode(value, { stream: true });
    }
}
