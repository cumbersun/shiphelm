import originalDescription from './__fixtures__/requirement6239.html?raw';
import brokenTableDescription from './__fixtures__/requirement8125.html?raw';
import { normalizeRichTextEditorHtml } from './richTextEditorHtml';
import { act, cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import { createRef, useState } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { RichTextEditor, type RichTextEditorHandle } from './RichTextEditor';

const upload = vi.hoisted(() => vi.fn());
vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: upload }));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); });

function mockToolbarWidth(initialWidth: number) {
    let width = initialWidth;
    const observers = new Map<Element, ResizeObserverCallback>();
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
        return this.classList.contains('rte-compact-toolbar') ? width : 0;
    });
    vi.stubGlobal('ResizeObserver', class {
        constructor(private callback: ResizeObserverCallback) {}
        observe(target: Element) { observers.set(target, this.callback); }
        unobserve(target: Element) { observers.delete(target); }
        disconnect() { for (const [target, callback] of observers) if (callback === this.callback) observers.delete(target); }
    });
    return (nextWidth: number) => act(() => {
        width = nextWidth;
        for (const [target, callback] of observers) callback([{ target } as ResizeObserverEntry], {} as ResizeObserver);
    });
}

it('shows every configured tool when it fits and exposes only overflow through More', async () => {
    const resize = mockToolbarWidth(800);
    const view = render(<RichTextEditor value="<p>描述</p>" toolbarKeys={['undo', 'redo', 'bold', 'italic', 'underline', 'insertLink']} />);
    await view.findByRole('toolbar');
    expect(view.queryByRole('button', { name: '更多编辑工具' })).toBeNull();
    expect(view.container.querySelectorAll('[data-rte-primary]')).toHaveLength(6);
    expect(view.container.querySelector('.rte-compact-toolbar .w-e-toolbar > .w-e-bar-item > [data-menu-key="bold"]')).not.toBeNull();
    resize(120);
    const more = view.getByRole('button', { name: '更多编辑工具' });
    expect(more.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(more);
    expect(more.getAttribute('aria-expanded')).toBe('true');
    const panel = view.getByRole('group', { name: '更多编辑工具' });
    expect(panel.querySelector('[data-menu-key="underline"]')).not.toBeNull();
    expect(view.container.querySelector('[data-menu-key="insertTable"]')).toBeNull();
    expect(view.container.querySelector('[data-menu-key="todo"]')).toBeNull();
    fireEvent.keyDown(panel, { key: 'Escape' });
    expect(more.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(more);
    fireEvent.click(more);
    fireEvent.keyDown(view.container.querySelector('[data-slate-editor]')!, { key: 'Escape' });
    expect(more.getAttribute('aria-expanded')).toBe('false');
});

it('moves overflow tools without remounting the editor or losing content', async () => {
    const resize = mockToolbarWidth(800);
    const view = render(<RichTextEditor value="<p>保留描述</p>" />);
    await view.findByRole('toolbar');
    const editable = view.container.querySelector('[data-slate-editor]');
    const toolbar = view.container.querySelector<HTMLElement>('.rte-compact-toolbar')!;
    const primary = () => toolbar.querySelector('.w-e-toolbar > .w-e-bar-item > [data-menu-key="uploadImage"]');
    expect(view.queryByRole('button', { name: '更多编辑工具' })).toBeNull();
    expect(toolbar.querySelectorAll('[data-rte-primary]')).toHaveLength(20);
    expect(toolbar.querySelector('[data-menu-key="uploadVideo"]')).not.toBeNull();
    expect(primary()).not.toBeNull();
    resize(260);
    const narrowCount = toolbar.querySelectorAll('[data-rte-primary]').length;
    expect(primary()).toBeNull();
    fireEvent.click(view.getByRole('button', { name: '更多编辑工具' }));
    expect(view.getByRole('group', { name: '更多编辑工具' }).querySelector('[data-menu-key="uploadImage"]')).not.toBeNull();
    resize(500);
    expect(toolbar.querySelectorAll('[data-rte-primary]').length).toBeGreaterThan(narrowCount);
    expect(toolbar.querySelectorAll('[data-rte-primary]').length).toBeGreaterThan(9);
    expect(view.getByRole('button', { name: '更多编辑工具' }).getAttribute('aria-expanded')).toBe('false');
    resize(800);
    expect(primary()).not.toBeNull();
    expect(view.queryByRole('button', { name: '更多编辑工具' })).toBeNull();
    expect(view.container.querySelector('[data-slate-editor]')).toBe(editable);
    expect(editable?.textContent).toBe('保留描述');
});

it('does not reserve More space when all tools exactly fit', async () => {
    const resize = mockToolbarWidth(106);
    const view = render(<RichTextEditor toolbarKeys={['bold', 'italic', 'underline']} />);
    await view.findByRole('toolbar');
    expect(view.container.querySelectorAll('[data-rte-primary]')).toHaveLength(3);
    expect(view.queryByRole('button', { name: '更多编辑工具' })).toBeNull();
    resize(105);
    expect(view.getByRole('button', { name: '更多编辑工具' })).not.toBeNull();
    resize(106);
    expect(view.container.querySelectorAll('[data-rte-primary]')).toHaveLength(3);
    expect(view.queryByRole('button', { name: '更多编辑工具' })).toBeNull();
});

it('updates allowed tools without replacing the editor and supports disabling and hiding the toolbar', async () => {
    mockToolbarWidth(70);
    const view = render(<RichTextEditor value="<p>保留正文</p>" />);
    await view.findByRole('button', { name: '更多编辑工具' });
    const editable = view.container.querySelector('[data-slate-editor]');
    const keys = ['bold', 'italic', 'underline'];
    view.rerender(<RichTextEditor value="<p>保留正文</p>" toolbarKeys={keys} />);
    const more = await view.findByRole('button', { name: '更多编辑工具' });
    expect(view.container.querySelector('[data-menu-key="insertTable"]')).toBeNull();
    expect(view.container.querySelector('[data-slate-editor]')).toBe(editable);
    view.rerender(<RichTextEditor value="<p>保留正文</p>" toolbarKeys={keys} disabled />);
    await waitFor(() => expect((more as HTMLButtonElement).disabled).toBe(true));
    view.rerender(<RichTextEditor value="<p>保留正文</p>" showToolbar={false} />);
    expect(view.queryByRole('toolbar')).toBeNull();
    expect(view.container.querySelector('[data-slate-editor]')).toBe(editable);
});

it('applies a collapsed formatting command to the selected text without saving on toolbar interaction', async () => {
    mockToolbarWidth(200);
    Range.prototype.getBoundingClientRect = () => new DOMRect();
    Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
    const onBlur = vi.fn();
    const ref = createRef<RichTextEditorHandle>();
    function Harness() {
        const [html, setHtml] = useState('<p>选中内容</p>');
        return <RichTextEditor ref={ref} value={html} onChange={setHtml} onBlur={onBlur} autoFocus />;
    }
    const view = render(<Harness />);
    const more = await view.findByRole('button', { name: '更多编辑工具' });
    const editable = view.container.querySelector<HTMLElement>('[data-slate-editor]')!;
    Object.defineProperty(editable, 'isContentEditable', { configurable: true, value: true });
    fireEvent.focus(editable);
    const range = document.createRange(); range.selectNodeContents(editable);
    window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(range);
    fireEvent(document, new Event('selectionchange'));
    fireEvent.mouseDown(more); fireEvent.click(more);
    const underline = view.getByRole('button', { name: /^下划线$/ });
    await waitFor(() => expect(underline.getAttribute('aria-disabled')).toBe('false'));
    fireEvent.mouseDown(underline); fireEvent.click(underline);
    await waitFor(async () => expect(await ref.current!.getHtmlAfterUploads()).toMatch(/<u>选中内容<\/u>/));
    expect(onBlur).not.toHaveBeenCalled();
});

it('cancels pending selection work when the editor unmounts after saving', async () => {
    const errors: string[] = [];
    const onError = (event: ErrorEvent) => { errors.push(event.message); event.preventDefault(); };
    window.addEventListener('error', onError);
    try {
        const view = render(<RichTextEditor value="<p>描述</p>" />);
        await waitFor(() => expect(view.container.querySelector('[data-slate-editor]')).not.toBeNull());
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
        document.dispatchEvent(new Event('selectionchange'));
        document.dispatchEvent(new Event('selectionchange'));
        view.unmount();
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 150)); });
        expect(errors).toEqual([]);
    } finally {
        window.removeEventListener('error', onError);
    }
});

