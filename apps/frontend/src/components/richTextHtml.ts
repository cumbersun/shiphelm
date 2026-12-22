import DOMPurify from 'dompurify';

export const RICH_TEXT_HTML_PREVIEW_CLASS = 'rich-text-html-content';

/**
 * 富文本编辑期间的各种浮层：工具栏、下拉面板、hover 条、以及从编辑器里拉起的弹窗。
 *
 * 焦点或点击落在这些层上时，都不算「离开了编辑器」——少了任何一条，
 * 用户点个下拉、看张大图，描述就会被当成编辑结束直接保存退出。
 * antd 和 Gate UI 两套弹窗都要在列：图片预览已经换成 Gate UI 的 Modal，
 * 只认 `.ant-modal-root` 会漏掉它。
 */
export const RICH_TEXT_OVERLAY_SELECTOR = [
    '.rte-autogrow',
    '.w-e-toolbar',
    '.w-e-bar',
    '.w-e-hover-bar',
    '.w-e-drop-panel',
    '.w-e-select-list',
    '.w-e-modal',
    '.w-e-bar-item-menus-container',
    '.ant-modal-root',
    '.mantine-Modal-root',
].join(', ');

export function isInsideRichTextOverlay(target: EventTarget | null): boolean {
    if (!(target instanceof Element)) return false;
    return Boolean(target.closest(RICH_TEXT_OVERLAY_SELECTOR));
}

export const RICH_TEXT_HTML_ALLOWED_TAGS = [
    'p', 'br', 'strong', 'b', 'em', 'i', 'u', 's', 'span', 'div',
    'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
    'ul', 'ol', 'li', 'blockquote', 'code', 'pre',
    'a', 'img', 'video', 'source', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'hr',
    'input',
];

export const RICH_TEXT_HTML_ALLOWED_ATTR = [
    'href', 'target', 'rel', 'src', 'alt', 'title', 'class', 'style', 'poster', 'preload', 'controls', 'playsinline',
    'width', 'height', 'colspan', 'rowspan',
    'data-w-e-type', 'type', 'checked', 'disabled',
];

let inputSanitizeHookInstalled = false;

function ensureCheckboxInputSanitizeHook() {
    if (inputSanitizeHookInstalled || typeof DOMPurify.addHook !== 'function') return;
    DOMPurify.addHook('uponSanitizeElement', (node, data) => {
        if (data.tagName !== 'input') return;
        if (!(node instanceof Element)) return;
        if (node.getAttribute('type') !== 'checkbox') {
            node.parentNode?.removeChild(node);
        }
    });
    inputSanitizeHookInstalled = true;
}

/**
 * T82：DOMPurify 对不在白名单里的标签，多数情况下默认只剥标签保留内容
 * （KEEP_CONTENT），但对 script/style/iframe 等一小撮"内容本身就是攻击载荷"的
 * 标签，内部写死了 FORBID_CONTENTS，会连标签带内容一起强制删除——不是配置疏漏，
 * 是官方安全设计，且没有"转成转义文本"的现成开关。用户表格导入的描述里贴了
 * `<script>...</script>` 这类标签时，内容原样存在后端（实测确认过），但页面上
 * 却凭空消失，用户会以为是丢数据的 bug，而不是"这段被当成危险内容拦了"。
 *
 * 在真正调用 DOMPurify 之前，先用浏览器自己的 DOMParser 递归找出不在白名单里的
 * 标签，把整个标签（含内容）替换成一个纯文本节点，内容是它的原始 outerHTML——
 * 序列化回字符串时文本节点会被自动转义（`<`/`>`/`&` 变实体），所以危险标签变成
 * 一段"看得见但不会被当成标签解析"的纯文本，再交给 DOMPurify 走一遍正常净化
 * （防御第二层，兜底属性级攻击如允许标签上的 onerror 之类）。
 * 只处理到白名单为止就不再往下递归——标签本身已经整体转成文本了，没有必要再
 * 单独处理它内部的子标签。
 */
function escapeDisallowedTags(html: string): string {
    if (typeof DOMParser === 'undefined') return html;
    const allowed = new Set(RICH_TEXT_HTML_ALLOWED_TAGS);
    const doc = new DOMParser().parseFromString(html, 'text/html');

    const escapeSubtree = (parent: Element) => {
        Array.from(parent.children).forEach((child) => {
            if (allowed.has(child.tagName.toLowerCase())) {
                escapeSubtree(child);
                return;
            }
            child.replaceWith(doc.createTextNode(child.outerHTML));
        });
    };
    escapeSubtree(doc.body);

    return doc.body.innerHTML;
}

/** Sanitize WangEditor HTML for read-only preview (keeps todo + table markup). */
export function sanitizeRichTextHtml(html: string, allowedBlobUrls: readonly string[] = []): string {
    ensureCheckboxInputSanitizeHook();
    const blobs = allowedBlobUrls.filter(url => url.startsWith('blob:')).map(url => url.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
    return DOMPurify.sanitize(escapeDisallowedTags(html), {
        ALLOWED_TAGS: RICH_TEXT_HTML_ALLOWED_TAGS,
        ALLOWED_ATTR: RICH_TEXT_HTML_ALLOWED_ATTR,
        ADD_ATTR: ['target'],
        // Default consumers keep DOMPurify's URI policy. A restricted report
        // may opt in only the exact object URLs it owns, never all blob URLs.
        ...(blobs.length ? { ALLOWED_URI_REGEXP: new RegExp(`^(?:${blobs.join('|')})$|^(?:(?:(?:f|ht)tps?|mailto|tel|callto|sms|cid|xmpp|matrix):|[^a-z]|[a-z+.\\-]+(?:[^a-z+.\\-:]|$))`, 'i') } : {}),
    });
}
