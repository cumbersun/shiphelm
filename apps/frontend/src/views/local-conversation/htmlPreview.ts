import { getArtifactPreviewKind } from '@/utils/artifactMarkdown';

export function isHtmlFileLink(href: string): boolean {
    try {
        const path = /^file:/i.test(href) ? new URL(href).pathname : href.replace(/#.*$/, '').replace(/:\d+(?::\d+)?$/, '');
        return getArtifactPreviewKind(decodeURIComponent(path)) === 'html';
    } catch { return false; }
}

// Open synchronously during the click, before any Gateway request, so browsers
// do not treat the eventual preview as an unsolicited popup.
export function beginHtmlPreview() {
    const tab = window.open('about:blank', '_blank');
    if (!tab) throw new Error('浏览器阻止了新标签页，请允许弹出窗口后重试。');
    tab.opener = null;
    const doc = tab.document;
    doc.title = 'HTML 预览';
    doc.body.textContent = '正在读取本地 HTML…';
    return {
        close: () => tab.close(),
        show(content: string, filename: string) {
            if (tab.closed) return;
            doc.title = `${filename} · HTML 预览`;
            doc.body.style.margin = '0';
            const frame = doc.createElement('iframe');
            frame.title = filename;
            // Deliberately omit allow-same-origin, forms, popups, downloads and
            // top-navigation. Never insert provider HTML in the host document.
            frame.setAttribute('sandbox', 'allow-scripts');
            frame.referrerPolicy = 'no-referrer';
            frame.style.cssText = 'position:fixed;inset:0;width:100%;height:100%;border:0';
            const policy = "default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'";
            frame.srcdoc = `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}">${content}`;
            doc.body.replaceChildren(frame);
        },
    };
}
