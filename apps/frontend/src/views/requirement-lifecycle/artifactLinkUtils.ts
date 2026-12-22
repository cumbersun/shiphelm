/**
 * LINK 产物的识别与跳转工具。
 *
 * LINK 产物只有 SourceURL、没有 S3 对象，点击应直接跳转而不是拉取 content。
 * 识别优先级：source_url 有值 > artifact_kind === 'LINK' > format === 'link'。
 */

export interface ArtifactLinkLike {
    source_url?: string;
    artifact_kind?: string;
    format?: string;
}

export function isArtifactLinkEntry(file: ArtifactLinkLike): boolean {
    if (typeof file.source_url === 'string' && file.source_url.trim()) return true;
    if (typeof file.artifact_kind === 'string' && file.artifact_kind.trim().toUpperCase() === 'LINK') return true;
    if (typeof file.format === 'string' && file.format.trim().toLowerCase() === 'link') return true;
    return false;
}

export function openArtifactLink(sourceURL: string): boolean {
    const url = (sourceURL ?? '').trim();
    if (!url) return false;
    try {
        const parsedURL = new URL(url);
        if (parsedURL.protocol !== 'http:' && parsedURL.protocol !== 'https:') return false;
        window.open(parsedURL.toString(), '_blank', 'noopener,noreferrer');
        return true;
    } catch {
        return false;
    }
}
