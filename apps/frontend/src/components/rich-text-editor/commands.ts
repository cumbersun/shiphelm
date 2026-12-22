import type { ComponentType } from 'react';
import { IconBlockquote, IconH1, IconH2, IconH3, IconList, IconListCheck, IconListNumbers, IconPhoto, IconPilcrow, IconSeparatorHorizontal, IconSourceCode, IconTable, IconVideo, type IconProps } from '@/ui/icons';
import type { Editor } from '@tiptap/core';

export type ToolKey = 'undo' | 'redo' | 'headerSelect' | 'bold' | 'italic' | 'bulletedList' | 'numberedList' | 'insertLink' | 'uploadImage' | 'underline' | 'through' | 'color' | 'bgColor' | 'clearStyle' | 'blockquote' | 'codeBlock' | 'divider' | 'insertTable' | 'todo' | 'uploadVideo';
export const TOOL_GROUPS: ToolKey[][] = [
    ['undo', 'redo'], ['headerSelect'], ['bold', 'italic'], ['bulletedList', 'numberedList'], ['insertLink', 'uploadImage'],
    ['underline', 'through', 'color', 'bgColor', 'clearStyle'], ['blockquote', 'codeBlock', 'divider', 'insertTable', 'todo'], ['uploadVideo'],
];
export const LABELS: Record<ToolKey, string> = {
    undo: '撤销', redo: '重做', headerSelect: '正文', bold: '加粗', italic: '斜体', bulletedList: '无序列表', numberedList: '有序列表',
    insertLink: '链接', uploadImage: '上传图片', underline: '下划线', through: '删除线', color: '文字颜色', bgColor: '背景色',
    clearStyle: '清除格式', blockquote: '引用', codeBlock: '代码块', divider: '分割线', insertTable: '表格', todo: '待办', uploadVideo: '上传视频',
};
export function executeTool(editor: Editor, key: ToolKey): void {
    const chain = editor.chain().focus();
    switch (key) {
        case 'undo': chain.undo().run(); break;
        case 'redo': chain.redo().run(); break;
        case 'bold': chain.toggleBold().run(); break;
        case 'italic': chain.toggleItalic().run(); break;
        case 'underline': chain.toggleUnderline().run(); break;
        case 'through': chain.toggleStrike().run(); break;
        case 'bulletedList': chain.toggleBulletList().run(); break;
        case 'numberedList': chain.toggleOrderedList().run(); break;
        case 'todo': chain.toggleTaskList().run(); break;
        case 'blockquote': chain.toggleBlockquote().run(); break;
        case 'codeBlock': chain.toggleCodeBlock().run(); break;
        case 'divider': chain.setHorizontalRule().run(); break;
        case 'insertTable': chain.insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run(); break;
        case 'clearStyle': chain.unsetAllMarks().clearNodes().run(); break;
    }
}
export function isToolActive(editor: Editor, key: ToolKey): boolean {
    const names: Partial<Record<ToolKey, string>> = { through: 'strike', bulletedList: 'bulletList', numberedList: 'orderedList', todo: 'taskList', codeBlock: 'codeBlock' };
    return editor.isActive(names[key] ?? key);
}
export interface SlashCommand { key: string; label: string; search: string; group: 'text' | 'list' | 'media' | 'block'; icon: ComponentType<IconProps>; shortcut?: string }
/** `/` 命令菜单：按分组展示图标与 Tiptap 实际生效的快捷键（无快捷键的项不显示）。 */
export const SLASH_COMMANDS: SlashCommand[] = [
    { key: 'paragraph', label: '正文', search: 'text paragraph zhengwen', group: 'text', icon: IconPilcrow, shortcut: 'Mod-Alt-0' },
    { key: 'h1', label: '一级标题', search: 'heading title h1 biaoti', group: 'text', icon: IconH1, shortcut: 'Mod-Alt-1' },
    { key: 'h2', label: '二级标题', search: 'heading title h2 biaoti', group: 'text', icon: IconH2, shortcut: 'Mod-Alt-2' },
    { key: 'h3', label: '三级标题', search: 'heading title h3 biaoti', group: 'text', icon: IconH3, shortcut: 'Mod-Alt-3' },
    { key: 'bulletedList', label: LABELS.bulletedList, search: 'bulletedlist bullet list wuxu', group: 'list', icon: IconList, shortcut: 'Mod-Shift-8' },
    { key: 'numberedList', label: LABELS.numberedList, search: 'numberedlist ordered list youxu', group: 'list', icon: IconListNumbers, shortcut: 'Mod-Shift-7' },
    { key: 'todo', label: LABELS.todo, search: 'todo checklist task daiban', group: 'list', icon: IconListCheck, shortcut: 'Mod-Shift-9' },
    { key: 'uploadImage', label: LABELS.uploadImage, search: 'uploadimage image photo tupian', group: 'media', icon: IconPhoto },
    { key: 'uploadVideo', label: LABELS.uploadVideo, search: 'uploadvideo video shipin', group: 'media', icon: IconVideo },
    { key: 'insertTable', label: LABELS.insertTable, search: 'inserttable table biaoge', group: 'media', icon: IconTable },
    { key: 'codeBlock', label: LABELS.codeBlock, search: 'codeblock code daima', group: 'block', icon: IconSourceCode, shortcut: 'Mod-Alt-c' },
    { key: 'blockquote', label: LABELS.blockquote, search: 'blockquote quote yinyong', group: 'block', icon: IconBlockquote, shortcut: 'Mod-Shift-b' },
    { key: 'divider', label: LABELS.divider, search: 'divider hr separator fengexian', group: 'block', icon: IconSeparatorHorizontal },
];
const IS_MAC = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
/** Tiptap 快捷键转展示文案：Mac 用 ⌘⌥⇧，其他平台用 Ctrl/Alt/Shift。 */
export function formatShortcut(shortcut: string): string {
    const parts = shortcut.split('-').map(part => {
        if (part === 'Mod') return IS_MAC ? '⌘' : 'Ctrl';
        if (part === 'Alt') return IS_MAC ? '⌥' : 'Alt';
        if (part === 'Shift') return IS_MAC ? '⇧' : 'Shift';
        return part.toUpperCase();
    });
    return parts.join(IS_MAC ? ' ' : '+');
}
export interface SlashState { from: number; to: number; query: string }
export function getSlashState(editor: Editor): SlashState | null {
    const { $from, empty } = editor.state.selection;
    if (!empty || !editor.isEditable || $from.parent.type.name !== 'paragraph' || editor.isActive('codeBlock')) return null;
    const before = $from.parent.textBetween(0, $from.parentOffset, '\n', '\ufffc');
    const match = /(?:^|\s)\/([^\s/]{0,30})$/.exec(before);
    return match ? { from: $from.pos - match[1].length - 1, to: $from.pos, query: match[1] } : null;
}
