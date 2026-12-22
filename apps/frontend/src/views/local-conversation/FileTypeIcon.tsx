import type { ReactNode } from 'react';

export function fileIconKind(path: string) {
    const name = path.split('/').pop()?.toLowerCase() || '';
    const ext = name.split('.').pop();
    if (name === 'dockerfile' || name.startsWith('docker-compose.') || name === '.dockerignore') return 'docker';
    if (name.startsWith('.gitlab') || /^(pnpm-lock|pnpm-workspace)\./.test(name)) return 'yaml';
    if (['.gitignore', '.gitattributes', '.gitmodules'].includes(name)) return 'git';
    if (ext === 'pdf') return 'pdf';
    if (ext === 'doc' || ext === 'docx') return 'word';
    if (['xls', 'xlsx', 'csv'].includes(ext || '')) return 'spreadsheet';
    if (ext === 'ppt' || ext === 'pptx') return 'presentation';
    if (ext === 'txt') return 'text';
    if (ext === 'tsx' || ext === 'jsx') return 'react';
    if (ext === 'ts') return 'ts';
    if (ext === 'js' || ext === 'mjs' || ext === 'cjs') return 'js';
    if (ext === 'go') return 'go';
    if (ext === 'json' || ext === 'jsonc') return 'json';
    if (ext === 'html' || ext === 'htm') return 'html';
    if (ext === 'md' || ext === 'mdx') return 'markdown';
    if (ext === 'yaml' || ext === 'yml') return 'yaml';
    if (ext === 'sh' || ext === 'bash' || ext === 'zsh') return 'shell';
    return 'file';
}

export function FileTypeIcon({ path = '', folder = false, stacked = false }: { path?: string; folder?: boolean; stacked?: boolean }) {
    const kind = folder ? 'folder' : fileIconKind(path);
    const letters = (value: string): ReactNode => <text x="12" y="16" textAnchor="middle" fontSize={value.length > 1 ? 10 : 13} fontWeight="700" fontFamily="ui-monospace,monospace" fill="currentColor" stroke="none">{value}</text>;
    const shapes: Record<string, ReactNode> = {
        folder: <>{stacked && <path d="M7 3h5l2 2h6a2 2 0 0 1 2 2v10" />}<path d="M3 7h5l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V9a2 2 0 0 1 1-2Z" /></>,
        react: <><circle cx="12" cy="12" r="1.7" fill="currentColor" stroke="none" />{[0, 60, 120].map((rotation) => <ellipse key={rotation} cx="12" cy="12" rx="10" ry="4" transform={`rotate(${rotation} 12 12)`} />)}</>,
        json: <path d="M8 3H6a2 2 0 0 0-2 2v4l-2 3 2 3v4a2 2 0 0 0 2 2h2m8-18h2a2 2 0 0 1 2 2v4l2 3-2 3v4a2 2 0 0 1-2 2h-2" />,
        html: <><path d="m8 6-6 6 6 6m8-12 6 6-6 6m-3-15-2 18" /></>,
        markdown: <><path d="M2 18V6l5 6 5-6v12m5-12v12m-3-3 3 3 3-3" strokeWidth="2.5" /></>,
        git: <><rect x="4" y="4" width="16" height="16" rx="2" transform="rotate(45 12 12)" /><path d="m8 5 8 8m-5-5v10" /><circle cx="11" cy="8" r="1.5" /><circle cx="11" cy="18" r="1.5" /><circle cx="16" cy="13" r="1.5" /></>,
        yaml: <><rect x="2" y="2" width="10" height="8" rx="2" /><rect x="12" y="14" width="10" height="8" rx="2" /><path d="M7 10v7h5" /></>,
        shell: <><rect x="2" y="2" width="20" height="20" rx="6" opacity=".15" fill="currentColor" stroke="none" />{letters('$_')}</>,
        docker: <><path d="M2 12h16l3-3 1 3-3 3c-2 6-13 7-17 0Z" fill="currentColor" stroke="none" />{[[4,8],[8,8],[12,8],[8,4],[12,4],[12,0]].map(([x,y]) => <rect key={`${x}-${y}`} x={x} y={y+1} width="3" height="3" fill="currentColor" stroke="none" />)}</>,
        pdf: letters('PDF'), word: letters('W'), spreadsheet: letters('X'), presentation: letters('P'), text: letters('TXT'),
        go: letters('GO'), ts: letters('TS'), js: letters('JS'),
        file: <><path d="M5 2h9l5 5v15H5Z" fill="currentColor" opacity=".3" stroke="none" /><path d="M14 2v6h5" /></>,
    };
    return <svg className={`cli-file-icon icon-${kind}`} data-file-icon={kind} width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{shapes[kind]}</svg>;
}
