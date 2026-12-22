/** Console-owned commands, aligned with the requirement description's slash interaction. */
import type { Editor } from '@tiptap/core';
import { IconPilcrow, IconH1, IconH2, IconH3, IconList, IconListNumbers, IconListCheck, IconQuote, IconCode, IconTable, IconSeparatorHorizontal, IconLink, IconPhoto, IconUpload } from '@/components/ui/icons';

export const markdownCommands = [
    { key: 'paragraph', label: '正文', search: 'text paragraph zhengwen', icon: IconPilcrow },
    { key: 'h1', label: '一级标题', search: 'heading title h1 biaoti', icon: IconH1 },
    { key: 'h2', label: '二级标题', search: 'heading title h2 biaoti', icon: IconH2 },
    { key: 'h3', label: '三级标题', search: 'heading title h3 biaoti', icon: IconH3 },
    { key: 'bullet', label: '无序列表', search: 'bullet list wuxu', icon: IconList },
    { key: 'ordered', label: '有序列表', search: 'ordered list youxu', icon: IconListNumbers },
    { key: 'task', label: '待办', search: 'todo checklist task daiban', icon: IconListCheck },
    { key: 'table', label: '表格', search: 'table biaoge', icon: IconTable },
    { key: 'code', label: '代码块', search: 'code daima', icon: IconCode },
    { key: 'quote', label: '引用', search: 'quote yinyong', icon: IconQuote },
    { key: 'divider', label: '分割线', search: 'divider separator fengexian', icon: IconSeparatorHorizontal },
    { key: 'link', label: '链接', search: 'link lianjie', icon: IconLink },
    { key: 'upload', label: '上传图片', search: 'upload image photo tupian shangchuan', icon: IconUpload },
    { key: 'image', label: '图片链接', search: 'image photo tupian', icon: IconPhoto, IconUpload },
] as const;
export type MarkdownCommand = typeof markdownCommands[number]['key'];
export interface SlashState { from: number; to: number; query: string }
export function getSlashState(editor: Editor): SlashState | null {
    const { $from, empty } = editor.state.selection;
    if (!empty || !editor.isEditable || editor.view.composing || $from.parent.type.name !== 'paragraph') return null;
    const before = $from.parent.textBetween(0, $from.parentOffset, '\n', '\ufffc');
    const match = /(?:^|\s)\/([^\s/]{0,30})$/.exec(before);
    return match ? { from: $from.pos - match[1].length - 1, to: $from.pos, query: match[1] } : null;
}
export function runMarkdownCommand(editor: Editor, key: MarkdownCommand) {
    const chain = editor.chain().focus();
    switch (key) {
        case 'paragraph': chain.setParagraph().run(); break;
        case 'h1': case 'h2': case 'h3': chain.setHeading({ level: Number(key[1]) as 1 | 2 | 3 }).run(); break;
        case 'bullet': chain.toggleBulletList().run(); break;
        case 'ordered': chain.toggleOrderedList().run(); break;
        case 'task': chain.toggleTaskList().run(); break;
        case 'table': chain.insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run(); break;
        case 'code': chain.toggleCodeBlock().run(); break;
        case 'quote': chain.toggleBlockquote().run(); break;
        case 'divider': chain.setHorizontalRule().run(); break;
    }
}
