import { StrictMode, createRef } from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Editor } from '@tiptap/core';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import originalHtml from '../__fixtures__/requirement6239.html?raw';
import tableHtml from '../__fixtures__/requirement8125.html?raw';
import { RichTextEditor, type RichTextEditorHandle } from './index';
import { InlineRichTextField } from './InlineRichTextField';
import { RichTextHtmlPreview } from '@/components/RichTextHtmlPreview';
import { createExtensions } from './extensions';
import { assertContentPreserved, compatibleEditorHtml, prepareHtml, serializeHtml } from './html';
import { getSlashState } from './commands';
import { sanitizeRichTextHtml } from '@/components/richTextHtml';
import { RequirementDescriptionPanelV5 } from '@/views/requirement-lifecycle/RequirementDescriptionPanelV5';
import type { Requirement } from '@/types/requirementWorkflow';

const request = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request }));
vi.mock('@/components/richTextImagePreview', () => ({ previewImageFromEvent: vi.fn() }));
vi.mock('@/components/GlobalPreviewModal/store', () => ({ usePreviewModalStore: { getState: () => ({ open: false }) } }));
vi.mock('@/views/requirement-lifecycle/RequirementDescriptionAttachments', () => ({ RequirementDescriptionAttachments: () => null }));
vi.mock('@/views/requirement-lifecycle/RequirementDetailV5Layout', () => ({
    RequirementDetailV5Section: ({ children, onToggleCollapse, actions }: any) => <section><button onClick={onToggleCollapse}>折叠描述</button>{actions}{children}</section>,
}));
const editors: Editor[] = [];
function makeEditor(html: string) { const editor = new Editor({ extensions: createExtensions('描述'), content: prepareHtml(html) }); editors.push(editor); return editor; }
beforeEach(() => {
    vi.clearAllMocks();
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} });
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: vi.fn(() => 'blob:editor-test') });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });
    Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
    Range.prototype.getBoundingClientRect = () => new DOMRect(0, 0, 0, 0);
    Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
    HTMLElement.prototype.scrollIntoView = vi.fn();
});
afterEach(() => { cleanup(); editors.splice(0).forEach(editor => editor.destroy()); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it.each([['长需求', originalHtml], ['嵌套表格历史需求', tableHtml]])('loads %s without losing visible text, links, media or table cells after edit', (_name, html) => {
    const editor = makeEditor(html);
    const before = prepareHtml(html);
    const saved = editor.getHTML();
    expect(() => assertContentPreserved(before, saved)).not.toThrow();
    const source = new DOMParser().parseFromString(before, 'text/html');
    const actual = new DOMParser().parseFromString(saved, 'text/html');
    expect(Array.from(actual.querySelectorAll('a')).map(x => x.href)).toEqual(Array.from(source.querySelectorAll('a')).map(x => x.href));
    editor.commands.insertContent('新增内容');
    expect(editor.getHTML()).toContain('新增内容');
});
it('preserves old task checkboxes, colors, media dimensions and merged cells on round trip', () => {
    const editor = makeEditor('<p style="text-align:right"><span style="color:rgb(225,60,57);background-color:yellow">彩色</span></p><div data-w-e-type="todo" data-checked="true">待办</div><p><img src="https://example.com/a.png" width="120" height="80"></p><video src="https://example.com/a.mp4" poster="https://example.com/p.png" controls></video><table><tr><td colspan="2" rowspan="2">合并</td></tr><tr></tr></table>');
    const doc = new DOMParser().parseFromString(serializeHtml(editor.getHTML()), 'text/html');
    expect(doc.querySelector('input')?.hasAttribute('checked')).toBe(true);
    expect(doc.querySelector('img')?.getAttribute('width')).toBe('120');
    expect(doc.querySelector('video')?.getAttribute('poster')).toContain('p.png');
    expect(doc.querySelector('td')?.getAttribute('colspan')).toBe('2');
    expect(doc.querySelector('span')?.getAttribute('style')).toContain('color');
});
it('loads old <p><br></p> blank lines as one empty paragraph while keeping in-paragraph line breaks', () => {
    const editor = makeEditor('<p>a</p><p><br></p><p>b<br>c</p>');
    const paragraphs = editor.view.dom.querySelectorAll(':scope > p');
    expect(paragraphs).toHaveLength(3);
    expect(paragraphs[1].querySelectorAll('br:not(.ProseMirror-trailingBreak)')).toHaveLength(0);
    expect(editor.getHTML()).toBe('<p>a</p><p></p><p>b<br>c</p>');
});
it('does not normalize stored HTML when opened and saved without an edit', async () => {
    const ref = createRef<RichTextEditorHandle>();
    const onChange = vi.fn();
    const original = '<p><b>原始格式</b></p>';
    render(<RichTextEditor ref={ref} value={original} onChange={onChange} />);
    await screen.findByRole('textbox', { name: '富文本编辑器' });
    expect(await ref.current!.getHtmlAfterUploads()).toBe(original);
    expect(onChange).not.toHaveBeenCalled();
});
it('executes actual formatting commands while keeping the compact toolbar', async () => {
    const ref = createRef<RichTextEditorHandle>();
    render(<RichTextEditor ref={ref} value="<p>格式</p>" />);
    const el = await screen.findByRole('textbox', { name: '富文本编辑器' });
    fireEvent.focus(el);
    fireEvent.click(screen.getByRole('button', { name: '加粗' }));
    expect(screen.getByRole('button', { name: '加粗' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByRole('toolbar', { name: '文本编辑工具' })).toBeTruthy();
});
it('recognizes slash commands only in an editable paragraph and not in code or URLs', () => {
    const editor = makeEditor('<p>/table</p>');
    editor.commands.setTextSelection(7);
    expect(getSlashState(editor)?.query).toBe('table');
    editor.commands.setContent('<p>https://example.com/test</p>'); editor.commands.setTextSelection(25);
    expect(getSlashState(editor)).toBeNull();
    editor.commands.setContent('<pre><code>/table</code></pre>'); editor.commands.setTextSelection(7);
    expect(getSlashState(editor)).toBeNull();
});
it('blocks saving when a media upload fails, then retries through the real upload boundary', async () => {
    const ref = createRef<RichTextEditorHandle>();
    let rejectUpload!: (reason: Error) => void;
    request.post.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectUpload = reject; }));
    request.post.mockResolvedValueOnce({ data: { url: 'https://example.com/upload.png' } });
    render(<RichTextEditor ref={ref} projectId="project-1" value="<p>描述</p>" />);
    await screen.findByRole('textbox', { name: '富文本编辑器' });
    fireEvent.change(screen.getByLabelText('选择上传图片'), { target: { files: [new File(['x'], 'x.png', { type: 'image/png' })] } });
    expect(request.post).toHaveBeenCalledWith('/api/projects/materials', expect.any(FormData), expect.objectContaining({ signal: expect.any(AbortSignal) }));
    await act(async () => rejectUpload(new Error('网络失败')));
    await screen.findByRole('button', { name: '重试' });
    await expect(ref.current!.getHtmlAfterUploads()).rejects.toThrow('媒体上传失败');
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(request.post).toHaveBeenCalledTimes(2));
    await waitFor(async () => expect(await ref.current!.getHtmlAfterUploads()).toContain('https://example.com/upload.png'));
});
it('waits for an in-flight upload before returning saveable HTML', async () => {
    const ref = createRef<RichTextEditorHandle>(); let resolveUpload!: (value: unknown) => void;
    request.post.mockImplementation(() => new Promise(resolve => { resolveUpload = resolve; }));
    render(<RichTextEditor ref={ref} value="<p>描述</p>" />);
    await screen.findByRole('textbox', { name: '富文本编辑器' });
    fireEvent.change(screen.getByLabelText('选择上传图片'), { target: { files: [new File(['x'], 'x.png', { type: 'image/png' })] } });
    let settled = false; const saving = ref.current!.getHtmlAfterUploads().then(html => { settled = true; return html; });
    await Promise.resolve(); expect(settled).toBe(false);
    await act(async () => resolveUpload({ data: { url: 'https://example.com/done.png' } }));
    expect(await saving).toContain('https://example.com/done.png');
    expect(await saving).not.toContain('blob:');
});

