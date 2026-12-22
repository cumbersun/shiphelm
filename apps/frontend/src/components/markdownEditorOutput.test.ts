import assert from 'node:assert/strict';
import test from 'node:test';
import { normalizeMarkdownEditorOutput } from './markdownEditorOutput';

test('removes Milkdown standalone empty-paragraph markers', () => {
    assert.equal(
        normalizeMarkdownEditorOutput('## 4.5 标题\n\n<br />\n\n# 5. 业务规则'),
        '## 4.5 标题\n\n\n\n# 5. 业务规则',
    );
    assert.equal(normalizeMarkdownEditorOutput('前文\n<br>\n后文'), '前文\n\n后文');
});

test('keeps intentional inline HTML breaks', () => {
    const markdown = '| 功能 | 说明 |\n| --- | --- |\n| 第一行<br>第二行 | 保留 |';
    assert.equal(normalizeMarkdownEditorOutput(markdown), markdown);
});
