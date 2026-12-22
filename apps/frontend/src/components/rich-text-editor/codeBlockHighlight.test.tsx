import { afterEach, expect, it, vi } from 'vitest';
import { Editor } from '@tiptap/core';
import { DecorationSet } from '@tiptap/pm/view';
import { createExtensions } from './extensions';

// 高亮异步完成：首次未命中缓存，加载后写入缓存。
const highlight = vi.hoisted(() => ({ cache: new Map<string, { content: string; color?: string }[][]>(), loads: 0 }));
vi.mock('./codeHighlight', async (importOriginal) => {
    const actual = await importOriginal<typeof import('./codeHighlight')>();
    return {
        ...actual,
        codeTheme: () => 'github-light-default',
        cachedCodeTokens: (code: string, lang: string) => highlight.cache.get(`${lang}:${code}`) ?? null,
        loadCodeTokens: (code: string, lang: string) => {
            highlight.loads += 1;
            return Promise.resolve().then(() => {
                const tokens = code.split('\n').map(line => [{ content: line, color: '#d73a49' }]);
                highlight.cache.set(`${lang}:${code}`, tokens);
                return tokens;
            });
        },
    };
});

const editors: Editor[] = [];
afterEach(() => { editors.splice(0).forEach(editor => editor.destroy()); });

it('highlights a document with many code blocks with bounded refreshes instead of a cascading loop', async () => {
    const blocks = Array.from({ length: 30 }, (_, index) => `\`\`\`javascript\nconst value${index} = ${index}\n\`\`\``).join('\n\n');
    const element = document.createElement('div');
    document.body.appendChild(element);
    let transactions = 0;
    const editor = new Editor({ element, extensions: createExtensions('', { markdown: true }), content: blocks, contentType: 'markdown', onTransaction: () => { transactions += 1; } });
    editors.push(editor);

    await new Promise(resolve => setTimeout(resolve, 50));

    // 每段代码只请求一次高亮，全部完成后合并刷新，事务数不随代码块数成倍增长。
    expect(highlight.loads).toBe(30);
    expect(transactions).toBeLessThan(10);
    let decorations = 0;
    editor.view.someProp('decorations', (get) => { const set = get.call(editor.view, editor.state); decorations += set instanceof DecorationSet ? set.find().length : 0; });
    expect(decorations).toBeGreaterThanOrEqual(30);
});