it('saves through the real requirement description panel optimistically', async () => {
    let finish!: () => void;
    const onPatch = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
    // StrictMode 会模拟卸载再挂载，覆盖保存状态在重新挂载后仍能更新。
    render(<StrictMode><RequirementDescriptionPanelV5 req={{ id: 'req-tiptap', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} /></StrictMode>);
    fireEvent.click(screen.getByRole('button', { name: '编辑需求描述' }));
    const input = await screen.findByRole('textbox', { name: '请输入需求描述' });
    fireEvent.paste(input, { clipboardData: { files: [], getData: (type: string) => type === 'text/plain' ? '# 新描述' : '' } });
    fireEvent.mouseDown(document.body);
    await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ description: expect.stringContaining('<h1') }));
    // 不等持久化即回到预览，右上角显示保存中，完成后显示已保存
    await waitFor(() => expect(screen.queryByRole('textbox', { name: '请输入需求描述' })).toBeNull());
    expect(screen.getByText('保存中…')).toBeTruthy();
    await act(async () => finish());
    await waitFor(() => expect(screen.getByText('已保存')).toBeTruthy());
});
it('does not save a temporary media URL through requirement auto-save', async () => {
    let complete!: (value: unknown) => void;
    request.post.mockImplementation(() => new Promise(resolve => { complete = resolve; }));
    const onPatch = vi.fn().mockResolvedValue(undefined);
    render(<RequirementDescriptionPanelV5 req={{ id: 'req-upload', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑需求描述' }));
    await screen.findByRole('textbox', { name: '请输入需求描述' });
    fireEvent.change(screen.getByLabelText('选择上传图片'), { target: { files: [new File(['x'], 'x.png', { type: 'image/png' })] } });
    fireEvent.mouseDown(document.body);
    // 等待上传期间由编辑器提示「媒体上传中…」，上传完成后才进入保存中
    await screen.findByText('媒体上传中…');
    expect(screen.queryByText('保存中…')).toBeNull();
    expect(onPatch).not.toHaveBeenCalled();
    await act(async () => complete({ data: { url: 'https://example.com/final.png' } }));
    await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ description: expect.stringContaining('https://example.com/final.png') }));
    expect(onPatch.mock.calls[0][0].description).not.toContain('blob:');
});

