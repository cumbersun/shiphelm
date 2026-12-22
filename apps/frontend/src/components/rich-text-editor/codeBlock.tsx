import { useEffect, useRef, useState, type ReactNode } from 'react';
import CodeBlock from '@tiptap/extension-code-block';
import { NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, type ReactNodeViewProps } from '@tiptap/react';
import { Plugin, PluginKey } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';
import type { Node as PMNode } from '@tiptap/pm/model';
import { IconCheck, IconChevronDown, IconCopy, IconTrash } from '@/ui/icons';
import { EditorTip } from './EditorTip';
import { CODE_LANGUAGES, cachedCodeTokens, codeLanguageLabel, codeTheme, loadCodeTokens, normalizeCodeLanguage, type CodeToken } from './codeHighlight';

/** 复制按钮：成功后 1.5 秒显示对勾。 */
function CopyButton({ code }: { code: string }) {
    const [copied, setCopied] = useState(false);
    return <EditorTip label={copied ? '已复制' : '复制代码'}><button type="button" className="crte-code-action" aria-label={copied ? '已复制' : '复制代码'}
        onMouseDown={event => event.preventDefault()}
        onClick={event => {
            event.stopPropagation();
            void navigator.clipboard?.writeText(code).then(() => { setCopied(true); window.setTimeout(() => setCopied(false), 1500); }).catch(() => undefined);
        }}>
        {copied ? <IconCheck size={14} stroke={1.8} aria-hidden /> : <IconCopy size={14} stroke={1.7} aria-hidden />}
    </button></EditorTip>;
}

function LanguagePicker({ value, onChange }: { value: string; onChange: (value: string) => void }) {
    const [open, setOpen] = useState(false);
    const root = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!open) return undefined;
        const close = (event: MouseEvent) => { if (!root.current?.contains(event.target as Node)) setOpen(false); };
        document.addEventListener('mousedown', close, true);
        return () => document.removeEventListener('mousedown', close, true);
    }, [open]);
    useEffect(() => {
        if (open) root.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
    }, [open]);
    return <div ref={root} className="crte-code-lang">
        <EditorTip label="切换代码语言" disabled={open}><button type="button" className="crte-code-action crte-code-lang-trigger" aria-haspopup="listbox" aria-expanded={open} aria-label={`代码语言：${codeLanguageLabel(value)}`}
            onMouseDown={event => event.preventDefault()} onClick={() => setOpen(next => !next)}>
            <span>{codeLanguageLabel(value)}</span><IconChevronDown size={12} aria-hidden />
        </button></EditorTip>
        {open ? <div className="crte-code-lang-list" role="listbox" aria-label="选择代码语言"
            onKeyDown={event => { if (event.key === 'Escape') { event.stopPropagation(); setOpen(false); } }}>
            {CODE_LANGUAGES.map(item => <button key={item.value} type="button" role="option" aria-selected={item.value === value}
                onMouseDown={event => event.preventDefault()} onClick={() => { onChange(item.value); setOpen(false); }}>
                <span>{item.label}</span>{item.value === value ? <IconCheck size={14} aria-hidden /> : null}
            </button>)}
        </div> : null}
    </div>;
}

/** 编辑态与只读预览共用的外框：行号、右上角操作条（语言、复制、删除）。 */
function CodeFrame({ code, actions, children }: { code: string; actions: ReactNode; children: ReactNode }) {
    const lines = Math.max(1, code.split('\n').length);
    return <>
        <div className="crte-code-actions" contentEditable={false}>{actions}</div>
        <div className="crte-code-body">
            <div className="crte-code-gutter" aria-hidden contentEditable={false}>
                {Array.from({ length: lines }, (_, index) => <span key={index}>{index + 1}</span>)}
            </div>
            {children}
        </div>
    </>;
}

function CodeBlockNodeView({ node, editor, updateAttributes, deleteNode }: ReactNodeViewProps) {
    const code = node.textContent;
    const language = normalizeCodeLanguage(node.attrs.language as string | null);
    const editable = editor.isEditable;
    return <NodeViewWrapper className="crte-code" data-language={language}>
        <CodeFrame code={code} actions={<>
            {editable ? <LanguagePicker value={language} onChange={value => updateAttributes({ language: value === 'plaintext' ? null : value })} />
                : <span className="crte-code-lang-label">{codeLanguageLabel(language)}</span>}
            <CopyButton code={code} />
            {editable ? <><span className="crte-code-divider" aria-hidden /><EditorTip label="删除代码块"><button type="button" className="crte-code-action" aria-label="删除代码块"
                onMouseDown={event => event.preventDefault()} onClick={() => deleteNode()}><IconTrash size={14} stroke={1.7} aria-hidden /></button></EditorTip></> : null}
        </>}>
            <pre className="crte-code-pre" spellCheck={false}><NodeViewContent<'code'> as="code" /></pre>
        </CodeFrame>
    </NodeViewWrapper>;
}

