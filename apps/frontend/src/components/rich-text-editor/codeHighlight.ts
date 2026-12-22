/** 代码块语言与 shiki 高亮：编辑态装饰与只读预览共用同一份缓存，保证两边配色一致。 */
export const CODE_LANGUAGES = [
    { value: 'plaintext', label: 'Plaintext' },
    { value: 'javascript', label: 'JavaScript' },
    { value: 'typescript', label: 'TypeScript' },
    { value: 'tsx', label: 'TSX' },
    { value: 'jsx', label: 'JSX' },
    { value: 'json', label: 'JSON' },
    { value: 'html', label: 'HTML' },
    { value: 'css', label: 'CSS' },
    { value: 'scss', label: 'SCSS' },
    { value: 'bash', label: 'Bash' },
    { value: 'python', label: 'Python' },
    { value: 'go', label: 'Go' },
    { value: 'java', label: 'Java' },
    { value: 'kotlin', label: 'Kotlin' },
    { value: 'swift', label: 'Swift' },
    { value: 'rust', label: 'Rust' },
    { value: 'c', label: 'C' },
    { value: 'cpp', label: 'C++' },
    { value: 'csharp', label: 'C#' },
    { value: 'php', label: 'PHP' },
    { value: 'ruby', label: 'Ruby' },
    { value: 'sql', label: 'SQL' },
    { value: 'yaml', label: 'YAML' },
    { value: 'xml', label: 'XML' },
    { value: 'markdown', label: 'Markdown' },
    { value: 'docker', label: 'Dockerfile' },
    { value: 'graphql', label: 'GraphQL' },
    { value: 'diff', label: 'Diff' },
] as const;

const ALIASES: Record<string, string> = {
    js: 'javascript', ts: 'typescript', sh: 'bash', shell: 'bash', zsh: 'bash', yml: 'yaml', dockerfile: 'docker',
    py: 'python', 'c++': 'cpp', cs: 'csharp', md: 'markdown', text: 'plaintext', plain: 'plaintext', txt: 'plaintext',
};

export function normalizeCodeLanguage(raw?: string | null): string {
    if (!raw) return 'plaintext';
    const lower = raw.toLowerCase();
    const value = ALIASES[lower] ?? lower;
    return CODE_LANGUAGES.some(item => item.value === value) ? value : 'plaintext';
}

export function codeLanguageLabel(value?: string | null): string {
    const normalized = normalizeCodeLanguage(value);
    return CODE_LANGUAGES.find(item => item.value === normalized)?.label ?? 'Plaintext';
}

export type CodeToken = { content: string; color?: string };

const MAX_CODE_LENGTH = 8000;
const CACHE_MAX = 200;
const cache = new Map<string, CodeToken[][]>();
const pending = new Map<string, Promise<CodeToken[][] | null>>();
let queue: Promise<unknown> = Promise.resolve();

export function codeTheme(): string {
    const dark = document.body.classList.contains('classic-dark') || document.documentElement.dataset.theme === 'dark';
    return dark ? 'github-dark-default' : 'github-light-default';
}

const keyOf = (code: string, lang: string, theme: string) => `${theme}:${lang}:${code}`;

/** 同步读取缓存；未命中返回 null，由调用方决定是否异步加载。 */
export function cachedCodeTokens(code: string, lang: string, theme = codeTheme()): CodeToken[][] | null {
    return cache.get(keyOf(code, normalizeCodeLanguage(lang), theme)) ?? null;
}

export function loadCodeTokens(code: string, lang: string, theme = codeTheme()): Promise<CodeToken[][] | null> {
    const language = normalizeCodeLanguage(lang);
    if (language === 'plaintext' || !code || code.length > MAX_CODE_LENGTH) return Promise.resolve(null);
    const key = keyOf(code, language, theme);
    const hit = cache.get(key);
    if (hit) return Promise.resolve(hit);
    const running = pending.get(key);
    if (running) return running;
    // 逐段排队（上一段完成后再开始）、每段先让出一次主线程：大文档几十段代码同时高亮时不会合并成上百毫秒的长任务。
    const task = queue
        .then(() => new Promise<void>(resolve => { window.setTimeout(resolve, 0); }))
        .then(() => import('shiki'))
        .then(({ codeToTokens }) => codeToTokens(code, { lang: language as never, theme: theme as never }))
        .then(result => {
            const tokens = result.tokens.map(line => line.map(token => ({ content: token.content, color: token.color })));
            if (cache.size >= CACHE_MAX) { const first = cache.keys().next().value; if (first) cache.delete(first); }
            cache.set(key, tokens);
            return tokens;
        })
        .catch(() => null)
        .finally(() => { pending.delete(key); });
    queue = task;
    pending.set(key, task);
    return task;
}
