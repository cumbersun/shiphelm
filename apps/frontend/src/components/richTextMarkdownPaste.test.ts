import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

import { looksLikeMarkdown, markdownToEditorHtml } from './richTextMarkdownPaste';

const editorSource = readFileSync(new URL('./RichTextEditor.tsx', import.meta.url), 'utf8');

test('detects block-level markdown structure', () => {
    for (const md of [
        '# 标题',
        '## 二级标题',
        '- 列表项\n- 第二项',
        '* 列表项',
        '1. 第一步\n2. 第二步',
        '> 引用',
        '```js\nconst a = 1;\n```',
        '| 名称 | 状态 |\n| --- | --- |\n| a | b |',
        '![图](https://example.com/a.png)',
    ]) {
        assert.equal(looksLikeMarkdown(md), true, md);
    }
});

test('leaves ordinary text alone', () => {
    for (const text of [
        '',
        '这是一段普通说明文字。',
        '联系人：张三\n电话：123',
        // 只有行内语法不算 —— 单靠 ** 判定会把普通文字误转
        '这个方案**很重要**，请注意',
        '路径是 `src/app.ts`',
        // 破折号开头但不是列表（后面没有空格）
        '--分隔--',
        'a - b - c',
    ]) {
        assert.equal(looksLikeMarkdown(text), false, JSON.stringify(text));
    }
});

test('converts block syntax to HTML', () => {
    assert.match(markdownToEditorHtml('# 标题'), /<h1>标题<\/h1>/);
    assert.match(markdownToEditorHtml('- a\n- b'), /<ul>[\s\S]*<li>a<\/li>[\s\S]*<li>b<\/li>[\s\S]*<\/ul>/);
    assert.match(markdownToEditorHtml('1. a\n2. b'), /<ol>[\s\S]*<li>a<\/li>/);
    assert.match(markdownToEditorHtml('> 引用'), /<blockquote>[\s\S]*引用/);
    assert.match(markdownToEditorHtml('---\n\n段落'), /<hr>/);
});

test('converts inline syntax and GFM tables', () => {
    assert.match(markdownToEditorHtml('**粗** *斜* `码` [链接](https://a.com)'), /<strong>粗<\/strong>/);
    assert.match(markdownToEditorHtml('**粗**'), /<strong>/);
    assert.match(markdownToEditorHtml('[链接](https://a.com)'), /<a href="https:\/\/a\.com">链接<\/a>/);
    const table = markdownToEditorHtml('| 名称 | 状态 |\n| --- | --- |\n| a | b |');
    assert.match(table, /<table>/);
    assert.match(table, /<th>名称<\/th>/);
    assert.match(table, /<td>a<\/td>/);
});

test('downgrades h6 to h5 — WangEditor only supports header1~5', () => {
    const html = markdownToEditorHtml('###### 六级');
    assert.match(html, /<h5>六级<\/h5>/);
    assert.doesNotMatch(html, /<h6>/);
});

test('keeps the code block language on the code element', () => {
    const html = markdownToEditorHtml('```js\nconst a = 1;\n```');
    assert.match(html, /<pre><code class="language-js">/);
    // 无语言时不要留空 class
    assert.match(markdownToEditorHtml('```\nplain\n```'), /<pre><code>/);
});

test('degrades GFM task lists to plain list items', () => {
    // WangEditor 的 todo 是自有节点结构，塞 <input> 进去会被丢弃并连带吃掉文字
    const html = markdownToEditorHtml('- [ ] 待办\n- [x] 已完成');
    assert.doesNotMatch(html, /<input/);
    assert.match(html, /待办/);
    assert.match(html, /已完成/);
});

test('paste handler tries images first, then markdown, then the default behaviour', () => {
    // 顺序不能变：图片粘贴自带 text/plain 为空，先判 markdown 会漏掉图片分支
    const imageIdx = editorSource.indexOf('const images = collectImageFiles');
    const markdownIdx = editorSource.indexOf('looksLikeMarkdown(pastedText)');
    assert.ok(imageIdx > 0 && markdownIdx > imageIdx);
    // 剪贴板里带 text/html 时（网页、飞书、Word）走编辑器默认解析，不做 markdown 转换
    assert.match(editorSource, /getData\('text\/html'\)/);
    assert.match(editorSource, /sanitizeRichTextHtml\(\s*markdownToEditorHtml\(/);
    assert.match(editorSource, /dangerouslyInsertHtml/);
});
