import { useEffect, useMemo, useState } from 'react';
import type { BundledLanguage } from 'shiki';
import './splitDiff.css';

type Line = { number: number; text: string; changed: boolean };
export type DiffRow = { left?: Line; right?: Line; omitted?: number };

// Consume hunk coordinates, not patch metadata: line numbers belong to each revision.
export function splitPatch(patch: string, added = false): DiffRow[] {
    const rows: DiffRow[] = [];
    let oldLine = 1, newLine = 1, inHunk = added;
    let removed: Line[] = [], inserted: Line[] = [];
    const flush = () => {
        for (let i = 0; i < Math.max(removed.length, inserted.length); i++) rows.push({ left: removed[i], right: inserted[i] });
        removed = []; inserted = [];
    };
    for (const raw of patch.split('\n')) {
        const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(raw);
        if (hunk) {
            flush();
            const omitted = Math.min(Number(hunk[1]) - oldLine, Number(hunk[2]) - newLine);
            if (omitted > 0) rows.push({ omitted });
            oldLine = Number(hunk[1]); newLine = Number(hunk[2]); inHunk = true;
        } else if (inHunk && raw.startsWith('-')) {
            removed.push({ number: oldLine++, text: raw.slice(1), changed: true });
        } else if (inHunk && raw.startsWith('+')) {
            inserted.push({ number: newLine++, text: raw.slice(1), changed: true });
        } else if (inHunk && raw.startsWith(' ')) {
            flush(); rows.push({ left: { number: oldLine++, text: raw.slice(1), changed: false }, right: { number: newLine++, text: raw.slice(1), changed: false } });
        }
    }
    flush();
    return rows;
}

const languages: Record<string, BundledLanguage> = { go: 'go', html: 'html', htm: 'html', json: 'json', md: 'markdown', ts: 'typescript', tsx: 'tsx', js: 'javascript', jsx: 'jsx', py: 'python', rs: 'rust', css: 'css', scss: 'scss', yaml: 'yaml', yml: 'yaml', sql: 'sql', sh: 'bash', xml: 'xml', toml: 'toml', java: 'java', c: 'c', cpp: 'cpp' };
type Tokens = { content: string; color?: string }[][];

export function SplitDiff({ patch, path, added = false }: { patch: string; path: string; added?: boolean }) {
    const rows = useMemo(() => splitPatch(patch, added), [patch, added]);
    const [page, setPage] = useState(0);
    const [tokens, setTokens] = useState<{ left: Tokens; right: Tokens }>();
    const [theme, setTheme] = useState(document.documentElement.dataset.theme);
    const visible = rows.slice(page * 500, (page + 1) * 500);
    const left = visible.map((row) => row.left?.text ?? '').join('\n');
    const right = visible.map((row) => row.right?.text ?? '').join('\n');
    const language = languages[path.split('.').pop()?.toLowerCase() ?? ''];
    useEffect(() => { setPage(0); }, [patch, path]);
    useEffect(() => {
        const observer = new MutationObserver(() => setTheme(document.documentElement.dataset.theme));
        observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
        return () => observer.disconnect();
    }, []);
    useEffect(() => {
        let disposed = false; setTokens(undefined);
        if (language && left.length + right.length <= 100000) {
            void import('shiki').then(async ({ codeToTokens }) => {
                const options = { lang: language, theme: theme === 'dark' ? 'github-dark-default' : 'github-light-default' };
                const [a, b] = await Promise.all([codeToTokens(left, options), codeToTokens(right, options)]);
                if (!disposed) setTokens({ left: a.tokens, right: b.tokens });
            }).catch(() => {});
        }
        return () => { disposed = true; };
    }, [left, right, language, theme]);
    if (!rows.length) return <p>此文件没有可展示的文本差异（可能仅文件属性或二进制内容发生变化）。</p>;
    return <>
        {rows.length > 500 && <div className="cli-diff-pagination"><button disabled={!page} onClick={() => setPage(page - 1)}>上一页</button>{page + 1} / {Math.ceil(rows.length / 500)}<button disabled={(page + 1) * 500 >= rows.length} onClick={() => setPage(page + 1)}>下一页</button></div>}
        <div className="cli-split-diff" role="region" aria-label={`${path} 左右差异`}>
            {(['left', 'right'] as const).map((side) => <div key={side} className={`cli-diff-side ${side}`} role="region" aria-label={side === 'left' ? '旧代码' : '新代码'} tabIndex={0}>
                {visible.map((row, i) => {
                    const line = row[side];
                    return row.omitted ? <div key={i} className="cli-diff-gap">省略 {row.omitted} 行未改动代码</div> : <div key={i} className={`cli-diff-line${!line ? ' missing' : line.changed ? ' changed' : ''}`}>
                        <span className="cli-diff-number" aria-hidden>{line?.number}</span><code>{tokens?.[side][i] && line ? tokens[side][i].map((token, n) => <span key={n} style={{ color: token.color }}>{token.content}</span>) : line?.text || '\u200b'}</code>
                    </div>;
                })}
            </div>)}
        </div>
    </>;
}
