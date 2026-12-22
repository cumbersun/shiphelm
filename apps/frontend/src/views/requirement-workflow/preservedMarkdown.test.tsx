import './preservedMarkdownModule';
import { createEditor } from '@wangeditor/editor';
import { afterEach, expect, test, vi } from 'vitest';
import { documentToEditorHtml, editorHtmlToDocument } from './documentRichText';

const settle = () => new Promise(resolve => setTimeout(resolve, 20));
afterEach(async () => { await settle(); document.body.innerHTML = ''; vi.unstubAllGlobals(); });
test('real editor keeps HTML, metadata, references and nested tasks while another paragraph changes', async () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    const root = document.createElement('div'); document.body.append(root);
    const blocks = ['---\ntitle: 保留\n---', '<div class="custom" data-id="42">正文<span style="color:red">强调</span></div>', '[^note]: footnote', '[label][ref]', '[ref]: https://example.com "title"', '###### six', '- [x] parent\n  - [ ] child'];
    const markdown = blocks.join('\n\n') + '\n\nOriginal paragraph';
    const editor = createEditor({ selector: root, html: documentToEditorHtml(markdown), config: { autoFocus: false } });
    try {
        await settle();
        const html = editor.getHtml();
        const saved = editorHtmlToDocument(html.replace('Original paragraph', 'Edited paragraph'));
        for (const block of blocks) expect(saved).toContain(block);
        expect(saved).toContain('Edited paragraph');
    } finally { await settle(); editor.destroy(); await settle(); }
});
test('real editor serializes task checkbox state and retained blocks are not empty documents', async () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    for (const markdown of ['- [x] done\n- [ ] todo', '<!-- invisible but important -->']) {
        const root = document.createElement('div'); document.body.append(root);
        const editor = createEditor({ selector: root, html: documentToEditorHtml(markdown), config: { autoFocus: false } });
        try {
        await settle();
            expect(editor.isEmpty()).toBe(false);
            expect(editorHtmlToDocument(editor.getHtml())).toContain(markdown);
            const checkbox = root.querySelector('input[type="checkbox"]') as HTMLInputElement | null;
            if (checkbox) {
                checkbox.click(); await settle();
                expect(editorHtmlToDocument(editor.getHtml())).toContain('- [ ] done');
            }
        } finally { await settle(); editor.destroy(); await settle(); }
    }
});