it('filters slash commands, executes with Enter, undoes, and dismisses with Escape', async () => {
    const ref = createRef<RichTextEditorHandle>();
    render(<RichTextEditor ref={ref} value="<p></p>" />);
    const input = await screen.findByRole('textbox', { name: '富文本编辑器' });
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.commands.insertContent('/table'); });
    await screen.findByRole('listbox', { name: '编辑命令' });
    expect(screen.getAllByRole('option')).toHaveLength(1);
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(editor.getHTML()).toContain('<table');
    expect(editor.getText()).not.toContain('/table');
    act(() => { editor.commands.setContent('<p>/标题</p>'); editor.commands.setTextSelection(4); });
    await screen.findByRole('listbox', { name: '编辑命令' });
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(await ref.current!.getHtmlAfterUploads()).toContain('/标题');
});
it('closes the slash menu before Escape discards an inline description draft', async () => {
    const onPatch = vi.fn();
    render(<RequirementDescriptionPanelV5 req={{ id: 'req-esc', description: '' } as Requirement} onPatch={onPatch} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑需求描述' }));
    const input = await screen.findByRole('textbox', { name: '请输入需求描述' });
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.commands.insertContent('/table'); });
    await screen.findByRole('listbox', { name: '编辑命令' });
    fireEvent.keyDown(input, { key: 'Escape', keyCode: 27 });
    expect(screen.queryByRole('listbox', { name: '编辑命令' })).toBeNull();
    expect(screen.getByRole('textbox', { name: '请输入需求描述' })).toBe(input);
    fireEvent.keyDown(input, { key: 'Escape', keyCode: 27 });
    expect(screen.queryByRole('textbox', { name: '请输入需求描述' })).toBeNull();
    expect(onPatch).not.toHaveBeenCalled();
});

