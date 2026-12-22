import DOMPurify from 'dompurify';
import { $view } from '@milkdown/utils';
import { htmlSchema } from '@milkdown/preset-commonmark';
import type { NodeViewConstructor } from '@milkdown/prose/view';
import { RICH_TEXT_HTML_ALLOWED_ATTR, RICH_TEXT_HTML_ALLOWED_TAGS } from '@/components/richTextHtml';

/**
 * 让编辑器里的原始 HTML 渲染成真实内容，而不是一坨源码。
 *
 * commonmark 自带的 `htmlSchema` 是 `atom: true` + `group: 'inline'`，`toDOM` 直接
 * 把源码当 textContent 塞进 `<span>` —— 所以产品方案文档里的 HTML 表格在编辑态是
 * 满屏 `<td>xxx</td>`，作者根本没法确认自己改对没有。
 *
 * 这里只换视图（`$view`），不动 schema：`attrs.value` 仍是原样进出，
 * `toMarkdown` 一个字符都不改写 —— 实测保存前后 HTML 表格块逐字节一致，
 * 这份无损性是现状白送的，不值得为了「结构更正确」去接管序列化把它赌掉。
 *
 * 节点仍是 atom，表格内部不可直接编辑；改内容走右上角的「编辑 HTML」按钮。
 */

/** 块级标签打头的 HTML 才需要撑开成块，`<br>` / `<span>` 这类保持行内。 */
const BLOCK_LEVEL_START = /^\s*<(table|div|details|section|article|figure|blockquote|ul|ol|dl|pre|h[1-6])\b/i;

function sanitize(html: string): string {
    return DOMPurify.sanitize(html, {
        ALLOWED_TAGS: RICH_TEXT_HTML_ALLOWED_TAGS,
        ALLOWED_ATTR: RICH_TEXT_HTML_ALLOWED_ATTR,
    });
}

function buildEditButton(onEdit: () => void): HTMLButtonElement {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'md-html-block__edit';
    button.textContent = '编辑 HTML';
    button.contentEditable = 'false';
    button.addEventListener('mousedown', (event) => {
        // 不让 ProseMirror 把这次 mousedown 当成选区操作
        event.preventDefault();
        event.stopPropagation();
    });
    button.addEventListener('click', (event) => {
        event.preventDefault();
        event.stopPropagation();
        onEdit();
    });
    return button;
}

export interface HtmlBlockViewOptions {
    /** 打开源码编辑弹层，resolve 出新的 HTML；用户取消时 resolve undefined。 */
    onRequestEdit: (value: string) => Promise<string | undefined>;
}

export function htmlBlockView({ onRequestEdit }: HtmlBlockViewOptions) {
    const view: NodeViewConstructor = (node, editorView, getPos) => {
        const dom = document.createElement('span');
        dom.className = 'md-html-block';
        dom.setAttribute('data-type', 'html');
        // atom 节点内部不参与编辑，交给浏览器当整体处理
        dom.contentEditable = 'false';

        const content = document.createElement('span');
        content.className = 'md-html-block__content';

        const render = (value: string) => {
            const isBlock = BLOCK_LEVEL_START.test(value);
            // inline 节点会被 PM 包进 <p>，块级内容得自己撑成 block 才不会挤成一行
            dom.classList.toggle('md-html-block--block', isBlock);
            content.innerHTML = sanitize(value);
        };

        render(node.attrs.value ?? '');

        const commitEdit = async () => {
            const pos = typeof getPos === 'function' ? getPos() : undefined;
            if (pos == null) return;
            const current = editorView.state.doc.nodeAt(pos);
            const next = await onRequestEdit(current?.attrs.value ?? node.attrs.value ?? '');
            if (next === undefined) return;

            // 重新取一次位置：弹层开着的这段时间文档可能已经变了
            const livePos = typeof getPos === 'function' ? getPos() : undefined;
            if (livePos == null) return;
            const target = editorView.state.doc.nodeAt(livePos);
            if (!target || target.type.name !== 'html') return;
            editorView.dispatch(
                editorView.state.tr.setNodeMarkup(livePos, undefined, { ...target.attrs, value: next }),
            );
        };

        dom.append(buildEditButton(() => { void commitEdit(); }), content);

        return {
            dom,
            // atom 节点没有可编辑内容，不提供 contentDOM
            update: (updated) => {
                if (updated.type.name !== 'html') return false;
                render(updated.attrs.value ?? '');
                return true;
            },
            // 让点击落在渲染内容上时不进入 PM 的默认处理（避免光标插进表格里）
            stopEvent: (event) => event.type === 'mousedown' || event.type === 'click',
            ignoreMutation: () => true,
        };
    };

    return $view(htmlSchema.node, () => view);
}
