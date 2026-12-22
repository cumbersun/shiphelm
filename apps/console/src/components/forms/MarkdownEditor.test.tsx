import { StrictMode, useState } from 'react';
import type { Editor } from '@tiptap/core';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MarkdownEditor } from './MarkdownEditor';

beforeAll(() => {
    Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
    Range.prototype.getBoundingClientRect = () => new DOMRect();
    HTMLElement.prototype.scrollIntoView = vi.fn();
});
function Harness({ initial = '', disabled = false, change = vi.fn() }: { initial?: string; disabled?: boolean; change?: (value: string) => void }) {
    const [value, setValue] = useState(initial);
    const [mode, setMode] = useState('edit');
    return <><MarkdownEditor id="body" value={value} onChange={text => { setValue(text); change(text); }} mode={mode} onModeChange={setMode} disabled={disabled} renderPreview={text => <pre data-testid="preview">{text}</pre>} /><output data-testid="value">{value}</output></>;
}
async function setup(initial = '', disabled = false) {
    render(<Harness initial={initial} disabled={disabled} />);
    const box = await screen.findByRole('textbox', { name: '公告正文' });
    const editor = (box as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.view.focus(); });
    return { box, editor };
}
const tab = (name: string) => fireEvent.mouseDown(screen.getByRole('tab', { name }), { button: 0, ctrlKey: false });