it('real WangEditor replaces a pasted preview while disabled for save and serializes the permanent URL', async () => {
    URL.createObjectURL = vi.fn(() => 'blob:http://localhost/pasted');
    URL.revokeObjectURL = vi.fn();
    // jsdom has no selection geometry; WangEditor uses it only for toolbar positioning.
    Range.prototype.getBoundingClientRect = () => new DOMRect();
    Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
    let resolve!: (data: { url: string }) => void;
    upload.mockReturnValue(new Promise((yes) => { resolve = yes; }));
    const ref = createRef<RichTextEditorHandle>();
    function Harness({ disabled = false }: { disabled?: boolean }) {
        const [html, setHtml] = useState('<p>原描述</p>');
        return <RichTextEditor ref={ref} value={html} onChange={setHtml} disabled={disabled} autoFocus />;
    }
    const view = render(<Harness />);
    const editable = await waitFor(() => {
        const element = view.container.querySelector('[data-slate-editor]');
        expect(element).not.toBeNull();
        return element!;
    });
    await act(async () => { await new Promise((yes) => setTimeout(yes, 10)); });
    Object.defineProperty(editable, 'isContentEditable', { configurable: true, value: true });
    fireEvent.focus(editable);
    const selection = window.getSelection()!;
    const range = document.createRange(); range.selectNodeContents(editable); range.collapse(false);
    selection.removeAllRanges(); selection.addRange(range);
    fireEvent.paste(editable, {
        clipboardData: {
            files: [new File(['image'], 'image.png', { type: 'image/png' })],
            getData: () => '', types: ['Files'],
        },
    });
    await waitFor(() => expect(upload).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(view.container.querySelector('img')?.getAttribute('src')).toBe('blob:http://localhost/pasted'));
    view.rerender(<Harness disabled />);
    const saved = ref.current!.getHtmlAfterUploads();
    await act(async () => resolve({ url: 'https://example.com/persisted.png' }));
    let html = '';
    await act(async () => { html = await saved; });
    expect(html).toContain('https://example.com/persisted.png');
    expect(html).not.toContain('blob:');
});

