import { Extension, Node, mergeAttributes, type JSONContent } from '@tiptap/core';
import StarterKit from '@tiptap/starter-kit';
import Code from '@tiptap/extension-code';
import Image from '@tiptap/extension-image';
import { TableKit } from '@tiptap/extension-table';
import { TaskItem, TaskList } from '@tiptap/extension-list';
import { TextStyleKit } from '@tiptap/extension-text-style';
import TextAlign from '@tiptap/extension-text-align';
import Placeholder from '@tiptap/extension-placeholder';
import { Markdown } from '@tiptap/markdown';
import { EditorCodeBlock } from './codeBlock';

const MediaImage = Image.extend({
    addAttributes() {
        return {
            ...this.parent?.(),
            width: { default: null }, height: { default: null },
            style: { default: null, parseHTML: el => el.getAttribute('style') },
        };
    },
});
const Video = Node.create({
    name: 'video', group: 'block', atom: true, draggable: true,
    addAttributes() {
        return {
            src: { default: null, parseHTML: el => el.getAttribute('src') || el.querySelector('source')?.getAttribute('src') },
            poster: { default: null }, width: { default: null }, height: { default: null },
            style: { default: null },
        };
    },
    parseHTML() { return [{ tag: 'video' }]; },
    renderHTML({ HTMLAttributes }) { return ['video', mergeAttributes(HTMLAttributes, { controls: 'controls', playsinline: 'true' })]; },
});
const LegacyAttributes = Extension.create({
    name: 'legacyAttributes',
    addGlobalAttributes() {
        return [{
            types: ['paragraph', 'heading', 'table', 'tableCell', 'tableHeader', 'bulletList', 'orderedList', 'listItem', 'blockquote'],
            attributes: {
                style: { default: null, parseHTML: el => {
                    // 预览用的列宽不能变成可合并/拆分复制的普通样式，宽度由 colwidth 统一维护。
                    const copy = el.cloneNode(false) as HTMLElement;
                    if ((el.matches('td, th') && el.hasAttribute('data-colwidth')) || (el.matches('table') && el.querySelector('[data-colwidth]'))) {
                        copy.style.removeProperty('width');
                        copy.style.removeProperty('min-width');
                    }
                    return copy.getAttribute('style') || null;
                } },
                width: { default: null }, height: { default: null },
            },
        }];
    },
});

// @tiptap/markdown 的段落解析会把「只含一张图片的段落」拆成独立图片（按块级图片设计）；本编辑器图片为行内节点，
// 落在块容器里会使文档非法、任何编辑都报错。解析后把块容器里游离的行内节点包回段落，序列化保持默认。
const INLINE_TYPES = new Set(['text', 'image', 'hardBreak']);
const INLINE_CONTAINERS = new Set(['paragraph', 'heading', 'codeBlock']);
function wrapStrayInline(node: JSONContent): JSONContent {
    if (!node.content || INLINE_CONTAINERS.has(node.type ?? '')) return node;
    const content: JSONContent[] = [];
    let run: JSONContent | null = null;
    for (const child of node.content) {
        if (INLINE_TYPES.has(child.type ?? '')) {
            if (!run) { run = { type: 'paragraph', content: [] }; content.push(run); }
            run.content!.push(child);
        } else { run = null; content.push(wrapStrayInline(child)); }
    }
    return { ...node, content };
}
const MarkdownDocument = Markdown.extend({
    onBeforeCreate(event) {
        this.parent?.(event);
        const manager = this.editor.markdown;
        if (!manager) return;
        const parse = manager.parse.bind(manager);
        manager.parse = (markdown: string) => wrapStrayInline(parse(markdown));
        const initial = this.editor.options.content;
        if (initial && typeof initial === 'object' && !Array.isArray(initial) && 'type' in initial) this.editor.options.content = wrapStrayInline(initial as JSONContent);
    },
});

// Markdown 允许行内代码与链接、加粗等叠加（如 [`<Link>`](url)）；默认行内代码排斥一切标记，解析出的叠加会使文档非法。
// 仅 markdown 模式放开为只排斥自身（ProseMirror 默认），HTML 描述编辑保持原规则。
const MarkdownCode = Code.extend({ excludes: 'code' });

export const SLASH_HINT = '输入 / 快速插入内容';

/**
 * slashHint：空文档提示「placeholder，输入 / 快速插入内容」，有内容时光标所在的顶层空段落也提示 / 命令（同 Linear）。
 * markdown：读写 Markdown 文档；去掉 Markdown 无法表达的颜色字号、对齐、视频、图片尺寸与列宽，避免编辑所见与保存结果不一致。
 */
export function createExtensions(placeholder: string, { slashHint = false, markdown = false }: { slashHint?: boolean; markdown?: boolean } = {}) {
    return [
        // 末尾空段落只对列表关闭：列表可连按回车跳出，补空段落反而让编辑态比预览多一行；表格、代码块等仍需它才能在其后续写。
        StarterKit.configure({ codeBlock: false, trailingNode: { notAfter: ['bulletList', 'orderedList', 'taskList'] }, link: { openOnClick: false, autolink: true }, ...(markdown ? { code: false } : {}) }), EditorCodeBlock,
        ...(markdown ? [MarkdownCode] : []),
        // 行内图片：保持 <p><img></p> 结构，与只读预览和历史数据一致，不在编辑时拆出空段落。
        MediaImage.configure({ inline: true, allowBase64: false, resize: markdown ? false : { enabled: true, directions: ['bottom-left', 'bottom-right'], minWidth: 40, minHeight: 24, alwaysPreserveAspectRatio: true } }),
        ...(markdown ? [] : [Video]),
        TableKit.configure({ table: { resizable: !markdown } }),
        TaskList, TaskItem.configure({ nested: true, HTMLAttributes: { 'data-type': 'taskItem' }, a11y: { checkboxLabel: node => `待办：${node.textContent || '空待办'}` } }),
        ...(markdown ? [MarkdownDocument] : [TextStyleKit, TextAlign.configure({ types: ['heading', 'paragraph'] }), LegacyAttributes]),
        Placeholder.configure({
            placeholder: slashHint ? ({ editor, pos }) => {
                if (editor.isEmpty) return placeholder ? `${placeholder}，${SLASH_HINT}` : SLASH_HINT;
                return editor.state.doc.resolve(pos).depth === 0 ? SLASH_HINT : '';
            } : placeholder,
        }),
    ];
}
