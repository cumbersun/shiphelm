import { useEffect, useLayoutEffect, useRef, useState, type ComponentType, type ReactNode } from 'react';
import type { Editor } from '@tiptap/core';
import {
    IconArrowBackUp, IconArrowForwardUp, IconBold, IconItalic, IconList, IconListNumbers, IconLink, IconPhoto,
    IconUnderline, IconStrikethrough, IconTextColor, IconHighlight, IconClearFormatting, IconBlockquote,
    IconCode, IconSeparator, IconTable, IconCheckbox, IconVideo, IconDots, IconChevronDown, type IconProps,
} from '@/ui/icons';
import { executeTool, isToolActive, LABELS, TOOL_GROUPS, type ToolKey } from './commands';

const ICONS: Partial<Record<ToolKey, ComponentType<IconProps>>> = {
    undo: IconArrowBackUp, redo: IconArrowForwardUp, bold: IconBold, italic: IconItalic, bulletedList: IconList,
    numberedList: IconListNumbers, insertLink: IconLink, uploadImage: IconPhoto, underline: IconUnderline,
    through: IconStrikethrough, color: IconTextColor, bgColor: IconHighlight, clearStyle: IconClearFormatting,
    blockquote: IconBlockquote, codeBlock: IconCode, divider: IconSeparator, insertTable: IconTable, todo: IconCheckbox, uploadVideo: IconVideo,
};
const ORDER = TOOL_GROUPS.flat();