describe('Console slash Markdown editor', () => {
    it('offers slash commands without a top toolbar, filters in English and Chinese and inserts with keyboard', async () => {
        const { editor, box } = await setup();
        expect(screen.queryByRole('group', { name: '正文格式工具栏' })).toBeNull();
        act(() => { editor.commands.insertContent('/标题'); });
        expect(await screen.findByRole('listbox', { name: '编辑命令' })).toBeTruthy();
        expect(screen.getAllByRole('option')).toHaveLength(3);
        fireEvent.keyDown(box, { key: 'ArrowDown' });
        fireEvent.keyDown(box, { key: 'Enter' });
        act(() => { editor.commands.insertContent('更新说明'); });
        expect(screen.getByTestId('value').textContent).toContain('## 更新说明');
        expect(box.textContent).not.toContain('/标题');
        act(() => { editor.commands.setContent('<p>/table</p>'); editor.commands.setTextSelection(7); });
        expect(await screen.findByRole('option', { name: '表格' })).toBeTruthy();
        fireEvent.keyDown(box, { key: 'Enter' });
        expect(box.querySelector('table')).toBeTruthy();
        expect(screen.getByTestId('value').textContent).toContain('|');
        act(() => { editor.commands.undo(); });
        expect(box.querySelector('table')).toBeNull();
    });
    it('dismisses with Escape without deleting text and does not execute during IME or in code/URLs', async () => {
        const { editor, box } = await setup();
        act(() => { editor.commands.insertContent('/table'); });
        await screen.findByRole('listbox');
        fireEvent.keyDown(box, { key: 'Enter', isComposing: true });
        expect(box.querySelector('table')).toBeNull();
        fireEvent.keyDown(box, { key: 'Escape' });
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(box.textContent).toBe('/table');
        act(() => { editor.commands.setContent('<p>https://example.com/table</p>'); editor.commands.focus('end'); });
        expect(screen.queryByRole('listbox')).toBeNull();
        act(() => { editor.commands.setContent('<pre><code>/table</code></pre>'); editor.commands.focus('end'); });
        expect(screen.queryByRole('listbox')).toBeNull();
    });
    it('preserves source, table, list, code and image content across modes and emits edits synchronously', async () => {
        const change = vi.fn();
        const markdown = '## 更新\n\n- 列表\n\n| 名称 | 状态 |\n| --- | --- |\n| 公告 | 完成 |\n\n```js\nconst x = 1;\n```\n\n![截图](https://example.com/a.png)';
        render(<Harness initial={markdown} change={change} />);
        const box = await screen.findByRole('textbox', { name: '公告正文' });
        const editor = (box as HTMLElement & { editor: Editor }).editor;
        expect(change).not.toHaveBeenCalled();
        expect(box.querySelector('table')?.textContent).toContain('完成');
        expect(box.querySelector('li')?.textContent).toBe('列表');
        expect(box.querySelector('pre')?.textContent).toContain('const x');
        expect(box.querySelector('img[src]')?.getAttribute('src')).toContain('a.png');
        act(() => { editor.commands.focus('start'); editor.commands.insertContent('新增'); });
        expect(screen.getByTestId('value').textContent).toContain('新增');
        tab('源码');
        const source = screen.getByRole('textbox', { name: '公告 Markdown 源码' });
        expect((source as HTMLTextAreaElement).value).toContain('https://example.com/a.png');
        fireEvent.change(source, { target: { value: '**调整**\n\n- 保留' } });
        tab('编辑');
        expect(screen.getByRole('textbox', { name: '公告正文' }).querySelector('strong')?.textContent).toBe('调整');
        tab('预览');
        expect(screen.getByTestId('preview').textContent).toContain('- 保留');
    });
    it('supports pointer selection and validates links without losing the draft', async () => {
        const { editor } = await setup();
        act(() => { editor.commands.insertContent('/链接'); });
        fireEvent.mouseDown(await screen.findByRole('option', { name: '链接' }));
        fireEvent.click(screen.getByRole('option', { name: '链接' }));
        fireEvent.change(screen.getByLabelText('链接地址'), { target: { value: 'javascript:alert(1)' } });
        fireEvent.click(screen.getByRole('button', { name: '插入' }));
        expect(screen.getByRole('alert').textContent).toContain('http');
        fireEvent.change(screen.getByLabelText('链接地址'), { target: { value: 'https://example.com/help' } });
        fireEvent.click(screen.getByRole('button', { name: '插入' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(screen.getByTestId('value').textContent).toContain('https://example.com/help');
    });
    it('keeps disabled documents read-only and mounts one editor in StrictMode', async () => {
        const { rerender } = render(<StrictMode><Harness key="new" initial="## 原文" /></StrictMode>);
        expect(await screen.findAllByRole('textbox', { name: '公告正文' })).toHaveLength(1);
        rerender(<StrictMode><Harness key="saved" initial="## 原文" disabled /></StrictMode>);
        const box = await screen.findByRole('textbox', { name: '公告正文' });
        expect(box.getAttribute('contenteditable')).toBe('false');
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(box.textContent).toBe('原文');
    });
});

describe('selection and image interactions', () => {
    it('formats selected text and edits its link without replacing the label', async () => {
        const { editor } = await setup('发布说明');
        act(() => { editor.commands.setTextSelection({ from: 1, to: 5 }); });
        fireEvent.mouseDown(await screen.findByRole('button', { name: '加粗' }));
        fireEvent.click(screen.getByRole('button', { name: '加粗' }));
        expect(screen.getByTestId('value').textContent).toBe('**发布说明**');
        fireEvent.click(screen.getByRole('button', { name: '编辑链接' }));
        fireEvent.change(screen.getByLabelText('链接地址'), { target: { value: 'https://example.com/release' } });
        fireEvent.click(screen.getByRole('button', { name: '插入' }));
        expect(screen.getByTestId('value').textContent).toContain('发布说明');
        expect(screen.getByTestId('value').textContent).toContain('https://example.com/release');
    });
    it('pastes images at the insertion point, continues typing, and only emits persistent URLs', async () => {
        vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:test-upload'), revokeObjectURL: vi.fn() }));
        let finish!: (value: Response) => void;
        const fetch = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => new Promise<Response>(resolve => { finish = resolve; })); vi.stubGlobal('fetch', fetch);
        const blocking = vi.fn(); let value = '';
        render(<MarkdownEditor id="upload" value="" onChange={text => { value = text; }} mode="edit" onModeChange={vi.fn()} onUploadBlockingChange={blocking} renderPreview={text => text} />);
        const box = await screen.findByRole('textbox', { name: '公告正文' }); const editor = (box as HTMLElement & { editor: Editor }).editor;
        fireEvent.paste(box, { clipboardData: { getData: () => '', files: [new File(['png'], 'screenshot.png', { type: 'image/png' })] } });
        expect(blocking).toHaveBeenLastCalledWith(true);
        expect(value).not.toContain('blob:');
        await screen.findByText('screenshot.png · 上传中…');
        act(() => { editor.commands.focus('end'); editor.commands.insertContent('继续输入'); });
        await act(async () => { finish(new Response(JSON.stringify({data:{url:'https://example.com/image.png'}}), {status:200})); });
        await waitFor(() => expect(blocking).toHaveBeenLastCalledWith(false));
        expect(value).toContain('![screenshot.png](https://example.com/image.png)');
        expect(value).toContain('继续输入'); expect(value).not.toContain('blob:');
        expect(fetch.mock.calls[0][0]).toBe('/api/projects/materials');
        vi.unstubAllGlobals();
    });
    it('allows failed uploads to retry or cancel and ignores late results after removal', async () => {
        vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:failed-upload');
        let finish!: (value: Response) => void;
        const request = vi.fn().mockRejectedValueOnce(new Error('网络中断')).mockImplementation(() => new Promise<Response>(resolve => { finish = resolve; }));
        vi.stubGlobal('fetch', request);
        const { box } = await setup('原有正文');
        fireEvent.paste(box, { clipboardData: { getData: () => '', files: [new File(['png'], '失败.png', {type:'image/png'})] } });
        fireEvent.click(await screen.findByRole('button', {name:'重试'}));
        await screen.findByText('失败.png · 上传中…');
        fireEvent.click(screen.getByRole('button', {name:'移除'}));
        await act(async () => { finish(new Response(JSON.stringify({data:{url:'https://example.com/late.png'}}), {status:200})); });
        expect(box.querySelector('img')).toBeNull();
        expect(screen.getByTestId('value').textContent).toContain('原有正文');
        expect(screen.getByTestId('value').textContent).not.toContain('late.png');
        vi.unstubAllGlobals();
    });
});
