import { describe, expect, it } from 'vitest';
import { sanitizeDescriptionImages } from './sanitize-description-html';

describe('sanitizeDescriptionImages', () => {
    // 2026-09-24（REQ-5209）：内置默认白名单已清空，域名改由 TRUSTED_MATERIAL_IMAGE_HOSTS
    // 下发。没配 env 的环境会剥掉所有图片——这是有意的失败方式，见实现文件的沿革注释。
    it('strips every <img> when no trusted host is configured', () => {
        const html = '<p>现场截图：</p><img src="https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/a.png">';
        expect(sanitizeDescriptionImages(html)).toBe('<p>现场截图：</p>');
    });

    it('keeps <img> whose host comes from the configured allowlist', () => {
        const html = '<p>现场截图：</p><img src="https://imagebed.example.com/a.png">';
        expect(sanitizeDescriptionImages(html, ['imagebed.example.com'])).toBe(html);
    });

    it('strips <img> whose src host is a fabricated/untrusted domain', () => {
        const html = '<p>现场截图：</p><img src="https://codrive-platform-url/a.png"><p>结尾</p>';
        expect(sanitizeDescriptionImages(html)).toBe('<p>现场截图：</p><p>结尾</p>');
    });

    it('strips <img> with an unparsable src', () => {
        const html = '<img src="not a url">';
        expect(sanitizeDescriptionImages(html)).toBe('');
    });

    it('strips <img> with no src attribute at all', () => {
        const html = '<img alt="broken">';
        expect(sanitizeDescriptionImages(html)).toBe('');
    });

    it('honors the configured trusted hosts and strips everything when the list is empty', () => {
        const html = '<img src="https://cdn.example.com/a.png">';
        expect(sanitizeDescriptionImages(html, ['cdn.example.com'])).toBe(html);
        expect(sanitizeDescriptionImages(html, [])).toBe('');
    });

    it('leaves html without any <img> tag untouched', () => {
        const html = '<p>没有截图，纯文字描述。</p>';
        expect(sanitizeDescriptionImages(html)).toBe(html);
    });

    it('handles multiple images, stripping only the untrusted ones', () => {
        const html = '<img src="https://imagebed.example.com/a.png">'
            + '<img src="https://fake.example.com/b.png">';
        expect(sanitizeDescriptionImages(html, ['imagebed.example.com']))
            .toBe('<img src="https://imagebed.example.com/a.png">');
    });

    // 放开域名 ≠ 取消白名单：模型编造的 URL 仍然要被剥掉（T16 加固的初衷）。
    it('still strips fabricated URLs even when an allowlist is configured', () => {
        const html = '<img src="https://codrive-platform-url/a.png">';
        expect(sanitizeDescriptionImages(html, ['imagebed.example.com'])).toBe('');
    });
});
