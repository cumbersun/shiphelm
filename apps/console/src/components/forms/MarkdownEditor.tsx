import { RequiredMark } from '@/components/ui/required-mark';
/** Independent Console editor; same Tiptap engine and slash semantics as requirement descriptions. */
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { EditorContent, useEditor } from '@tiptap/react';
import type { Editor } from '@tiptap/core';
import StarterKit from '@tiptap/starter-kit';
import { Markdown } from '@tiptap/markdown';
import { TableKit } from '@tiptap/extension-table';
import { TaskItem, TaskList } from '@tiptap/extension-list';
import Image from '@tiptap/extension-image';
import Placeholder from '@tiptap/extension-placeholder';
import { IconUpload } from '@/components/ui/icons';
import { Button } from '@/components/ui/button';
import { Input, Textarea } from '@/components/ui/input';
import { Dialog } from '@/components/ui/dialog';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { getSlashState, markdownCommands, runMarkdownCommand, type MarkdownCommand, type SlashState } from './markdown-commands';
import { SelectionToolbar } from './SelectionToolbar';
import { UploadPlaceholder, useImageUploads } from './useImageUploads';
import { IMAGE_ACCEPT } from './image-upload';
import './markdown-editor.css';

interface Props {
    id: string;
    value: string;
    onChange: (value: string) => void;
    mode: string;
    onModeChange: (mode: string) => void;
    disabled?: boolean;
    onUploadBlockingChange?: (blocking: boolean) => void;
    invalid?: boolean;
    describedBy?: string;
    renderPreview: (value: string) => ReactNode;
}
const safeURL = (value: string) => {
    try { const url = new URL(value.trim()); return ['http:', 'https:'].includes(url.protocol) ? url.href : ''; }
    catch { return ''; }
};
const SafeImage = Image.extend({
    renderHTML({ HTMLAttributes }) {
        return safeURL(HTMLAttributes.src ?? '')
            ? ['img', { ...HTMLAttributes, src: safeURL(HTMLAttributes.src), referrerpolicy: 'no-referrer' }]
            : ['span', {}, HTMLAttributes.alt || '图片地址不可用'];
    },
});
type Menu = SlashState & { x: number; y: number; height: number };

