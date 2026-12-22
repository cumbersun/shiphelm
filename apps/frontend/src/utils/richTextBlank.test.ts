import assert from 'node:assert/strict';
import test from 'node:test';

import { isRichTextBlank } from './richTextBlank';

test('treats markup-only content as blank', () => {
    for (const html of ['', '   ', '<p></p>', '<p><br></p>', '<p>&nbsp;</p>', '<div><span></span></div>']) {
        assert.equal(isRichTextBlank(html), true, JSON.stringify(html));
    }
});

test('keeps real content and images', () => {
    for (const html of ['<p>正文</p>', '纯文本', '<p><strong>加粗</strong></p>']) {
        assert.equal(isRichTextBlank(html), false, html);
    }
    // 只有图片没有文字，显然不算空
    assert.equal(isRichTextBlank('<p><img src="https://x/y.png" /></p>'), false);
});