it('opens original REQ-6239 and preserves text, two images and 147 links on save', async () => {
    const html = originalDescription;
    const original = new DOMParser().parseFromString(html, 'text/html');
    const ref = createRef<RichTextEditorHandle>();
    const view = render(<RichTextEditor ref={ref} value={html} />);
    await waitFor(() => expect(view.container.querySelector('[data-slate-editor]')).not.toBeNull());
    const saved = new DOMParser().parseFromString(await ref.current!.getHtmlAfterUploads(), 'text/html');
    const texts = (doc: Document) => doc.body.textContent!.replace(/\s/g, '');
    expect(texts(saved)).toBe(texts(original));
    expect([...saved.images].map(img => img.getAttribute('src'))).toEqual([...original.images].map(img => img.getAttribute('src')));
    expect(saved.images).toHaveLength(2);
    expect([...saved.links].map(link => link.getAttribute('href'))).toEqual([...original.links].map(link => link.getAttribute('href')));
    expect(saved.links).toHaveLength(147);
    expect(view.queryByRole('alert')).toBeNull();
});

it('normalizes only root images and is idempotent', () => {
    for (const html of ['', '<p>合法<img src="/a.png"></p>', '<ul><li><a href="/link">链接</a></li></ul><img src="/b.png"><img src="/c.png"><p>结尾</p>']) {
        const normalized = normalizeRichTextEditorHtml(html);
        expect(normalizeRichTextEditorHtml(normalized)).toBe(normalized);
        const doc = new DOMParser().parseFromString(normalized, 'text/html');
        expect(doc.body.querySelector(':scope > img')).toBeNull();
        const original = new DOMParser().parseFromString(html, 'text/html');
        expect(doc.body.textContent).toBe(original.body.textContent);
        expect([...doc.images].map(img => img.src)).toEqual([...original.images].map(img => img.src));
        expect([...doc.links].map(a => a.href)).toEqual([...original.links].map(a => a.href));
    }
    expect(normalizeRichTextEditorHtml('文字 & < 内容')).toBe('<p>文字 &amp; &lt; 内容</p>');
});