export function MarkdownEditor({ id, value, onChange, mode, onModeChange, disabled = false, invalid = false, describedBy, renderPreview, onUploadBlockingChange }: Props) {
    const fileInput = useRef<HTMLInputElement>(null);
    const uploadRef = useRef<(files: File[]) => void>(() => {});
    const root = useRef<HTMLDivElement>(null);
    const latest = useRef({ value, onChange, disabled, mode });
    latest.current = { value, onChange, disabled, mode };
    const emitted = useRef(value);
    const [slash, setSlash] = useState<Menu | null>(null);
    const [selected, setSelected] = useState(0);
    const [addressMode, setAddressMode] = useState<'link' | 'image' | null>(null);
    const [url, setURL] = useState('');
    const [urlError, setURLError] = useState('');
    const dismissed = useRef('');
    const choices = slash ? markdownCommands.filter(c => `${c.label} ${c.search}`.toLowerCase().includes(slash.query.toLowerCase())) : [];
    const current = useRef({ slash, selected, choices });
    current.current = { slash, selected, choices };
    const closeSlash = () => {
        const state = current.current.slash;
        dismissed.current = state ? `${state.from}:${state.to}:${state.query}` : '';
        setSlash(null);
    };
    const updateSlash = (editor: Editor) => {
        const next = latest.current.mode === 'edit' && editor.isFocused ? getSlashState(editor) : null;
        if (!next) { setSlash(null); dismissed.current = ''; return; }
        if (`${next.from}:${next.to}:${next.query}` === dismissed.current) return;
        if (next.query !== current.current.slash?.query) setSelected(0);
        const coords = editor.view.coordsAtPos(next.to);
        const bounds = root.current?.getBoundingClientRect();
        if (!bounds) return;
        const below = window.innerHeight - coords.bottom - 12;
        const above = coords.top - 12;
        const openAbove = below < 220 && above > below;
        const count = markdownCommands.filter(c => `${c.label} ${c.search}`.toLowerCase().includes(next.query.toLowerCase())).length;
        const height = Math.min(Math.max(44, count * 36 + 8), 280, Math.max(80, openAbove ? above : below));
        setSlash({ ...next, height, x: Math.max(8, Math.min(coords.left - bounds.left, bounds.width - 256)), y: (openAbove ? coords.top - height - 4 : coords.bottom + 4) - bounds.top });
    };
    const choose = (editor: Editor, key: MarkdownCommand) => {
        const state = current.current.slash;
        if (!state || !editor.isEditable) return;
        // Deletion and the selected command share the editor's undo history.
        editor.chain().focus().deleteRange({ from: state.from, to: state.to }).run();
        setSlash(null);
        if (key === 'upload') { fileInput.current?.click(); }
        else if (key === 'link' || key === 'image') { setURL(''); setURLError(''); setAddressMode(key); }
        else runMarkdownCommand(editor, key);
    };
    const chooseRef = useRef(choose); chooseRef.current = choose;
    const extensions = useMemo(() => [
        StarterKit.configure({ link: { openOnClick: false, protocols: ['http', 'https'], isAllowedUri: url => !!safeURL(url) } }),
        Markdown, UploadPlaceholder, TableKit.configure({ table: { resizable: false } }),
        TaskList, TaskItem.configure({ nested: true, a11y: { checkboxLabel: node => `待办：${node.textContent || '空待办'}` } }),
        SafeImage.configure({ allowBase64: false }),
        Placeholder.configure({ placeholder: '请输入公告正文，输入 / 快速插入内容' }),
    ], []);
    const editor = useEditor({
        extensions, content: value, contentType: 'markdown', editable: !disabled,
        immediatelyRender: true, shouldRerenderOnTransaction: false,
        onUpdate: ({ editor }) => {
            const markdown = editor.getMarkdown();
            emitted.current = markdown;
            latest.current.onChange(markdown);
            updateSlash(editor);
        },
        onSelectionUpdate: ({ editor }) => updateSlash(editor),
        onFocus: ({ editor }) => updateSlash(editor),
        onBlur: () => setSlash(null),
        editorProps: {
            attributes: { id, role: 'textbox', 'aria-label': '公告正文', 'aria-required': 'true', 'aria-multiline': 'true' },
            handlePaste: (_view, event) => {
                if (!editor?.isEditable) return false;
                const files = Array.from(event.clipboardData?.files ?? []);
                if (files.length) { uploadRef.current(files); return true; }
                if (editor.isActive('codeBlock') || event.clipboardData?.getData('text/html')) return false;
                const text = event.clipboardData?.getData('text/plain') ?? '';
                if (!/(^ {0,3}(#{1,6} |[-*+] |\d+\. |> |```|\|)|\*\*|!\[|\]\(https?:)/m.test(text)) return false;
                editor.commands.insertContent(text, { contentType: 'markdown' });
                return true;
            },
            handleDrop: (view, event, moved) => {
                if (moved || !editor?.isEditable || !event.dataTransfer?.files.length) return false;
                const position = view.posAtCoords({ left: event.clientX, top: event.clientY });
                if (position) editor.commands.setTextSelection(position.pos);
                uploadRef.current(Array.from(event.dataTransfer.files)); return true;
            },
            handleKeyDown: (_view, event) => {
                if (event.isComposing || _view.composing || !current.current.slash) return false;
                if (event.key === 'Escape') { closeSlash(); return true; }
                const list = current.current.choices;
                if (!list.length) return false;
                if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                    setSelected((current.current.selected + (event.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length);
                    return true;
                }
                if (event.key === 'Enter') { chooseRef.current(editor!, list[current.current.selected % list.length].key); return true; }
                return false;
            },
        },
    });
    const uploads = useImageUploads(editor, onUploadBlockingChange);
    uploadRef.current = uploads.add;
    const uploadBlocking = uploads.active.length > 0;
    useEffect(() => {
        if (!editor) return;
        editor.setEditable(!disabled, false);
        if (disabled || mode !== 'edit') setSlash(null);
        editor.setOptions({ editorProps: { ...editor.options.editorProps, attributes: {
            id: mode === 'edit' ? id : `${id}-visual`, role: 'textbox', 'aria-label': '公告正文', 'aria-required': 'true', 'aria-multiline': 'true',
            'aria-invalid': String(invalid), 'aria-describedby': describedBy ?? '',
            'aria-controls': slash ? `${id}-commands` : '',
            'aria-activedescendant': slash && choices.length ? `${id}-command-${choices[selected % choices.length].key}` : '',
        } } });
    }, [editor, disabled, mode, id, invalid, describedBy, slash, selected]);
    useEffect(() => {
        if (!editor || value === emitted.current) return;
        editor.commands.setContent(value, { emitUpdate: false, contentType: 'markdown' });
        emitted.current = value;
    }, [editor, value]);
    useEffect(() => {
        const close = () => setSlash(null);
        window.addEventListener('resize', close);
        // Avoid a stale menu floating over another field when the page scrolls.
        const scroll = (event: Event) => { if (!(event.target instanceof Element) || !event.target.closest('.markdown-slash-menu')) close(); };
        window.addEventListener('scroll', scroll, true);
        return () => { window.removeEventListener('resize', close); window.removeEventListener('scroll', scroll, true); };
    }, []);
    useEffect(() => {
        root.current?.querySelector(`[data-command-index="${selected}"]`)?.scrollIntoView({ block: 'nearest' });
    }, [selected]);

    return <>
        <Tabs value={mode} onValueChange={onModeChange} className="console-markdown-editor" data-invalid={invalid || undefined} data-disabled={disabled || undefined}>
            <div className="markdown-editor-heading"><label htmlFor={mode === 'source' ? `${id}-source` : id} className="field-label mb-0">公告正文<RequiredMark /></label><TabsList aria-label="正文编辑模式"><TabsTrigger value="edit">编辑</TabsTrigger><TabsTrigger value="source" disabled={uploadBlocking}>源码</TabsTrigger><TabsTrigger value="preview" disabled={uploadBlocking}>预览</TabsTrigger></TabsList></div>
            <TabsContent value="edit" forceMount hidden={mode !== 'edit'}>
                <div ref={root} className="markdown-visual-editor">
                    <EditorContent editor={editor} />
                    {editor && mode === 'edit' && !disabled && <SelectionToolbar editor={editor} onLink={() => { setURL(editor.getAttributes('link').href || ''); setURLError(''); setAddressMode('link'); }} />}
                    {slash && !disabled && <div className="markdown-slash-menu" style={{ left: slash.x, top: slash.y, height: slash.height }}>
                        <ScrollArea label="编辑命令滚动区域" className="h-full">
                            <div id={`${id}-commands`} role="listbox" aria-label="编辑命令">
                                {choices.length ? choices.map((command, index) => <Button key={command.key} id={`${id}-command-${command.key}`} variant="subtle" tabIndex={-1} role="option" aria-selected={index === selected} data-command-index={index} onMouseDown={event => event.preventDefault()} onClick={() => editor && choose(editor, command.key)}>
                                    <command.icon aria-hidden="true" /><span>{command.label}</span>
                                </Button>) : <p className="muted-text p-3" role="status">无匹配命令</p>}
                            </div>
                        </ScrollArea>
                    </div>}
                </div>
            </TabsContent>
            <TabsContent value="source"><Textarea aria-required="true" id={`${id}-source`} aria-label="公告 Markdown 源码" aria-invalid={invalid} aria-describedby={describedBy} disabled={disabled} className="markdown-source-editor" value={value} onChange={event => onChange(event.target.value)} placeholder="支持 Markdown：标题、列表、链接和表格…" /></TabsContent>
            <TabsContent value="preview"><div className="markdown-editor-preview">{value.trim() ? renderPreview(value) : <p className="muted-text">填写正文后可在这里预览。</p>}</div></TabsContent>
            <Input ref={fileInput} type="file" accept={IMAGE_ACCEPT} multiple hidden aria-label="上传公告图片" onChange={event => { uploads.add(Array.from(event.target.files ?? [])); event.target.value = ''; }} />
            {uploads.message && <p role="alert" className="markdown-upload-feedback text-destructive">{uploads.message}</p>}
            {uploads.active.map(job => <div className="markdown-upload-feedback" key={job.id}>
                <span className="min-w-0 break-words" role={job.status === 'error' ? 'alert' : 'status'}>{job.file.name} · {job.status === 'error' ? job.error : '上传中…'}</span>
                <div className="flex gap-1">{job.status === 'error' && <Button size="sm" variant="secondary" onClick={() => uploads.retry(job)}>重试</Button>}<Button size="sm" variant="subtle" onClick={() => uploads.remove(job)}>移除</Button></div>
            </div>)}
            <div className="markdown-editor-caption"><span className="inline-flex items-center gap-2">{mode === 'edit' && <Button size="sm" variant="subtle" disabled={disabled} onClick={() => fileInput.current?.click()}><IconUpload aria-hidden="true" />上传图片</Button>}{mode === 'source' ? 'Markdown 源码' : '输入 / 插入内容，也可粘贴或拖入图片'}</span><span>{Array.from(value).length.toLocaleString()} / 50,000 字符</span></div>
        </Tabs>
        <Dialog open={!!addressMode} onOpenChange={open => { if (!open) setAddressMode(null); }} title={addressMode === 'image' ? '插入图片链接' : '插入链接'}>
            <label className="field-label" htmlFor={`${id}-url`}>{addressMode === 'image' ? '图片地址' : '链接地址'}<RequiredMark /></label>
            <Input aria-required="true" id={`${id}-url`} value={url} onChange={event => { setURL(event.target.value); setURLError(''); }} placeholder="https://" aria-invalid={!!urlError} />
            {urlError && <p role="alert" className="mt-2 text-destructive text-caption">{urlError}</p>}
            <div className="flex justify-end gap-2 mt-4">{addressMode === 'link' && editor?.isActive('link') && <Button variant="subtle" onClick={() => { editor.chain().focus().extendMarkRange('link').unsetLink().run(); setAddressMode(null); }}>移除链接</Button>}<Button variant="secondary" onClick={() => setAddressMode(null)}>取消</Button><Button onClick={() => {
                const href = safeURL(url);
                if (!href) { setURLError('请输入有效的 http:// 或 https:// 链接'); return; }
                if (addressMode === 'image') editor?.chain().focus().setImage({ src: href }).run();
                else if (editor && !editor.state.selection.empty) editor.chain().focus().setLink({ href }).run();
                else if (editor?.isActive('link')) editor.chain().focus().extendMarkRange('link').setLink({ href }).run();
                else editor?.chain().focus().insertContent({ type: 'text', text: href, marks: [{ type: 'link', attrs: { href } }] }).run();
                setAddressMode(null);
            }}>插入</Button></div>
        </Dialog>
    </>;
}
