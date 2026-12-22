import { ConversationMarkdown } from './ConversationMarkdown';
import { ExecutionResourceLoading } from './ExecutionResourceLoading';
import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import type { BundledLanguage } from 'shiki';
import { InlineLoading } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { localGet, type FileEntry, type Workspace } from './api';
import type { FileTarget } from './fileLinks';
import './sourceFiles.css';
import { FileTypeIcon } from './FileTypeIcon';
import { ResizableFileTree } from './ResizableFileTree';

export type FileRequest = FileTarget & { requestID: number };
const errorText = (error: unknown) => {
    if (error instanceof TypeError) return '无法读取本地文件，请检查 Gateway 连接。';
    const code = error instanceof Error ? error.message : '';
    return ({ file_unavailable: '文件不存在或无法读取', path_outside_workspace: '文件不在工作目录内', not_utf8_text: '仅支持 UTF-8 文本文件', not_regular_file: '只能读取普通文件', file_too_large: '文件超过 2 MiB 限制' } as Record<string, string>)[code] || `无法读取本地文件，请检查 Gateway 连接。${code}`;
};
const languages: Record<string, BundledLanguage> = { go: 'go', html: 'html', htm: 'html', json: 'json', md: 'markdown', ts: 'typescript', tsx: 'tsx', js: 'javascript', jsx: 'jsx', py: 'python', rs: 'rust', css: 'css', scss: 'scss', yaml: 'yaml', yml: 'yaml', sql: 'sql', sh: 'bash', xml: 'xml', toml: 'toml', java: 'java', c: 'c', cpp: 'cpp' };

export function SourceCode({ path, content, line }: { path: string; content: string; line?: number }) {
    const [page, setPage] = useState(0);
    const [theme, setTheme] = useState(document.documentElement.dataset.theme);
    const [tokens, setTokens] = useState<{ content: string; color?: string }[][]>();
    const lines = content.split('\n');
    const count = Math.ceil(lines.length / 500);
    const language: BundledLanguage | 'text' = (languages[path.split('.').pop()?.toLowerCase() ?? ''] as BundledLanguage | undefined) ?? 'text';
    const start = page * 500;
    const visible = lines.slice(start, start + 500);
    const chunk = visible.join('\n');
    useEffect(() => {
        const observer = new MutationObserver(() => setTheme(document.documentElement.dataset.theme));
        observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
        return () => observer.disconnect();
    }, []);
    useEffect(() => { setPage(Math.floor((Math.min(line || 1, lines.length) - 1) / 500)); }, [path, line, content]);
    useEffect(() => {
        let disposed = false;
        setTokens(undefined);
        if (chunk.length <= 100000 && language !== 'text') {
            void import('shiki').then(({ codeToTokens }) => codeToTokens(chunk, { lang: language, theme: theme === 'dark' ? 'github-dark-default' : 'github-light-default' }))
                .then((result) => { if (!disposed) setTokens(result.tokens); }).catch(() => {});
        }
        return () => { disposed = true; };
    }, [chunk, language, theme]);
    const selectedLine = useRef<HTMLDivElement>(null);
    useEffect(() => { selectedLine.current?.scrollIntoView?.({ block: 'center' }); }, [line, page, tokens]);
    return <>
        <div className="cli-source-meta"><span>{language} · {lines.length} 行 · 当前磁盘内容 · 只读</span>{count > 1 && <span><button disabled={!page} onClick={() => setPage(page - 1)}>上一页</button>{page + 1} / {count}<button disabled={page + 1 >= count} onClick={() => setPage(page + 1)}>下一页</button></span>}</div>
        {chunk.length > 100000 && <p className="cli-source-meta">当前页内容较大，以纯文本显示。</p>}
        <div className="cli-source-code" role="region" aria-label={`${path} 源代码`} tabIndex={0}>
            {visible.map((text, index) => <div key={start + index} className={`cli-source-line${line === start + index + 1 ? ' selected' : ''}`} ref={line === start + index + 1 ? selectedLine : undefined}>
                <span className="cli-source-number" aria-hidden>{start + index + 1}</span><code>{tokens?.[index] ? tokens[index].map((token, i) => <span key={i} style={{ color: token.color }}>{token.content}</span>) : text}{text === '' ? '\u200b' : ''}</code>
            </div>)}
        </div>
    </>;
}

