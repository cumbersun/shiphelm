import { useCallback, useEffect, useRef, useState, type ComponentType } from 'react';
import type { Editor } from '@tiptap/core';
import { BubbleMenu } from '@tiptap/react/menus';
import { CellSelection } from '@tiptap/pm/tables';
import {
    IconBlockquote, IconBold, IconCheck, IconChevronDown, IconCode, IconItalic, IconLink, IconList, IconListCheck, IconListNumbers,
    IconSourceCode, IconStrikethrough, IconUnderline, type IconProps,
} from '@/ui/icons';
import { EditorTip } from './EditorTip';

type Mark = { key: string; label: string; icon: ComponentType<IconProps>; active: (editor: Editor) => boolean; run: (editor: Editor) => void };

const TEXT_STYLES = [
    { key: 'paragraph', label: '正文', active: (e: Editor) => e.isActive('paragraph'), run: (e: Editor) => e.chain().focus().setParagraph().run() },
    ...([1, 2, 3] as const).map(level => ({ key: `h${level}`, label: ['一级标题', '二级标题', '三级标题'][level - 1], active: (e: Editor) => e.isActive('heading', { level }), run: (e: Editor) => e.chain().focus().setHeading({ level }).run() })),
];
const LISTS = [
    { key: 'bullet', label: '无序列表', icon: IconList, active: (e: Editor) => e.isActive('bulletList'), run: (e: Editor) => e.chain().focus().toggleBulletList().run() },
    { key: 'ordered', label: '有序列表', icon: IconListNumbers, active: (e: Editor) => e.isActive('orderedList'), run: (e: Editor) => e.chain().focus().toggleOrderedList().run() },
    { key: 'task', label: '待办', icon: IconListCheck, active: (e: Editor) => e.isActive('taskList'), run: (e: Editor) => e.chain().focus().toggleTaskList().run() },
];
const MARKS: Mark[][] = [
    [
        { key: 'bold', label: '加粗', icon: IconBold, active: e => e.isActive('bold'), run: e => e.chain().focus().toggleBold().run() },
        { key: 'italic', label: '斜体', icon: IconItalic, active: e => e.isActive('italic'), run: e => e.chain().focus().toggleItalic().run() },
        { key: 'strike', label: '删除线', icon: IconStrikethrough, active: e => e.isActive('strike'), run: e => e.chain().focus().toggleStrike().run() },
        { key: 'underline', label: '下划线', icon: IconUnderline, active: e => e.isActive('underline'), run: e => e.chain().focus().toggleUnderline().run() },
    ],
    [
        { key: 'blockquote', label: '引用', icon: IconBlockquote, active: e => e.isActive('blockquote'), run: e => e.chain().focus().toggleBlockquote().run() },
        { key: 'code', label: '行内代码', icon: IconCode, active: e => e.isActive('code'), run: e => e.chain().focus().toggleCode().run() },
        { key: 'codeBlock', label: '代码块', icon: IconSourceCode, active: e => e.isActive('codeBlock'), run: e => e.chain().focus().toggleCodeBlock().run() },
    ],
];

// BubbleMenu 在 options / shouldShow 引用变化时会派发事务；编辑器每次事务都会重渲染，必须保持引用稳定，否则无限循环。
const BUBBLE_OPTIONS = { placement: 'top', offset: 8 } as const;

