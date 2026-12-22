import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { beginHtmlPreview, isHtmlFileLink } from './htmlPreview';
import { ConversationMarkdown } from './ConversationMarkdown';

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

test('only opted-in HTML reply links request preview; other files remain source links', () => {
    const open = vi.fn();
    render(<ConversationMarkdown previewHTML onOpenFile={open} runID="run">{'[效果](file:///repo/a%20b.HTML#L2) [源码](/repo/a.go)'}</ConversationMarkdown>);
    fireEvent.click(screen.getByRole('button', { name: '效果' }));
    expect(open).toHaveBeenCalledWith('file:///repo/a%20b.HTML#L2', 'run', undefined, true);
    fireEvent.click(screen.getByRole('button', { name: '源码' }));
    expect(open).toHaveBeenCalledWith('/repo/a.go', 'run');
    expect(isHtmlFileLink('/repo/a.htm:12')).toBe(true);
    expect(isHtmlFileLink('/repo/a.html.txt')).toBe(false);
    expect(isHtmlFileLink('%bad.html')).toBe(false);
});

test('preview detaches opener and confines untrusted HTML to an opaque sandbox with CSP', () => {
    const doc = document.implementation.createHTMLDocument();
    const close = vi.fn();
    const popup = { document: doc, closed: false, opener: window, close };
    vi.spyOn(window, 'open').mockReturnValue(popup as unknown as Window);
    const preview = beginHtmlPreview();
    expect(popup.opener).toBeNull();
    const content = '<h1>计算器</h1><script>document.body.dataset.executed="yes"</script>';
    preview.show(content, 'a.html');
    expect(doc.title).toBe('a.html · HTML 预览');
    expect(doc.querySelector('script')).toBeNull();
    const frame = doc.querySelector('iframe')!;
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
    expect(frame.srcdoc).toContain(content);
    expect(frame.srcdoc.indexOf('Content-Security-Policy')).toBeLessThan(frame.srcdoc.indexOf('<script>'));
    expect(frame.srcdoc).toContain("connect-src 'none'");
    expect(frame.srcdoc).toContain("base-uri 'none'");
    expect(frame.srcdoc).toContain("form-action 'none'");
    preview.close();
    expect(close).toHaveBeenCalledOnce();
});

test('blocked popup is actionable and a closed tab is not populated', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    expect(() => beginHtmlPreview()).toThrow('浏览器阻止');
    const doc = document.implementation.createHTMLDocument();
    open.mockReturnValue({ document: doc, closed: true, close: vi.fn() } as unknown as Window);
    beginHtmlPreview().show('<h1>hidden</h1>', 'a.html');
    expect(doc.querySelector('iframe')).toBeNull();
});