it('reopens serialized task lists without nesting duplicate lists or changing checked state', () => {
    const first = makeEditor('<div data-w-e-type="todo" data-checked="true">待办内容</div>');
    const saved = serializeHtml(first.getHTML());
    expect(sanitizeRichTextHtml(saved)).not.toContain('&lt;label');
    expect(sanitizeRichTextHtml(saved)).not.toContain('<label');
    const second = makeEditor(saved);
    const doc = new DOMParser().parseFromString(serializeHtml(second.getHTML()), 'text/html');
    expect(doc.querySelectorAll('ul')).toHaveLength(1);
    expect(doc.querySelector('input')?.hasAttribute('checked')).toBe(true);
    expect(doc.body.textContent).toBe('待办内容');
});

it('closes toolbar panels with Escape while the editor retains focus after a pointer action', async () => {
    render(<RichTextEditor value="<p>描述</p>" />);
    const input = await screen.findByRole('textbox', { name: '富文本编辑器' });
    fireEvent.mouseDown(screen.getByRole('button', { name: '正文' }));
    fireEvent.click(screen.getByRole('button', { name: '正文' }));
    expect(screen.getByRole('group', { name: '标题格式' })).toBeTruthy();
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByRole('group', { name: '标题格式' })).toBeNull();
});

it('saves tables without leaking colgroup markup into preview and retains resized column widths', () => {
    const editor = makeEditor('<table><colgroup><col width="180"><col width="240"></colgroup><tbody><tr><th>A</th><th>B</th></tr><tr><td>C</td><td>D</td></tr></tbody></table>');
    const saved = serializeHtml(editor.getHTML());
    expect(saved).not.toContain('<colgroup');
    expect(saved).toContain('data-colwidth="180"');
    expect(sanitizeRichTextHtml(saved)).not.toContain('&lt;col');
    const reopened = makeEditor(saved);
    expect(reopened.getHTML()).toContain('colwidth="180"');
    expect(reopened.getHTML()).toContain('colwidth="240"');
    expect(compatibleEditorHtml('<pre><code>&lt;colgroup&gt;示例&lt;/colgroup&gt;</code></pre>')).toContain('&lt;colgroup&gt;');
});

it('pastes native Tiptap task markup without leaking label tags and preserves checked state', () => {
    const editor = makeEditor('<ul data-type="taskList"><li data-type="taskItem" data-checked="true"><label><input type="checkbox" checked><span></span></label><div><p>复制的待办</p></div></li></ul>');
    expect(editor.getText().trim()).toBe('复制的待办');
    expect(editor.getHTML()).toContain('data-checked="true"');
    expect(sanitizeRichTextHtml(serializeHtml(editor.getHTML()))).not.toContain('&lt;label');
});

it('keeps every file when multiple images are inserted before either upload finishes', async () => {
    let sequence = 0;
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: vi.fn(() => `blob:multi-${++sequence}`) });
    const pending: Array<(value: unknown) => void> = [];
    request.post.mockImplementation(() => new Promise(resolve => pending.push(resolve)));
    const ref = createRef<RichTextEditorHandle>();
    render(<RichTextEditor ref={ref} value="<p>批量图片</p>" />);
    await screen.findByRole('textbox', { name: '富文本编辑器' });
    fireEvent.change(screen.getByLabelText('选择上传图片'), { target: { files: [new File(['a'], 'a.png', { type: 'image/png' }), new File(['b'], 'b.png', { type: 'image/png' })] } });
    // 行内图片旁的 ProseMirror-separator 是内核占位元素，不计入图片数。
    expect(document.querySelectorAll('.crte-content img:not(.ProseMirror-separator)')).toHaveLength(2);
    const saving = ref.current!.getHtmlAfterUploads();
    await act(async () => { pending[1]({ data: { url: 'https://example.com/b.png' } }); pending[0]({ data: { url: 'https://example.com/a.png' } }); });
    const doc = new DOMParser().parseFromString(await saving, 'text/html');
    expect(Array.from(doc.images).map(image => image.src)).toEqual(['https://example.com/a.png', 'https://example.com/b.png']);
});

