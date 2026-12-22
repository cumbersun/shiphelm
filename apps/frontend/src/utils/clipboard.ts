/**
 * 复制文本到剪贴板
 * @param str - 文本
 * @returns 是否成功
 */
function copyTextToClipBoard(str: string): Promise<boolean> {
    return new Promise((resolve) => {
        navigator.clipboard
            .writeText(str)
            .then(() => {
                resolve(true);
            })
            .catch(() => {
                resolve(false);
            });
    });
}

/**
 * 复制文本到剪贴板（旧版）
 * @param str - 文本
 * @returns 是否成功
 */
function copyToClipboardLegacy(str: string): Promise<boolean> {
    return new Promise((resolve) => {
        const el = document.createElement('div');
        const selection = window.getSelection();
        const ranges = Array.from({ length: selection?.rangeCount ?? 0 }, (_, index) => selection!.getRangeAt(index).cloneRange());
        try {
            // Use Range-based selection to avoid triggering focus-trap in Drawer/Modal.
            // execCommand('copy') reads from window.getSelection(), so no focus move needed.
            el.style.cssText = 'position:fixed;top:0;left:-9999px;pointer-events:none;white-space:pre';
            el.textContent = str;
            document.body.appendChild(el);

            const range = document.createRange();
            range.selectNodeContents(el);
            selection?.removeAllRanges();
            selection?.addRange(range);

            resolve(document.execCommand('copy'));
        } catch {
            resolve(false);
        } finally {
            el.remove();
            selection?.removeAllRanges();
            for (const range of ranges) selection?.addRange(range);
        }
    });
}

/**
 * 复制文本
 * @param str - 文本
 * @returns 是否成功
 */
export function copyText(str: string): Promise<boolean> {
    if (!str) {
        return Promise.resolve(false);
    }
    // 现代浏览器且在安全上下文(https/localhost)下才使用 navigator.clipboard
    if (navigator.clipboard && window.isSecureContext) {
        return copyTextToClipBoard(str).then((success) => {
            // 如果现代 API 失败了，尝试降级方案
            if (!success) {
                return copyToClipboardLegacy(str);
            }
            return success;
        });
    }
    try {
        return copyToClipboardLegacy(str);
    } catch (_e) {
        return Promise.resolve(false);
    }
}

/** 同时提供富文本和文本版本，兼容只支持文本复制的浏览器。 */
export async function copyRichText(html: string, text: string): Promise<boolean> {
    if (navigator.clipboard?.write && typeof ClipboardItem !== 'undefined') {
        try {
            await navigator.clipboard.write([new ClipboardItem({
                'text/html': new Blob([html], { type: 'text/html' }),
                'text/plain': new Blob([text], { type: 'text/plain' }),
            })]);
            return true;
        } catch {
            // 有些浏览器允许写入文本，但会拒绝富文本。
        }
    }
    return copyText(text);
}
