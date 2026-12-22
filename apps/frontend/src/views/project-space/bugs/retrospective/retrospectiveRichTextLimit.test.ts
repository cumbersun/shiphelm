import assert from 'node:assert/strict';
import test from 'node:test';
import {
    BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS,
    isRichTextOverLimit,
    richTextCharCountClassName,
    richTextCharacterCount,
} from './retrospectiveRichTextLimit.js';

test('复盘字数上限为 2000，按可见文字计', () => {
    assert.equal(BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS, 2000);
    assert.equal(richTextCharacterCount('<p>你好</p>'), 2);
    assert.equal(isRichTextOverLimit('a'.repeat(2001), 2000), true);
    assert.equal(isRichTextOverLimit('a'.repeat(2000), 2000), false);
});

test('字数样式与复盘富文本一致：未超灰、超出红', () => {
    const ok = richTextCharCountClassName(false);
    const over = richTextCharCountClassName(true);
    assert.match(ok, /text-\[var\(--color-text-text-tertiary,#a0a3a7\)\]/);
    assert.match(over, /text-\[var\(--function-error,var\(--app-danger\)\)\]/);
    assert.match(ok, /self-end text-right text-\[12px\]/);
});