export function SourceFilePanel({ workspace, request, onClose, hideClose = false, toolbar, documentPreview = false }: { documentPreview?: boolean; workspace: Workspace; request?: FileRequest; onClose: () => void; hideClose?: boolean; toolbar?: HTMLElement | null }) {
    const [tabs, setTabs] = useState<FileTarget[]>([]);
    const [active, setActive] = useState<FileTarget>();
    const [loaded, setLoaded] = useState<{ path: string; content: string }>();
    const content = loaded?.path === active?.path ? loaded?.content : undefined;
    const [error, setError] = useState('');
    const [retry, setRetry] = useState(0);
    const [treeOpen, setTreeOpen] = useState(true);
    const [filter, setFilter] = useState('');
    const open = (target: FileTarget) => {
        setTabs((items) => items.some((item) => item.path === target.path) ? items.map((item) => item.path === target.path ? target : item) : [...items, target]);
        setActive(target);
    };
    useEffect(() => { if (request) open(request); }, [request]);
    useEffect(() => {
        setLoaded(undefined); setError('');
        if (!active) return;
        let disposed = false;
        void localGet<{ content: string }>(`/files/content?${new URLSearchParams({ workspace_ref: workspace.workspace_ref, path: active.path })}`)
            .then((data) => { if (!disposed) setLoaded({ path: active.path, content: data.content }); })
            .catch((e) => { if (!disposed) setError(errorText(e)); });
        return () => { disposed = true; };
    }, [active?.path, workspace.workspace_ref, retry]);
    const controls = <><button className="cli-tree-toggle" title="切换文件目录" aria-label="切换文件目录" aria-expanded={treeOpen} onClick={() => setTreeOpen(!treeOpen)}><FileTypeIcon folder stacked /></button>{!hideClose && <button aria-label="关闭文件面板" onClick={onClose}>×</button>}</>;
    return <aside className={`cli-source-panel${documentPreview ? ' cli-document-preview' : ''}`} aria-label="本地文件查看器">
        {!documentPreview && toolbar && createPortal(controls, toolbar)}
        {!documentPreview && (tabs.length > 0 || !toolbar) && <header className="cli-source-tabs">{tabs.length > 0 && <div role="tablist" aria-label="已打开文件">{tabs.map((tab) => <div className="cli-source-tab" key={tab.path}>
            <button role="tab" aria-selected={active?.path === tab.path} title={tab.path} onClick={() => setActive(tab)}><FileTypeIcon path={tab.path} /><span>{tab.path.split('/').pop()}</span></button>
            <button aria-label={`关闭 ${tab.path}`} onClick={() => { const rest = tabs.filter((item) => item.path !== tab.path); setTabs(rest); if (active?.path === tab.path) setActive(rest[rest.length - 1]); }}>×</button>
        </div>)}</div>}{!toolbar && controls}</header>}
        {active && <div className="cli-source-breadcrumb" title={`${workspace.path}/${active.path}`}>{workspace.display_name}{` / ${active.path.split('/').join(' / ')}`}</div>}
        <div className="cli-source-body"><div className="cli-source-view">
            {!active ? <EmptyState variant="compact" className="cli-resource-empty" label="选择文件查看源码" /> : error ? <p role="alert">{error}<button onClick={() => setRetry(retry + 1)}>重试</button></p> : content === undefined ? <InlineLoading /> : documentPreview && /\.(md|markdown)$/i.test(active.path) ? <div className="cli-document-preview-content"><ConversationMarkdown>{content}</ConversationMarkdown></div> : <SourceCode path={active.path} content={content} line={active.line} />}
        </div>{!documentPreview && <ResizableFileTree open={treeOpen}><nav className="cli-source-tree" aria-label="工作目录文件"><strong title={workspace.path}>{workspace.display_name}</strong><input aria-label="搜索工作目录文件" placeholder="搜索文件名或相对路径…" value={filter} onChange={(e) => setFilter(e.target.value)} /><div hidden={!!filter.trim()}><Directory workspaceRef={workspace.workspace_ref} path="" filter="" onFile={(entry) => open({ path: entry.path })} /></div>{filter.trim() && <FileSearchResults workspaceRef={workspace.workspace_ref} query={filter.trim()} onFile={(entry) => open({ path: entry.path })} />}</nav></ResizableFileTree>}</div>
    </aside>;
}

