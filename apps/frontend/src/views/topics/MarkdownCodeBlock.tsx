import { memo, useEffect, useState } from 'react';
import { Check } from 'lucide-react';
import './MarkdownCodeBlock.css';

/** Figma 5121-454440 icon_copy */
function CodeCopyIcon({ className }: { className?: string }) {
    return (
        <svg aria-hidden className={className} fill="none" viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg">
            <path
                d="M8.60026 2.66667C8.75939 2.66667 8.91222 2.72993 9.02474 2.84245C9.13726 2.95497 9.20052 3.1078 9.20052 3.26693V11.2669C9.20052 11.5983 8.93163 11.8672 8.60026 11.8672H0.60026C0.26889 11.8672 1.21372e-08 11.5983 0 11.2669V3.26693C3.5283e-06 2.93556 0.268892 2.66667 0.60026 2.66667H8.60026ZM1.20052 10.6667H8V3.86719H1.20052V10.6667ZM11.2669 0C11.4261 6.6484e-08 11.5789 0.0632598 11.6914 0.175781C11.8039 0.288303 11.8672 0.441131 11.8672 0.60026V8.60026H10.6667V1.20052H3.26693V0H11.2669Z"
                fill="currentColor"
                transform="translate(2.067 2.067)"
            />
        </svg>
    );
}

// 代码块：shiki 语法高亮（github 主题）+ 语言标签 + 复制按钮（移植 Pilot MarkdownCodeBlock）。
type Token = { content: string; color?: string };

const LANG_ALIASES: Record<string, string> = {
    js: 'javascript',
    ts: 'typescript',
    tsx: 'tsx',
    jsx: 'jsx',
    sh: 'bash',
    zsh: 'bash',
    yml: 'yaml',
    dockerfile: 'docker',
};

const normalizeLang = (raw?: string): string => {
    if (!raw) return 'text';
    const lower = raw.toLowerCase();
    return LANG_ALIASES[lower] ?? lower;
};

// 模块级缓存：流式期间同段代码反复出现时跳过 shiki 重算。
const TOKEN_CACHE = new Map<string, Token[][]>();
const CACHE_MAX = 200;
const SHIKI_MAX_CODE_LEN = 8000;

const cacheKey = (code: string, lang: string, theme: string) => `${theme}:${lang}:${code.length}:${code}`;

const putCache = (key: string, tokens: Token[][]) => {
    if (TOKEN_CACHE.size >= CACHE_MAX) {
        const first = TOKEN_CACHE.keys().next().value;
        if (first) TOKEN_CACHE.delete(first);
    }
    TOKEN_CACHE.set(key, tokens);
};

function currentTheme(): string {
    return document.documentElement.dataset.theme === 'dark' ? 'github-dark-default' : 'github-light-default';
}

export interface MarkdownCodeBlockProps {
    code: string;
    lang?: string;
    hideCopy?: boolean;
    /** 只留复制按钮、不显示左侧语言名（动态区代码块，Figma 5121-454385）。 */
    hideLang?: boolean;
    className?: string;
    tokenColor?: string;
}

function MarkdownCodeBlockInner({ code, lang, hideCopy = false, hideLang = false, className, tokenColor }: MarkdownCodeBlockProps) {
    const normalizedLang = normalizeLang(lang);
    const trimmed = code.replace(/\n$/, '');
    const theme = currentTheme();
    const key = cacheKey(trimmed, normalizedLang, theme);
    const [tokens, setTokens] = useState<Token[][] | null>(TOKEN_CACHE.get(key) ?? null);
    const [copied, setCopied] = useState(false);

    useEffect(() => {
        const hit = TOKEN_CACHE.get(key);
        if (hit) { setTokens(hit); return; }
        if (trimmed.length > SHIKI_MAX_CODE_LEN) { setTokens(null); return; }
        let cancelled = false;
        const debounceMs = trimmed.length > 2000 ? 500 : 150;
        const timer = setTimeout(() => {
            void (async () => {
                try {
                    const { codeToTokens } = await import('shiki');
                    const result = await codeToTokens(trimmed, { lang: normalizedLang as never, theme: theme as never });
                    if (cancelled) return;
                    const next = result.tokens.map((line) => line.map((t) => ({ content: t.content, color: t.color })));
                    putCache(key, next);
                    setTokens(next);
                } catch {
                    if (!cancelled) setTokens(null);
                }
            })();
        }, debounceMs);
        return () => { cancelled = true; clearTimeout(timer); };
    }, [trimmed, normalizedLang, theme, key]);

    const handleCopy = async () => {
        try {
            await navigator.clipboard.writeText(trimmed);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
        } catch {
            /* ignore */
        }
    };

    const lines: Token[][] = tokens ?? trimmed.split('\n').map((line) => [{ content: line } as Token]);

    return (
        <div className={`markdown-code-block group relative my-3 w-full min-w-0 overflow-hidden rounded-lg border border-solid border-[color-mix(in_srgb,var(--app-border)_78%,transparent)] bg-[color-mix(in_srgb,var(--app-surface-alt)_82%,var(--app-bg)_18%)] ${className ?? ''}`}>
            {(!hideLang && normalizedLang !== 'text') || !hideCopy ? (
                <div className="markdown-code-block__header flex items-center justify-between border-b [border-bottom-style:solid] border-[color-mix(in_srgb,var(--app-border)_70%,transparent)] bg-[color-mix(in_srgb,var(--app-surface-alt)_70%,transparent)] px-3 py-1.5">
                    {hideLang ? <span /> : <span className="font-mono text-[10px] uppercase tracking-wider text-[var(--app-text-muted)]">{normalizedLang === 'text' ? 'plain' : normalizedLang}</span>}
                    {!hideCopy ? (
                        <button
                            type="button"
                            onClick={(event) => {
                                event.stopPropagation();
                                void handleCopy();
                            }}
                            aria-label={copied ? '已复制' : '复制代码'}
                            className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[10px] text-[var(--app-text-muted)] transition-colors hover:bg-[var(--app-bg)] hover:text-[var(--app-text)]"
                        >
                            {copied
                                ? <><Check size={10} className="text-[var(--app-success,#12b76a)]" /><span className="markdown-code-block__copy-label">已复制</span></>
                                : <><CodeCopyIcon className="size-4" /><span className="markdown-code-block__copy-label">复制</span></>}
                        </button>
                    ) : null}
                </div>
            ) : null}
            <pre className="markdown-code-block__pre">
                <code>
                    {lines.map((line, i) => (
                        <span key={`l${i}`} className="block whitespace-pre">
                            {line.length === 0 ? '\n' : line.map((token, j) => (
                                <span key={`t${j}`} style={tokenColor ? { color: tokenColor } : token.color ? { color: token.color } : undefined}>{token.content}</span>
                            ))}
                        </span>
                    ))}
                </code>
            </pre>
        </div>
    );
}

export const MarkdownCodeBlock = memo(MarkdownCodeBlockInner);