it('renders editable task items with the scoped layout marker and Chinese checkbox label', async () => {
    render(<RichTextEditor value='<ul data-type="taskList"><li data-type="taskItem" data-checked="true"><div><p>测试待办</p></div></li></ul>' />);
    const checkbox = await screen.findByRole('checkbox', { name: '待办：测试待办' });
    expect(checkbox.closest('li')?.getAttribute('data-type')).toBe('taskItem');
    expect((checkbox as HTMLInputElement).checked).toBe(true);
});

it('does not copy preview column widths as stale cell styles when cells merge and split', () => {
    const editor = makeEditor('<table style="width:400px"><tr><td data-colwidth="180" style="width:180px;background-color:yellow"><p>A</p></td><td data-colwidth="220" style="width:220px"><p>B</p></td></tr></table>');
    const positions: number[] = [];
    editor.state.doc.descendants((node, pos) => { if (node.type.name === 'tableCell') positions.push(pos); });
    editor.commands.setCellSelection({ anchorCell: positions[0], headCell: positions[1] });
    editor.commands.mergeCells(); editor.commands.splitCell();
    const doc = new DOMParser().parseFromString(serializeHtml(editor.getHTML()), 'text/html');
    // 单行表拆分出的第二格由 ProseMirror 使用自动列宽；不能继承第一格的180px预览样式。
    expect(Array.from(doc.querySelectorAll('td')).map(cell => cell.style.width)).toEqual(['180px', '']);
    expect(doc.querySelector('td')?.style.backgroundColor).toBe('yellow');
});

