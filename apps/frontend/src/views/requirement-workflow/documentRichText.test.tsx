import { expect, test } from 'vitest';
import { documentToEditorHtml, editorHtmlToDocument, supportsDocumentRichText } from './documentRichText';
test('round trips headings, lists, links, images, quotes, tables and fenced code as Markdown', () => {
    const markdown = '# Title\n\n- one\n- two\n\n> quote\n\n[link](https://example.com)\n\n![picture](https://example.com/a.png)\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n```js\nconst a = 1;\n```';
    const result = editorHtmlToDocument(documentToEditorHtml(markdown));
    expect(result).toContain('# Title');
    expect(result).toMatch(/-\s+one/);
    expect(result).toContain('> quote');
    expect(result).toContain('[link](https://example.com)');
    expect(result).toContain('![picture](https://example.com/a.png)');
    expect(result).toMatch(/\| A \| B \|/);
    expect(result).toContain('const a = 1;');
    expect(result).toContain('```');
});
test.each(['- [x] task', '###### heading', '<div>html</div>', '[^a]: footnote', '[a][id]\n\n[id]: https://example.com', '---\ntitle: demo\n---'])('preserves unsupported source: %s', markdown => {
    expect(supportsDocumentRichText('doc.md', markdown)).toBe(true);
    expect(editorHtmlToDocument(documentToEditorHtml(markdown))).toContain(markdown);
});
test('only Markdown uses rich text, and ordinary Markdown is supported', () => {
    expect(supportsDocumentRichText('doc.md', '# Title\n\n**bold**')).toBe(true);
    for (const name of ['doc.html', 'doc.json', 'doc.csv', 'doc.txt']) expect(supportsDocumentRichText(name, 'text')).toBe(false);
});
