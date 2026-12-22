import { expect, test } from 'vitest';
import { sanitizeRichTextHtml } from './richTextHtml';

test('共享预览默认拒绝Blob，仅显式允许精确认证地址，不放开其他Blob或脚本协议', () => {
    const html = '<img src="blob:allowed"><img src="blob:other"><a href="javascript:alert(1)">危险</a>';
    const original = new DOMParser().parseFromString(sanitizeRichTextHtml(html), 'text/html');
    expect(original.querySelector('img[src]')).toBeNull();
    const allowed = new DOMParser().parseFromString(sanitizeRichTextHtml(html, ['blob:allowed']), 'text/html');
    expect(allowed.querySelectorAll('img[src]').length).toBe(1);
    expect(allowed.querySelector('img[src]')?.getAttribute('src')).toBe('blob:allowed');
    expect(allowed.querySelector('a[href]')).toBeNull();
});

test('精确Blob白名单不改变普通富文本的链接、图片、表格和只读待办净化行为', () => {
    const html = '<p>普通说明</p><a href="https://example.test/report">链接</a><img src="https://example.test/image.png"><table><tbody><tr><td>数据</td></tr></tbody></table><input type="checkbox" checked disabled><input type="text" value="危险输入">';
    expect(sanitizeRichTextHtml(html, ['blob:owned'])).toBe(sanitizeRichTextHtml(html));
    const parsed = new DOMParser().parseFromString(sanitizeRichTextHtml('<img src="blob:owned.extra"><img src="blob:owned">', ['blob:owned']), 'text/html');
    expect(parsed.querySelectorAll('img[src]').length).toBe(1);
    expect(parsed.querySelector('img[src]')?.getAttribute('src')).toBe('blob:owned');
});
