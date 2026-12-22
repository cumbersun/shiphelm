/**
 * 富文本内容是否为空。
 *
 * 编辑器给的是 HTML，`<p><br></p>`、`&nbsp;`、空标签这些看着有内容、实际什么都没有，
 * 直接 trim 判不出来。图片没有文字但显然不算空，要单独放行。
 *
 * 需求描述、任务描述、新建需求草稿三处共用，各写一份迟早在这些边界上判得不一样。
 */
export function isRichTextBlank(html: string): boolean {
    const raw = html.trim();
    if (!raw) return true;
    if (/<img\b/i.test(raw)) return false;
    if (typeof document !== 'undefined') {
        const container = document.createElement('div');
        container.innerHTML = raw;
        return (container.textContent ?? '').replace(/ /g, ' ').trim().length === 0;
    }
    return raw.replace(/<[^>]*>/g, '').replace(/&nbsp;/g, ' ').trim().length === 0;
}
