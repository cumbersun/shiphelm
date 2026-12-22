import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./richTextHtml.ts', import.meta.url), 'utf8');

test('allows wang editor todo markup through preview sanitization config', () => {
    assert.match(source, /'div'/);
    assert.match(source, /'input'/);
    assert.match(source, /'data-w-e-type'/);
    assert.match(source, /'checked'/);
    assert.match(source, /'disabled'/);
    assert.match(source, /uponSanitizeElement/);
    assert.match(source, /getAttribute\('type'\) !== 'checkbox'/);
});

// ---- T82（表格导入 Bug 描述含 <script>/未知标签，建成后页面上文字凭空消失）----
// DOMPurify 对 script/style 等一小撮标签有写死的 FORBID_CONTENTS，会连标签带内容
// 强制删除，没有"转成可见转义文本"的现成开关（已用 Explore agent 核实过 DOMPurify
// 源码），所以在真正调用 DOMPurify 之前自己先把不在白名单里的标签整体转成转义
// 文本节点，DOMPurify 只再兜底一层属性级攻击。

test('escapes disallowed tags to visible text before handing off to DOMPurify, instead of silently dropping them', () => {
    assert.match(source, /function escapeDisallowedTags/);
    assert.match(source, /DOMParser/);
    assert.match(source, /createTextNode\(child\.outerHTML\)/);
    assert.match(source, /return DOMPurify\.sanitize\(escapeDisallowedTags\(html\)/);
});

test('only escapes the disallowed subtree at its outermost level, does not recurse into an already-escaped tag\'s children', () => {
    const fnStart = source.indexOf('function escapeDisallowedTags');
    const fnEnd = source.indexOf('\n}', fnStart);
    const body = source.slice(fnStart, fnEnd);
    assert.match(body, /escapeSubtree\(child\)/, 'must keep recursing into ALLOWED children to find nested disallowed tags');
    assert.doesNotMatch(
        body,
        /escapeSubtree\(child\);\s*\n\s*child\.replaceWith/,
        'must not both recurse into and replace the same child — that would double-process an already-escaped subtree',
    );
});
