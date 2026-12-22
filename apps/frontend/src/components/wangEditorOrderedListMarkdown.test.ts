import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

import { isOrderedListPrefix } from './orderedListMarkdownPrefix';

const editorSource = readFileSync(new URL('./RichTextEditor.tsx', import.meta.url), 'utf8');
const pluginSource = readFileSync(new URL('./wangEditorOrderedListMarkdown.ts', import.meta.url), 'utf8');

test('recognises the ordered-list marker', () => {
    assert.equal(isOrderedListPrefix('1.'), true);
});

test('leaves everything else to the built-in behaviour', () => {
    // 只认 `1.`：编号由 WangEditor 按列表位置自动生成，敲 `2. ` 一样会显示成 1.，
    // 与用户预期对不上，不如原样把 `2.` 留成普通文字
    for (const text of ['2.', '3.', '10.', '99.']) {
        assert.equal(isOrderedListPrefix(text), false, text);
    }
    // `1)` 是另一种 markdown 写法，官方插件不支持，本次也不做
    for (const text of ['', '1', '1)', 'a.', '1.2', '.1', '第1.', '1. ', ' 1.']) {
        assert.equal(isOrderedListPrefix(text), false, JSON.stringify(text));
    }
});

test('marks the list item as ordered instead of wrapping it in a list element', () => {
    // WangEditor 的列表是扁平的 list-item，normalizeNode 会把 bulleted-list /
    // numbered-list 这类包裹节点 unwrap 掉——包了等于没包，只会留下一个圆点列表项。
    // 有序与否看 list-item 自己的 ordered 属性。
    assert.match(pluginSource, /type: 'list-item', ordered: true, level: 0/);
    assert.doesNotMatch(pluginSource, /SlateTransforms\.wrapNodes/);
    // 只在段落里、且输入的是空格时才尝试转换，和官方插件的前置条件保持一致
    assert.match(pluginSource, /getSelectedNodeByType\(editor, 'paragraph'\)/);
    assert.match(pluginSource, /if \(text !== ' '\)/);
});

test('registers after the official plugin so it gets the first look at the input', () => {
    const officialIdx = editorSource.indexOf('Boot.registerModule(markdownModule)');
    const orderedIdx = editorSource.indexOf('Boot.registerModule(orderedListMarkdownModule)');
    assert.ok(officialIdx > 0 && orderedIdx > officialIdx);
    // 两个 module 共用同一个「只注册一次」的开关
    assert.match(editorSource, /if \(!bootScope\[MARKDOWN_MODULE_FLAG\]\) \{[\s\S]*?orderedListMarkdownModule[\s\S]*?\}/);
});