it('selection bubble menu does not cause an endless render loop', async () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(<RichTextEditor value="<p>选中这段文字</p>" />);
    const input = await screen.findByRole('textbox', { name: '富文本编辑器' });
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.commands.setTextSelection({ from: 1, to: 4 }); });
    act(() => { editor.commands.toggleBold(); });
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 50)); });
    // BubbleMenu 的 options / shouldShow 引用不稳定时会与编辑器事务互相触发，出现无限重渲染
    expect(errors.mock.calls.some(call => String(call[0]).includes('Maximum update depth'))).toBe(false);
    errors.mockRestore();
});
it('edits the requirement description inline without a fixed toolbar or frame, showing status in the content corner', async () => {
    render(<RequirementDescriptionPanelV5 req={{ id: 'req-seamless', description: '<p>原描述</p>' } as Requirement} onPatch={vi.fn()} />);
    expect(screen.queryByText('编辑')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑需求描述' }), { clientX: 10, clientY: 10 });
    const input = await screen.findByRole('textbox', { name: '请输入需求描述' });
    const root = input.closest('.crte');
    expect(root?.classList.contains('crte-seamless')).toBe(true);
    expect(root?.querySelector('.crte-toolbar')).toBeNull();
    expect(root?.querySelector(':scope > .crte-notices')).not.toBeNull();
});
it('hints the slash menu on an empty document and on the current empty top-level line in seamless mode', async () => {
    const empty = render(<RichTextEditor variant="seamless" placeholder="请输入需求描述" value="" />);
    const blank = await screen.findByRole('textbox', { name: '请输入需求描述' });
    expect(blank.querySelector('p')?.getAttribute('data-placeholder')).toBe('请输入需求描述，输入 / 快速插入内容');
    empty.unmount();
    render(<RichTextEditor variant="seamless" placeholder="请输入需求描述" value="<p>已有内容</p><p></p>" />);
    const input = await screen.findByRole('textbox', { name: '请输入需求描述' });
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.commands.focus('end'); });
    const paragraphs = input.querySelectorAll('p');
    expect(paragraphs[1].getAttribute('data-placeholder')).toBe('输入 / 快速插入内容');
    expect(paragraphs[0].hasAttribute('data-placeholder')).toBe(false);
});
it.each([['有内容', '<p>原描述</p>'], ['原本为空', '']])('exits an unchanged description (%s) without save status or a required-field error', async (_name, description) => {
    const onPatch = vi.fn().mockResolvedValue(undefined);
    render(<RequirementDescriptionPanelV5 req={{ id: `req-unchanged-${description.length}`, description } as Requirement} onPatch={onPatch} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑需求描述' }));
    await screen.findByRole('textbox', { name: '请输入需求描述' });
    fireEvent.mouseDown(document.body);
    await waitFor(() => expect(screen.queryByRole('textbox', { name: '请输入需求描述' })).toBeNull());
    expect(screen.queryByText('保存中…')).toBeNull();
    expect(screen.queryByText('已保存')).toBeNull();
    expect(screen.queryByText('请输入需求描述')).toBeNull();
    expect(onPatch).not.toHaveBeenCalled();
});

const MARKDOWN_DOC = '# 标题\n\n在 Next.js 中：\n\n1.  使用 `<Link>` 组件\n2.  使用 `useRouter`\n\n- [x] 已完成\n\n| a | b |\n| --- | --- |\n| 1 | 2 |\n\n```javascript\nconst a = 1\n```\n';
it('edits a markdown document with the same editor and saves markdown, keeping lists, tasks, tables and code', async () => {
    const ref = createRef<RichTextEditorHandle>();
    const onChange = vi.fn();
    const { container } = render(<RichTextEditor ref={ref} format="markdown" variant="seamless" value={MARKDOWN_DOC} onChange={onChange} placeholder="输入正文" />);
    const input = await screen.findByRole('textbox', { name: '输入正文' });
    expect(container.querySelector('.crte')?.className).toContain('crte-markdown markdown-typography');
    expect(input.querySelectorAll('ol > li')).toHaveLength(2);
    // 未修改时原样返回，不把文档重新排版。
    expect(await ref.current!.getHtmlAfterUploads()).toBe(MARKDOWN_DOC);
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.chain().focus('end').insertContent({ type: 'paragraph', content: [{ type: 'text', text: '新增段落' }] }).run(); });
    const saved = await ref.current!.getHtmlAfterUploads();
    expect(saved).toMatch(/1\. 使用 `<Link>` 组件\n2\. 使用 `useRouter`/);
    expect(saved).toContain('- [x] 已完成');
    expect(saved).toMatch(/\| 1 +\| 2 +\|/);
    expect(saved).toContain('```javascript\nconst a = 1\n```');
    expect(saved).toContain('新增段落');
    expect(saved).not.toMatch(/<(p|ol|ul|li|table|pre)[ >]/);
    expect(onChange).toHaveBeenLastCalledWith(saved);
});
it('offers only markdown-expressible slash commands in markdown mode', async () => {
    render(<RichTextEditor format="markdown" value="" placeholder="输入正文" />);
    const input = await screen.findByRole('textbox', { name: '输入正文' });
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.commands.insertContent('/'); });
    await screen.findByRole('listbox', { name: '编辑命令' });
    expect(screen.queryByRole('option', { name: /视频/ })).toBeNull();
    expect(screen.getByRole('option', { name: /图片/ })).toBeTruthy();
});
it.each([
    ['HTML', '<div align="center">居中</div>\n'],
    ['脚注', '正文[^1]\n\n[^1]: 说明\n'],
    ['引用式链接', '[文档][doc]\n\n[doc]: https://example.com\n'],
])('blocks online editing of markdown containing %s instead of rewriting it', async (label, markdown) => {
    const onCancel = vi.fn();
    render(<RichTextEditor format="markdown" value={markdown} placeholder="输入正文" onCancel={onCancel} />);
    const input = await screen.findByRole('textbox', { name: '输入正文' });
    expect(await screen.findByText(new RegExp(`文档包含${label}`))).toBeTruthy();
    expect(input.getAttribute('contenteditable')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: '取消编辑' }));
    expect(onCancel).toHaveBeenCalled();
});
it('keeps an image-only markdown paragraph valid so the document stays editable', async () => {
    const ref = createRef<RichTextEditorHandle>();
    render(<RichTextEditor ref={ref} format="markdown" value={'前文\n\n![图](https://example.com/a.png)\n\n- ![列表图](https://example.com/b.png)\n\n后文\n'} placeholder="输入正文" />);
    const input = await screen.findByRole('textbox', { name: '输入正文' });
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    expect(() => editor.state.doc.check()).not.toThrow();
    expect(input.querySelector('p > img')).toBeTruthy();
    act(() => { editor.chain().focus('end').insertContent('追加').run(); });
    const saved = await ref.current!.getHtmlAfterUploads();
    expect(saved).toContain('![图](https://example.com/a.png)');
    expect(saved).toContain('- ![列表图](https://example.com/b.png)');
    expect(saved).toContain('后文追加');
});
it('keeps inline code inside links valid and round-trips it in markdown mode', async () => {
    const ref = createRef<RichTextEditorHandle>();
    render(<RichTextEditor ref={ref} format="markdown" value={'| API | 缓存 |\n| --- | --- |\n| [`<Link prefetch>`](https://example.com/link) | 是 |\n\n**`加粗代码`**\n'} placeholder="输入正文" />);
    const input = await screen.findByRole('textbox', { name: '输入正文' });
    const editor = (input as HTMLElement & { editor: Editor }).editor;
    expect(() => editor.state.doc.check()).not.toThrow();
    act(() => { editor.chain().focus('end').insertContent({ type: 'paragraph', content: [{ type: 'text', text: '追加' }] }).run(); });
    const saved = await ref.current!.getHtmlAfterUploads();
    expect(saved).toContain('[`<Link prefetch>`](https://example.com/link)');
    expect(saved).toContain('**`加粗代码`**');
});