function Directory({ workspaceRef, path, filter, onFile }: { workspaceRef: string; path: string; filter: string; onFile: (entry: FileEntry) => void }) {
    const [entries, setEntries] = useState<FileEntry[]>();
    const [expanded, setExpanded] = useState<Record<string, boolean>>({});
    const [error, setError] = useState('');
    const [truncated, setTruncated] = useState(false);
    const [retry, setRetry] = useState(0);
    useEffect(() => {
        let disposed = false;
        setError(''); setEntries(undefined);
        void localGet<{ entries: FileEntry[]; truncated: boolean }>(`/files?${new URLSearchParams({ workspace_ref: workspaceRef, path })}`)
            .then((data) => { if (!disposed) { setEntries(data.entries.sort((a, b) => a.type === b.type ? a.name.localeCompare(b.name) : a.type === 'directory' ? -1 : 1)); setTruncated(data.truncated); } })
            .catch((e) => { if (!disposed) setError(errorText(e)); });
        return () => { disposed = true; };
    }, [workspaceRef, path, retry]);
    if (error) return <p role="alert">{error}<button onClick={() => setRetry(retry + 1)}>重试目录</button></p>;
    if (!entries) return <ExecutionResourceLoading nested={!!path} label={path ? `正在加载子目录 ${path}` : '正在加载文件目录'} />;
    const shown = entries.filter((entry) => entry.type === 'directory' || entry.name.toLowerCase().includes(filter.toLowerCase()));
    return <ul className={!path && !shown.length ? 'cli-directory-empty' : undefined}>{shown.map((entry) => <li key={entry.path}><button title={entry.path} aria-expanded={entry.type === 'directory' ? !!expanded[entry.path] : undefined} onClick={() => entry.type === 'directory' ? setExpanded((items) => ({ ...items, [entry.path]: !items[entry.path] })) : onFile(entry)}><span className="cli-directory-chevron" aria-hidden>{entry.type === 'directory' ? expanded[entry.path] ? '⌄' : '›' : ''}</span><FileTypeIcon path={entry.name} folder={entry.type === 'directory'} /><span className="cli-file-name">{entry.name}</span></button>{expanded[entry.path] && <Directory workspaceRef={workspaceRef} path={entry.path} filter={filter} onFile={onFile} />}</li>)}{!shown.length && <li><EmptyState variant="compact" /></li>}{truncated && <li>仅显示前 500 项</li>}</ul>;
}

function FileSearchResults({ workspaceRef, query, onFile }: { workspaceRef: string; query: string; onFile: (entry: FileEntry) => void }) {
    const [result, setResult] = useState<{ key: string; entries?: FileEntry[]; truncated?: boolean; error?: string }>();
    const [retry, setRetry] = useState(0);
    const key = JSON.stringify([workspaceRef, query, retry]);
    useEffect(() => {
        let disposed = false;
        const timer = setTimeout(() => {
            void localGet<{ entries: FileEntry[]; truncated: boolean }>(`/files/search?${new URLSearchParams({ workspace_ref: workspaceRef, q: query })}`)
                .then((data) => { if (!disposed) setResult({ key, ...data }); })
                .catch(() => { if (!disposed) setResult({ key, error: '搜索失败，请检查 Gateway 连接及版本后重试。' }); });
        }, 250);
        return () => { disposed = true; clearTimeout(timer); };
    }, [workspaceRef, query, key]);
    if (result?.key !== key) return <InlineLoading />;
    if (result.error) return <p role="alert">{result.error}<button onClick={() => setRetry((value) => value + 1)}>重试搜索</button></p>;
    return <ul aria-label="文件搜索结果">
        <SearchResultTree key={key} entries={result.entries ?? []} onFile={onFile} />
        {!result.entries?.length && <li><EmptyState variant="compact" label="未找到匹配文件" /></li>}
        {result.truncated && <li>仅展示部分结果，部分目录未完成扫描，请缩小搜索范围。</li>}
    </ul>;
}

type SearchTreeNode = { name: string; path: string; entry?: FileEntry; children: Map<string, SearchTreeNode> };

function SearchResultTree({ entries, onFile }: { entries: FileEntry[]; onFile: (entry: FileEntry) => void }) {
    const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
    const roots = new Map<string, SearchTreeNode>();
    for (const entry of entries) {
        let siblings = roots;
        const parts = entry.path.split('/');
        parts.forEach((name, index) => {
            const path = parts.slice(0, index + 1).join('/');
            let node = siblings.get(name);
            if (!node) {
                node = { name, path, children: new Map() };
                siblings.set(name, node);
            }
            if (index === parts.length - 1) node.entry = entry;
            siblings = node.children;
        });
    }
    const renderNodes = (nodes: Map<string, SearchTreeNode>): React.ReactNode =>
        [...nodes.values()].sort((a, b) => Number(!!a.entry) - Number(!!b.entry) || a.name.localeCompare(b.name)).map((node) => {
            const folder = !node.entry;
            const expanded = !collapsed[node.path];
            return <li key={node.path}>
                <button title={node.path} aria-label={node.path} aria-expanded={folder ? expanded : undefined} onClick={() => {
                    if (node.entry) onFile(node.entry);
                    else setCollapsed((previous) => ({ ...previous, [node.path]: !previous[node.path] }));
                }}>
                    <span className="cli-directory-chevron" aria-hidden>{folder ? expanded ? '⌄' : '›' : ''}</span>
                    <FileTypeIcon path={node.name} folder={folder} /><span className="cli-file-name">{node.name}</span>
                </button>
                {folder && expanded && <ul>{renderNodes(node.children)}</ul>}
            </li>;
        });
    return <>{renderNodes(roots)}</>;
}