/** 选中文字后浮出的格式条（参考 Linear）：文本样式、常用标记、链接、引用、代码、列表。不含评论等平台未提供的能力。 */
export function SelectionMenu({ editor, disabled }: { editor: Editor; disabled: boolean }) {
    const [panel, setPanel] = useState<'style' | 'list' | 'link' | null>(null);
    const [href, setHref] = useState('');
    const style = TEXT_STYLES.find(item => item.active(editor)) ?? TEXT_STYLES[0];
    const list = LISTS.find(item => item.active(editor));
    const inCode = editor.isActive('code');
    const disabledRef = useRef(disabled); disabledRef.current = disabled;
    const shouldShow = useCallback(({ editor: current, state, from, to }: { editor: Editor; state: Editor['state']; from: number; to: number }) => {
        if (disabledRef.current || !current.isEditable || from === to) return false;
        // 表格多选、图片/视频、代码块内不显示（各自有专用操作条）。
        if (state.selection instanceof CellSelection || current.isActive('codeBlock') || current.isActive('image') || current.isActive('video')) return false;
        return state.doc.textBetween(from, to, ' ').trim().length > 0;
    }, []);
    const keep = (event: React.MouseEvent) => event.preventDefault();
    // 选区收起（菜单隐藏）时关闭展开的下拉与链接输入。
    useEffect(() => { if (editor.state.selection.empty && panel) setPanel(null); });
    const applyLink = () => {
        const value = href.trim();
        if (value && !/^(https?:\/\/|mailto:|\/|#)/i.test(value)) return;
        if (value) editor.chain().focus().extendMarkRange('link').setLink({ href: value }).run();
        else editor.chain().focus().extendMarkRange('link').unsetLink().run();
        setPanel(null);
    };
    return <BubbleMenu editor={editor} className="crte-bubble" options={BUBBLE_OPTIONS} shouldShow={shouldShow}
        onKeyDown={event => { if (event.key === 'Escape') { event.stopPropagation(); setPanel(null); editor.commands.focus(); } }}>
        {panel === 'link' ? <form className="crte-bubble-link" onSubmit={event => { event.preventDefault(); applyLink(); }}>
            <input autoFocus aria-label="链接地址" placeholder="粘贴或输入链接，回车确认" value={href} onChange={event => setHref(event.target.value)} />
            <button type="submit">确定</button>
            {editor.isActive('link') ? <button type="button" onMouseDown={keep} onClick={() => { editor.chain().focus().extendMarkRange('link').unsetLink().run(); setPanel(null); }}>移除链接</button> : null}
        </form> : <>
            <div className="crte-bubble-anchor">
                <EditorTip label="文本样式" disabled={panel === 'style'}>
                    <button type="button" className="crte-bubble-text" aria-label={`文本样式：${style.label}`} aria-expanded={panel === 'style'} onMouseDown={keep}
                        onClick={() => setPanel(panel === 'style' ? null : 'style')}><span>Aa</span><IconChevronDown size={12} aria-hidden /></button>
                </EditorTip>
                {panel === 'style' ? <div className="crte-bubble-panel" role="menu" aria-label="文本样式">
                    {TEXT_STYLES.map(item => <button key={item.key} type="button" role="menuitemradio" aria-checked={item === style} data-style={item.key} onMouseDown={keep}
                        onClick={() => { item.run(editor); setPanel(null); }}><span>{item.label}</span>{item === style ? <IconCheck size={14} aria-hidden /> : null}</button>)}
                </div> : null}
            </div>
            {MARKS.map((group, index) => <div key={index} className="crte-bubble-group">
                {group.map(mark => {
                    const Icon = mark.icon;
                    // 行内代码排斥其他标记：选区为行内代码时，加粗等不可用并说明原因。
                    const blocked = index === 0 && inCode;
                    return <EditorTip key={mark.key} label={blocked ? `${mark.label}（行内代码中不可用）` : mark.label}>
                        <button type="button" aria-label={mark.label} aria-pressed={mark.active(editor)} disabled={blocked} onMouseDown={keep} onClick={() => mark.run(editor)}><Icon size={16} stroke={1.7} aria-hidden /></button>
                    </EditorTip>;
                })}
                {index === 0 ? <EditorTip label={inCode ? '链接（行内代码中不可用）' : '链接'}>
                    <button type="button" aria-label="链接" aria-pressed={editor.isActive('link')} disabled={inCode} onMouseDown={keep}
                        onClick={() => { setHref(editor.getAttributes('link').href ?? ''); setPanel('link'); }}><IconLink size={16} stroke={1.7} aria-hidden /></button>
                </EditorTip> : null}
            </div>)}
            <div className="crte-bubble-anchor crte-bubble-group">
                <EditorTip label="列表" disabled={panel === 'list'}>
                    <button type="button" aria-label="列表" aria-pressed={Boolean(list)} aria-expanded={panel === 'list'} onMouseDown={keep}
                        onClick={() => setPanel(panel === 'list' ? null : 'list')}>{(() => { const Icon = list?.icon ?? IconList; return <Icon size={16} stroke={1.7} aria-hidden />; })()}<IconChevronDown size={12} aria-hidden /></button>
                </EditorTip>
                {panel === 'list' ? <div className="crte-bubble-panel" role="menu" aria-label="列表">
                    {LISTS.map(item => { const Icon = item.icon; return <button key={item.key} type="button" role="menuitemcheckbox" aria-checked={item === list} onMouseDown={keep}
                        onClick={() => { item.run(editor); setPanel(null); }}><Icon size={16} stroke={1.6} aria-hidden /><span>{item.label}</span>{item === list ? <IconCheck size={14} aria-hidden /> : null}</button>; })}
                </div> : null}
            </div>
        </>}
    </BubbleMenu>;
}