it('opens REQ-8125 whose rows hold tables and paragraphs outside cells, keeping text and images in their cells', async () => {
    const original = new DOMParser().parseFromString(brokenTableDescription, 'text/html');
    const ref = createRef<RichTextEditorHandle>();
    const view = render(<RichTextEditor ref={ref} value={brokenTableDescription} />);
    await waitFor(() => expect(view.container.querySelector('[data-slate-editor]')).not.toBeNull());
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 50)); });
    expect(view.queryByRole('alert')).toBeNull();
    const saved = new DOMParser().parseFromString(await ref.current!.getHtmlAfterUploads(), 'text/html');
    const texts = (doc: Document) => doc.body.textContent!.replace(/\s/g, '');
    expect(texts(saved)).toBe(texts(original));
    expect([...saved.images].map(img => img.getAttribute('src'))).toEqual([...original.images].map(img => img.getAttribute('src')));
    const rows = [...saved.querySelectorAll('table tr')];
    expect(saved.querySelectorAll('table')).toHaveLength(1);
    expect(rows.map(row => row.children.length)).toEqual([4, 4, 4]);
    expect(rows.slice(1).every(row => row.children[1].querySelector('img'))).toBe(true);
    expect(rows[1].children[3].textContent).toContain('混合显示');
});

it('wraps row children into cells and flattens cell blocks without touching valid tables', () => {
    const valid = '<table style="width: auto;"><tbody><tr><th colSpan="1" rowSpan="1" width="auto">a</th></tr><tr><td colSpan="1" rowSpan="1" width="auto">b<br><img src="/a.png" alt="x > y"/></td></tr></tbody></table>';
    expect(normalizeRichTextEditorHtml(valid)).toBe(valid);
    const broken = '<table><tbody><tr><td>App</td><table><tbody><tr><p><img src="/a.png"/></p></tr></tbody></table><p><br>显示<br>数量</p><img src="/b.png"/></tr></tbody></table>';
    const normalized = normalizeRichTextEditorHtml(broken);
    expect(normalizeRichTextEditorHtml(normalized)).toBe(normalized);
    const doc = new DOMParser().parseFromString(normalized, 'text/html');
    const cells = [...doc.querySelectorAll('tr')[0].children];
    expect(doc.querySelectorAll('table')).toHaveLength(1);
    expect(cells.map(cell => cell.tagName)).toEqual(['TD', 'TD', 'TD', 'TD']);
    expect(cells[1].innerHTML).toBe('<img src="/a.png">');
    expect(cells[2].innerHTML).toBe('<br>显示<br>数量');
    expect(cells[3].innerHTML).toBe('<img src="/b.png">');
    expect(normalizeRichTextEditorHtml('<table><tbody><tr><td><p>一</p><p>二</p></td></tr></tbody></table>')).toBe('<table><tbody><tr><td>一<br>二</td></tr></tbody></table>');
});
