export type ArtifactLinkValidationResult =
    | { ok: true; url: string }
    | { ok: false; message: string };

export function validateArtifactLinkURL(input: string): ArtifactLinkValidationResult {
    const sourceURL = input.trim();
    if (!sourceURL) {
        return { ok: false, message: '请输入链接地址' };
    }

    let parsedURL: URL;
    try {
        parsedURL = new URL(sourceURL);
    } catch {
        return { ok: false, message: '请输入有效的链接地址' };
    }

    if (parsedURL.protocol !== 'http:' && parsedURL.protocol !== 'https:') {
        return { ok: false, message: '链接仅支持 HTTP 或 HTTPS' };
    }

    return { ok: true, url: parsedURL.toString() };
}