it('clears an edited form field when the form resets its value, while keeping controlled echoes intact', async () => {
    const ref = createRef<RichTextEditorHandle>();
    const changed = vi.fn();
    const view = render(<RichTextEditor ref={ref} value="" onChange={changed} placeholder="描述" />);
    const editable = view.container.querySelector('.tiptap') as HTMLElement;
    const editor = (editable as any).editor as Editor;
    act(() => { editor.commands.insertContent('草稿'); });
    const draft = changed.mock.calls[changed.mock.calls.length - 1]?.[0] as string;
    expect(draft).toContain('草稿');
    // 受控回传同一值：不重建内容
    view.rerender(<RichTextEditor ref={ref} value={draft} onChange={changed} placeholder="描述" />);
    expect(await ref.current!.getHtmlAfterUploads()).toContain('草稿');
    // 表单重置为空：清空编辑器，再次保存得到空值
    view.rerender(<RichTextEditor ref={ref} value="" onChange={changed} placeholder="描述" />);
    await waitFor(() => expect(editable.textContent).toBe(''));
    expect(await ref.current!.getHtmlAfterUploads()).toBe('');
});

it('shows the same failed-image placeholder in preview and editor without changing saved html', async () => {
    const html = '<ul><li><p>截图</p></li><li><p><img src="https://expired.example/a.png" alt=""></p></li></ul>';
    const { container, unmount } = render(<InlineRichTextField ownerId="r1" value={html} placeholder="描述" ariaLabel="编辑描述" persist={vi.fn()} />);
    const previewImg = container.querySelector('.crte-preview img')!;
    fireEvent.error(previewImg);
    expect(previewImg.getAttribute('data-load-error')).toBe('true');
    expect(previewImg.nextElementSibling?.className).toBe('crte-image-fallback');
    expect(screen.getByRole('img', { name: '图片加载失败' })).toBeTruthy();
    unmount();

    // 进入编辑重建图片时尚未重新请求失败（complete=false），按已失败地址直接显示占位，不等 error。
    vi.spyOn(HTMLImageElement.prototype, 'complete', 'get').mockReturnValue(false);
    const ref = createRef<RichTextEditorHandle>();
    const view = render(<RichTextEditor ref={ref} value={html} />);
    const editorImg = await waitFor(() => view.container.querySelector<HTMLImageElement>('.tiptap img:not(.ProseMirror-separator)')!);
    const holder = editorImg.closest('[data-resize-container]')!;
    expect(holder.getAttribute('data-load-error')).toBe('true');
    fireEvent.error(editorImg);
    expect(holder.querySelectorAll('.crte-image-fallback')).toHaveLength(1);
    fireEvent.error(editorImg);
    expect(holder.querySelectorAll('.crte-image-fallback')).toHaveLength(1);
    const saved = await ref.current!.getHtmlAfterUploads();
    expect(saved).toContain('<img src="https://expired.example/a.png" alt="">');
    expect(saved).not.toContain('crte-image-fallback');
});