export function Toolbar({ editor, disabled, onUpload, trailing }: { editor: Editor; disabled: boolean; onUpload: (kind: 'image' | 'video') => void; trailing?: ReactNode }) {
    const root = useRef<HTMLDivElement>(null);
    const trail = useRef<HTMLDivElement>(null);
    const [count, setCount] = useState(ORDER.length);
    const [panel, setPanel] = useState<ToolKey | 'more' | null>(null);
    const [link, setLink] = useState('');
    const first = new Set(TOOL_GROUPS.slice(1).map(group => group[0]));
    useLayoutEffect(() => {
        const el = root.current;
        if (!el) return;
        const resize = () => {
            const costs = ORDER.map((key, index) => (key === 'headerSelect' ? 72 : ['insertLink', 'uploadImage', 'color', 'bgColor'].includes(key) ? 38 : 28) + (index === 0 ? 0 : first.has(key) ? 8 : 2));
            // 右侧状态区占用的宽度不参与按钮排布，放不下的按钮收进「更多」。
            const width = (el.clientWidth || 800) - (trail.current?.offsetWidth ? trail.current.offsetWidth + 8 : 0);
            let remaining = width - 12 - (costs.reduce((sum, value) => sum + value, 0) > width - 12 ? 36 : 0);
            let next = 0;
            for (const cost of costs) { if (cost > remaining) break; remaining -= cost; next++; }
            setCount(next); setPanel(null);
        };
        resize();
        const observer = new ResizeObserver(resize);
        observer.observe(el);
        if (trail.current) observer.observe(trail.current);
        return () => observer.disconnect();
    }, []);
    useEffect(() => {
        if (!panel) return;
        const container = root.current?.closest('.crte');
        const dismiss = (event: Event) => {
            if ((event as KeyboardEvent).key === 'Escape') { event.preventDefault(); event.stopPropagation(); setPanel(null); editor.commands.focus(); }
        };
        container?.addEventListener('keydown', dismiss);
        return () => container?.removeEventListener('keydown', dismiss);
    }, [panel, editor]);
    const activate = (key: ToolKey) => {
        if (['headerSelect', 'insertLink', 'color', 'bgColor'].includes(key)) {
            if (key === 'insertLink') setLink(editor.getAttributes('link').href ?? '');
            setPanel(panel === key ? null : key); return;
        }
        setPanel(null);
        if (key === 'uploadImage' || key === 'uploadVideo') onUpload(key === 'uploadImage' ? 'image' : 'video');
        else executeTool(editor, key);
    };
    const button = (key: ToolKey, more = false) => {
        const Icon = ICONS[key];
        const unavailable = disabled || (key === 'undo' && !editor.can().undo()) || (key === 'redo' && !editor.can().redo());
        return <button key={key} type="button" title={LABELS[key]} aria-label={LABELS[key]} disabled={unavailable}
            aria-pressed={isToolActive(editor, key)} data-menu-key={key} data-group-start={!more && first.has(key) || undefined}
            className={key === 'headerSelect' ? 'crte-heading-button' : ''}
            onMouseDown={event => event.preventDefault()} onClick={() => activate(key)}>
            {Icon ? <Icon size={14} stroke={1.7} aria-hidden /> : <span>{[1, 2, 3, 4, 5, 6].find(level => editor.isActive('heading', { level })) ? `标题 ${editor.getAttributes('heading').level}` : '正文'}</span>}
            {more ? <span>{LABELS[key]}</span> : null}
            {['headerSelect', 'insertLink', 'uploadImage', 'color', 'bgColor'].includes(key) && !more ? <IconChevronDown size={10} aria-hidden /> : null}
        </button>;
    };
    const closeOnOutside = (event: React.FocusEvent) => {
        if (event.relatedTarget instanceof Node && root.current?.contains(event.relatedTarget)) return;
        setPanel(null);
    };
    return <div ref={root} className="crte-toolbar" role="toolbar" aria-label="文本编辑工具" onBlur={closeOnOutside}
        onKeyDown={event => { if (event.key === 'Escape') { event.stopPropagation(); setPanel(null); editor.commands.focus(); } }}>
        {ORDER.slice(0, count).map(key => button(key))}
        {count < ORDER.length ? <button type="button" title="更多编辑工具" aria-label="更多编辑工具" aria-expanded={panel === 'more'} disabled={disabled} onMouseDown={event => event.preventDefault()} onClick={() => setPanel(panel === 'more' ? null : 'more')}><IconDots size={14} aria-hidden /></button> : null}
        <div ref={trail} className="crte-toolbar-trailing">{trailing}</div>
        {panel === 'more' ? <div className="crte-panel crte-more" role="group" aria-label="更多编辑工具">{ORDER.slice(count).map(key => button(key, true))}</div> : null}
        {panel === 'headerSelect' ? <div className="crte-panel" role="group" aria-label="标题格式">
            <button type="button" onMouseDown={e => e.preventDefault()} onClick={() => { editor.chain().focus().setParagraph().run(); setPanel(null); }}>正文</button>
            {([1, 2, 3, 4, 5, 6] as const).map(level => <button key={level} type="button" onMouseDown={e => e.preventDefault()} onClick={() => { editor.chain().focus().setHeading({ level }).run(); setPanel(null); }}>标题 {level}</button>)}
        </div> : null}
        {panel === 'insertLink' ? <form className="crte-panel crte-link" onSubmit={event => {
            event.preventDefault(); const href = link.trim();
            if (href && !/^(https?:\/\/|mailto:|\/|#)/i.test(href)) return;
            if (href) editor.chain().focus().extendMarkRange('link').setLink({ href }).run();
            else editor.chain().focus().extendMarkRange('link').unsetLink().run();
            setPanel(null);
        }}><label>链接地址<input autoFocus aria-label="链接地址" placeholder="https://" value={link} onChange={e => setLink(e.target.value)} /></label><button type="submit">确定</button><button type="button" onClick={() => { editor.chain().focus().unsetLink().run(); setPanel(null); }}>取消链接</button></form> : null}
        {panel === 'color' || panel === 'bgColor' ? <div className="crte-panel crte-colors"><label>{LABELS[panel]}<input type="color" aria-label={LABELS[panel]} onChange={e => { if (panel === 'color') editor.chain().focus().setColor(e.target.value).run(); else editor.chain().focus().setBackgroundColor(e.target.value).run(); }} /></label><button type="button" onClick={() => { if (panel === 'color') editor.chain().focus().unsetColor().run(); else editor.chain().focus().unsetBackgroundColor().run(); setPanel(null); }}>默认颜色</button></div> : null}
    </div>;
}
