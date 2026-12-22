import { describe, expect, it } from 'vitest';
import { assertContentPreserved, prepareHtml, serializeHtml } from './html';

describe('历史失效图片 HTML 转换', () => {
    it.each(['blob:https://example.com/expired', '', '   ', 'javascript:alert(1)'])('将不可保留的地址 %s 转为文字占位', src => {
        const html = prepareHtml(`<h1>需求背景</h1><p>前文<img src="${src}" alt="截图.png">后文</p>`);
        expect(html).toContain('前文[图片已失效：截图.png，请删除此占位或重新上传]后文');
        expect(html).toContain('<h1>需求背景</h1>');
        expect(html).not.toContain('<img');
        expect(html).not.toContain('blob:');
        expect(prepareHtml(html)).toBe(html);
        expect(serializeHtml(html)).toBe(html);
    });

    it('无地址、无文件名的图片仍有提示，文件名只能成为文本', () => {
        const html = prepareHtml('<p><img><img alt="&lt;script&gt;alert(1)&lt;/script&gt;"></p>');
        expect(html).toContain('[图片已失效，请删除此占位或重新上传]');
        const doc = new DOMParser().parseFromString(html, 'text/html');
        expect(doc.querySelector('script')).toBeNull();
        expect(doc.body.textContent).not.toContain('alert(1)');
        expect(doc.body.textContent?.match(/图片已失效/g)).toHaveLength(2);
    });

    it('只替换失效图片，保留正常图片、链接、表格、视频和正文', () => {
        const html = prepareHtml('<p>正文<img src="blob:old" alt="旧图"><img src="https://example.com/normal.png" alt="正常图" width="120"></p><table><tr><td><img src="/missing.png">单元格</td></tr></table><video src="https://example.com/a.mp4"></video><p><a href="/docs">文档</a></p>');
        const doc = new DOMParser().parseFromString(html, 'text/html');
        expect([...doc.querySelectorAll('img')].map(img => img.getAttribute('src'))).toEqual(['https://example.com/normal.png', '/missing.png']);
        expect(doc.querySelector('img')?.getAttribute('width')).toBe('120');
        expect(doc.querySelector('td')?.textContent).toBe('单元格');
        expect(doc.querySelector('video')?.getAttribute('src')).toBe('https://example.com/a.mp4');
        expect(doc.querySelector('a')?.getAttribute('href')).toBe('/docs');
        expect(() => assertContentPreserved(html, serializeHtml(html))).not.toThrow();
        expect(() => assertContentPreserved(html, html.replace('<img src="/missing.png">', ''))).toThrow('尚未兼容的媒体');
        expect(() => assertContentPreserved(html, html.replace('正文', ''))).toThrow('尚未兼容的内容');
    });

    it('保留内嵌图片和代码中的图片示例，不将其误判为历史断图', () => {
        const html = prepareHtml('<p><img src="data:image/png;base64,aGVsbG8="></p><pre><code>&lt;img src="blob:example"&gt;</code></pre>');
        expect(html).toContain('data:image/png;base64,aGVsbG8=');
        expect(html).toContain('&lt;img src="blob:example"&gt;');
        expect(html).not.toContain('图片已失效');
    });
});
