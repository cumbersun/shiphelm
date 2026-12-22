import assert from 'node:assert/strict';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MessageCopyButton } from './MessageCopyButton';

function render(text: string, className?: string): string {
    return renderToStaticMarkup(createElement(MessageCopyButton, { text, className }));
}

// ---- T62.4：空文本/纯空白不渲染复制按钮 ----

test('renders nothing for an empty string', () => {
    assert.equal(render(''), '');
});

test('renders nothing for a whitespace-only string', () => {
    assert.equal(render('   \n\t  '), '');
});

test('renders a hover-only copy button for real content', () => {
    const html = render('hello world', 'right-2 top-2');
    assert.match(html, /aria-label="复制消息"/);
    assert.match(html, /title="复制消息"/);
    assert.match(html, /group-hover\/message:opacity-100/);
    assert.match(html, /group-focus-within\/message:opacity-100/);
    assert.match(html, /right-2 top-2/);
    assert.match(html, /data-message-copy-icon="true"/);
    assert.match(html, /width="16"/);
    assert.match(html, /height="16"/);
});
