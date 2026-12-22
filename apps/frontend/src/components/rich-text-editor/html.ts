import { sanitizeRichTextHtml } from '@/components/richTextHtml';

/** 将表格布局辅助标签转为预览白名单可接受的单元格属性，不影响代码块中的示例文本。 */
export function compatibleEditorHtml(html: string, { wrapPreviewTables = false } = {}): string {
    const template = document.createElement('template');
    template.innerHTML = html;
    // Tiptap 复制出的待办使用 label 包裹复选框；局部转为等价 span 再净化。
    for (const label of template.content.querySelectorAll('li[data-type="taskItem"] > label')) {
        const span = document.createElement('span');
        span.append(...Array.from(label.childNodes));
        label.replaceWith(span);
    }
    for (const table of template.content.querySelectorAll('table')) {
        if (wrapPreviewTables && !table.parentElement?.classList.contains('tableWrapper')) {
            const wrapper = document.createElement('div');
            wrapper.className = 'tableWrapper';
            table.replaceWith(wrapper);
            wrapper.append(table);
        }
        const columns = Array.from(table.querySelectorAll(':scope > colgroup > col'));
        let columnIndex = 0;
        for (const cell of Array.from(table.querySelector('tr')?.children ?? [])) {
            const span = Number(cell.getAttribute('colspan')) || 1;
            if (!cell.hasAttribute('colwidth') && !cell.hasAttribute('data-colwidth')) {
                const widths = columns.slice(columnIndex, columnIndex + span).map(col => {
                    const raw = (col as HTMLElement).style.width || col.getAttribute('width') || '';
                    return /^\d+(?:px)?$/.test(raw) ? parseInt(raw, 10) : 0;
                });
                if (widths.length === span && widths.some(width => width > 0)) cell.setAttribute('data-colwidth', widths.join(','));
            }
            columnIndex += span;
        }
    }
    for (const cell of template.content.querySelectorAll<HTMLElement>('td, th')) {
        const widths = cell.getAttribute('colwidth') || cell.getAttribute('data-colwidth');
        if (widths && /^\d+(,\d+)*$/.test(widths)) {
            cell.setAttribute('data-colwidth', widths);
            const total = widths.split(',').reduce((sum, width) => sum + Number(width), 0);
            if (total > 0) cell.style.width = `${total}px`;
        }
        cell.removeAttribute('colwidth');
    }
    template.content.querySelectorAll('colgroup, col').forEach(node => node.remove());
    return template.innerHTML;
}

/** 兼容旧 HTML；保留表格中的块级内容，不沿用 Slate 的单元格扁平化。 */
export function prepareHtml(value = ''): string {
    if (!value) return '<p></p>';
    const template = document.createElement('template');
    if (!/<[a-z][\s\S]*>/i.test(value)) {
        const paragraph = document.createElement('p');
        paragraph.textContent = value;
        return paragraph.outerHTML;
    }
    template.innerHTML = sanitizeRichTextHtml(compatibleEditorHtml(value));
    // 历史 blob 地址会被净化为无 src 的图片，Tiptap 随后丢弃该节点，触发整篇只读。
    // 在解析前保留可编辑的文字占位；只在用户实际修改后随正文保存，不放开 URI 白名单。
    // 当前会话上传通过媒体节点直接插入，不经过此历史 HTML 转换。
    for (const image of template.content.querySelectorAll('img')) {
        if (image.getAttribute('src')?.trim()) continue;
        const name = image.getAttribute('alt')?.trim();
        image.replaceWith(document.createTextNode(`[图片已失效${name ? `：${name}` : ''}，请删除此占位或重新上传]`));
    }
    // 旧编辑器的空行是 <p><br></p>：预览只占一行，编辑器会解析为换行再补占位换行，显示成两行；转为空段落与预览一致。
    for (const paragraph of template.content.querySelectorAll('p')) {
        if (paragraph.childNodes.length === 1 && paragraph.firstChild instanceof HTMLBRElement) paragraph.replaceChildren();
    }
    for (const cell of template.content.querySelectorAll('[data-colwidth]')) {
        const widths = cell.getAttribute('data-colwidth') ?? '';
        if (/^\d+(,\d+)*$/.test(widths)) cell.setAttribute('colwidth', widths);
    }
    for (const todo of template.content.querySelectorAll('[data-w-e-type="todo"]')) {
        if (todo.getAttribute('data-type') === 'taskItem') {
            todo.removeAttribute('data-w-e-type');
            continue;
        }
        const item = document.createElement('li');
        item.dataset.type = 'taskItem';
        item.dataset.checked = todo.getAttribute('data-checked') === 'true' || todo.querySelector('input[checked]') ? 'true' : 'false';
        const paragraph = document.createElement('p');
        paragraph.append(...Array.from(todo.childNodes).filter(node => !(node instanceof HTMLInputElement)));
        item.append(paragraph);
        const list = document.createElement('ul');
        list.dataset.type = 'taskList';
        list.append(item);
        todo.replaceWith(list);
    }
    for (const item of template.content.querySelectorAll('li')) {
        const checkbox = item.querySelector(':scope > input[type="checkbox"], :scope > p > input[type="checkbox"]');
        if (checkbox) {
            item.dataset.type = 'taskItem';
            item.dataset.checked = checkbox.hasAttribute('checked') ? 'true' : 'false';
            item.parentElement?.setAttribute('data-type', 'taskList');
            checkbox.remove();
        }
    }
    return template.innerHTML;
}

/** 不覆盖已保存的 HTML，除非用户真的编辑；任务列表导出兼容现有只读预览。 */
export function serializeHtml(html: string): string {
    const template = document.createElement('template');
    template.innerHTML = html;
    for (const item of template.content.querySelectorAll('li[data-type="taskItem"]')) {
        item.setAttribute('data-w-e-type', 'todo');
        const input = item.querySelector('input');
        if (input) {
            input.setAttribute('type', 'checkbox');
            input.setAttribute('disabled', '');
            if (item.getAttribute('data-checked') === 'true') input.setAttribute('checked', '');
            else input.removeAttribute('checked');
        }
    }
    return compatibleEditorHtml(template.innerHTML);
}

/** 遇到不兼容结构时阻止保存，避免编辑器静默丢失历史正文或媒体。 */
export function assertContentPreserved(original: string, parsed: string): void {
    const source = document.createElement('template');
    const result = document.createElement('template');
    source.innerHTML = original;
    result.innerHTML = parsed;
    const text = (fragment: DocumentFragment) => fragment.textContent?.replace(/\s|\u200b/g, '') ?? '';
    if (text(source.content) !== text(result.content)) throw new Error('此描述包含尚未兼容的内容，已保留原文，请取消编辑');
    for (const tag of ['img', 'video']) {
        const urls = (fragment: DocumentFragment) => Array.from(fragment.querySelectorAll(tag)).map(x => x.getAttribute('src') ?? x.querySelector('source')?.getAttribute('src') ?? '').sort();
        if (JSON.stringify(urls(source.content)) !== JSON.stringify(urls(result.content))) throw new Error('此描述包含尚未兼容的媒体，已保留原文，请取消编辑');
    }
    for (const tag of ['td', 'th']) {
        if (source.content.querySelectorAll(tag).length !== result.content.querySelectorAll(tag).length) throw new Error('此描述包含尚未兼容的表格，已保留原文，请取消编辑');
    }
}