/** 只读预览：与编辑态同一外框和高亮缓存，只保留语言名与复制。 */
export function CodeBlockPreview({ code, language }: { code: string; language?: string }) {
    const text = code.replace(/\n$/, '');
    const lang = normalizeCodeLanguage(language);
    const [tokens, setTokens] = useState<CodeToken[][] | null>(() => cachedCodeTokens(text, lang));
    useEffect(() => {
        let alive = true;
        setTokens(cachedCodeTokens(text, lang));
        void loadCodeTokens(text, lang).then(next => { if (alive && next) setTokens(next); });
        return () => { alive = false; };
    }, [text, lang]);
    const lines: CodeToken[][] = tokens ?? text.split('\n').map(line => [{ content: line }]);
    return <div className="crte-code" data-language={lang}>
        <CodeFrame code={text} actions={<><span className="crte-code-lang-label">{codeLanguageLabel(lang)}</span><CopyButton code={text} /></>}>
            <pre className="crte-code-pre"><code>{lines.map((line, index) => <span key={index}>{line.map((token, part) => <span key={part} style={token.color ? { color: token.color } : undefined}>{token.content}</span>)}{index < lines.length - 1 ? '\n' : null}</span>)}</code></pre>
        </CodeFrame>
    </div>;
}

const highlightKey = new PluginKey<DecorationSet>('crteCodeHighlight');

function buildDecorations(doc: PMNode, request: (code: string, lang: string) => void): DecorationSet {
    const decorations: Decoration[] = [];
    const theme = codeTheme();
    doc.descendants((node, pos) => {
        if (node.type.name !== 'codeBlock') return true;
        const lang = normalizeCodeLanguage(node.attrs.language as string | null);
        const code = node.textContent;
        if (lang === 'plaintext' || !code) return false;
        const tokens = cachedCodeTokens(code, lang, theme);
        if (!tokens) { request(code, lang); return false; }
        let offset = pos + 1;
        tokens.forEach(line => {
            for (const token of line) {
                if (token.color && token.content) decorations.push(Decoration.inline(offset, offset + token.content.length, { style: `color:${token.color}` }));
                offset += token.content.length;
            }
            offset += 1;
        });
        return false;
    });
    return DecorationSet.create(doc, decorations);
}

export const EditorCodeBlock = CodeBlock.extend({
    addNodeView() {
        return ReactNodeViewRenderer(CodeBlockNodeView);
    },
    addKeyboardShortcuts() {
        return {
            ...this.parent?.(),
            // 代码块内 Tab 插入两个空格，不把焦点移出编辑器。
            Tab: () => this.editor.isActive('codeBlock') && this.editor.commands.insertContent('  '),
        };
    },
    addProseMirrorPlugins() {
        let requestRefresh: (code: string, lang: string) => void = () => undefined;
        return [
            ...(this.parent?.() ?? []),
            new Plugin<DecorationSet>({
                key: highlightKey,
                state: {
                    init: (_, state) => buildDecorations(state.doc, (code, lang) => requestRefresh(code, lang)),
                    apply: (tr, old, _, state) => tr.docChanged || tr.getMeta(highlightKey) ? buildDecorations(state.doc, (code, lang) => requestRefresh(code, lang)) : old.map(tr.mapping, tr.doc),
                },
                props: { decorations: state => highlightKey.getState(state) },
                view: view => {
                    let alive = true;
                    // 每段代码只请求一次高亮；多段完成后合并为下一个宏任务里的一次刷新。
                    // 否则每次重建装饰都会给仍在加载的代码块再挂一个刷新回调，代码块一多回调成倍增长，
                    // 且都在微任务里连续执行，页面会卡死（大文档打开编辑即无响应、无光标）。
                    const requested = new Set<string>();
                    let scheduled = false;
                    const refresh = () => {
                        if (scheduled) return;
                        scheduled = true;
                        window.setTimeout(() => {
                            scheduled = false;
                            if (alive && !view.isDestroyed) view.dispatch(view.state.tr.setMeta(highlightKey, true));
                        }, 0);
                    };
                    requestRefresh = (code, lang) => {
                        const key = `${codeTheme()}:${lang}:${code}`;
                        if (requested.has(key)) return;
                        requested.add(key);
                        void loadCodeTokens(code, lang).then(tokens => { if (alive && tokens) refresh(); });
                    };
                    // 初始文档在插件视图创建前已计算过一次，补发一次刷新以加载高亮。
                    queueMicrotask(() => { if (alive && !view.isDestroyed) view.dispatch(view.state.tr.setMeta(highlightKey, true)); });
                    return { destroy: () => { alive = false; } };
                },
            }),
        ];
    },
}).configure({ defaultLanguage: null, HTMLAttributes: {} });