it('lets a rejected description save be discarded back to the saved content', async () => {
    const onPatch = vi.fn().mockRejectedValue(new Error('需求已完成，不允许修改'));
    render(<RequirementDescriptionPanelV5 req={{ id: 'req-rejected', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑需求描述' }));
    const input = await screen.findByRole('textbox', { name: '请输入需求描述' });
    fireEvent.paste(input, { clipboardData: { files: [], getData: (type: string) => type === 'text/plain' ? '新描述' : '' } });
    fireEvent.mouseDown(document.body);
    await screen.findByText('保存失败：需求已完成，不允许修改');
    expect(screen.queryByRole('button', { name: '继续编辑' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '放弃修改' }));
    await waitFor(() => expect(screen.queryByText('保存失败：需求已完成，不允许修改')).toBeNull());
    expect(screen.getByText('原描述')).toBeTruthy();
    expect(screen.queryByText('新描述')).toBeNull();
});

it('keeps completed requirement descriptions read-only like the backend', () => {
    render(<RequirementDescriptionPanelV5 req={{ id: 'req-done', status: 'completed', description: '<p>已完成描述</p>' } as Requirement} onPatch={vi.fn()} />);
    expect(screen.getByText('已完成描述')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '编辑需求描述' })).toBeNull();
});

it.each([
    ['<p>背景</p><ul><li><p>计划</p></li></ul>', 'UL'],
    ['<p>背景</p><ol><li><p>计划</p></li></ol>', 'OL'],
])('does not append an empty trailing paragraph after a final list %#', (html, tag) => {
    const editor = makeEditor(html);
    // TrailingNode 在事务后补节点，先派发一次空事务。
    editor.view.dispatch(editor.state.tr);
    expect(editor.view.dom.lastElementChild?.tagName).toBe(tag);
    expect(editor.getHTML()).toBe(html);
});
it('keeps a trailing paragraph after a final table so writing can continue below it', () => {
    const editor = makeEditor('<p>前文</p><table><tbody><tr><td><p>a</p></td></tr></tbody></table>');
    editor.view.dispatch(editor.state.tr);
    expect(editor.getHTML().endsWith('<p></p>')).toBe(true);
});

it('reuses one code block mount under StrictMode so the preview never paints an empty mount', () => {
    const create = document.createElement.bind(document);
    const created: HTMLElement[] = [];
    vi.spyOn(document, 'createElement').mockImplementation(((tag: string, options?: ElementCreationOptions) => {
        const element = create(tag, options);
        created.push(element);
        return element;
    }) as typeof document.createElement);
    const { container } = render(<StrictMode><RichTextHtmlPreview html={'<p>前文</p><pre><code>code</code></pre><p>后文</p>'} renderCodeBlock={code => <div className="crte-code">{code}</div>} /></StrictMode>);
    expect(created.filter(element => element.dataset.richTextCodeBlock)).toHaveLength(1);
    const mounts = container.querySelectorAll('[data-rich-text-code-block]');
    expect(mounts).toHaveLength(1);
    expect(mounts[0].querySelector('.crte-code')?.textContent).toBe('code');
    expect(container.querySelector(':scope > div > pre')).toBeNull();
});
