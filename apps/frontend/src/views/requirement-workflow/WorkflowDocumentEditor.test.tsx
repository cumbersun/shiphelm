import { readEditableManualDocument, saveEditedManualDocument } from './editableDocuments';
import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { WorkflowDocumentEditor } from './WorkflowDocumentEditor';
import { readWorkflowLocalDocument, overwriteWorkflowDocument } from './localDocuments';
import type { DocumentMaterial } from './runtimeApi';
const upload = vi.hoisted(() => ({ wait: vi.fn(async () => {}) }));
vi.mock('./editableDocuments', async original => ({ ...await original<typeof import('./editableDocuments')>(), readEditableManualDocument: vi.fn(), saveEditedManualDocument: vi.fn() }));
vi.mock('./localDocuments', () => ({ readWorkflowLocalDocument: vi.fn(), overwriteWorkflowDocument: vi.fn() }));
vi.mock('@/components/RichTextEditor', async () => {
    const React = await import('react');
    return { RichTextEditor: React.forwardRef(({ value, onChange, disabled }: any, ref) => {
        React.useImperativeHandle(ref, () => ({ getHtmlAfterUploads: async () => { await upload.wait(); return value; } }));
        return <textarea aria-label="富文本文档" disabled={disabled} value={value} onChange={e => onChange(e.target.value)} />;
    }) };
});
vi.mock('@gate/gate-ui', async original => ({ ...await original<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));
const material = { materialId: 'file', title: '方案.md', sourceType: 'LOCAL_FILE', localFileRef: { relativePath: 'docs/plan.md' } } as DocumentMaterial;
const close = vi.fn();
function mount(startInEditMode = true) {
    const client = new QueryClient(); client.setQueryData(['workflow-document', '/step', 'file', 'v1'], 'old');
    render(<QueryClientProvider client={client}><ThemeProvider><WorkflowDocumentEditor material={material} onClose={close} startInEditMode={startInEditMode} /></ThemeProvider></QueryClientProvider>);
    return client;
}
beforeEach(() => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ content: '# old', root: '/work', sha256: 'hash' });
    vi.mocked(overwriteWorkflowDocument).mockResolvedValue({ sha256: 'new' });
    upload.wait.mockResolvedValue(undefined);
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
test('preview header enters rich text and saves Markdown to the original file, then returns to preview', async () => {
    const client = mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '编辑文档' }));
    const editor = await screen.findByRole('textbox', { name: '富文本文档' });
    expect((editor as HTMLTextAreaElement).value).toContain('<h1>old</h1>');
    fireEvent.change(editor, { target: { value: '<h1>edited</h1>' } }); fireEvent.click(screen.getByRole('button', { name: '保存文档' }));
    await waitFor(() => expect(overwriteWorkflowDocument).toHaveBeenCalledExactlyOnceWith(material, '# edited', 'hash'));
    await screen.findByRole('heading', { name: 'edited' });
    expect(close).not.toHaveBeenCalled();
    expect(client.getQueryState(['workflow-document', '/step', 'file', 'v1'])?.isInvalidated).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '编辑文档' }));
    fireEvent.change(await screen.findByRole('textbox', { name: '富文本文档' }), { target: { value: '<p>next</p>' } });
    fireEvent.click(screen.getByRole('button', { name: '保存文档' }));
    await waitFor(() => expect(overwriteWorkflowDocument).toHaveBeenLastCalledWith(material, 'next', 'new'));
});
test('a conflicting save retains the draft, and cancelling changes requires confirmation', async () => {
    vi.mocked(overwriteWorkflowDocument).mockRejectedValue(new Error('原文件已被其他操作修改'));
    mount(); const editor = await screen.findByRole('textbox', { name: '富文本文档' });
    fireEvent.change(editor, { target: { value: '<p>draft</p>' } }); fireEvent.click(screen.getByRole('button', { name: '保存文档' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '保存文档' }).hasAttribute('disabled')).toBe(false));
    expect((editor as HTMLTextAreaElement).value).toBe('<p>draft</p>'); expect(close).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消编辑' }));
    expect(await screen.findByText('放弃未保存修改？')).toBeTruthy();
    expect(close).not.toHaveBeenCalled();
});
test('save waits for image upload and never writes when upload fails', async () => {
    let reject!: (e: Error) => void;
    upload.wait.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail; }));
    mount(); fireEvent.change(await screen.findByRole('textbox', { name: '富文本文档' }), { target: { value: '<p>draft</p>' } });
    fireEvent.click(screen.getByRole('button', { name: '保存文档' }));
    await waitFor(() => expect(upload.wait).toHaveBeenCalledOnce());
    expect(overwriteWorkflowDocument).not.toHaveBeenCalled();
    await act(async () => reject(new Error('图片上传失败')));
    expect(overwriteWorkflowDocument).not.toHaveBeenCalled();
    expect((screen.getByRole('textbox', { name: '富文本文档' }) as HTMLTextAreaElement).value).toBe('<p>draft</p>');
});
test('task Markdown defaults to the rich editor without a source textarea', async () => {
    vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ content: '- [x] task', root: '/work', sha256: 'hash' });
    mount(); const editor = await screen.findByRole('textbox', { name: '富文本文档' });
    expect((editor as HTMLTextAreaElement).value).toContain('data-w-e-type="todo"');
    expect(screen.queryByRole('textbox', { name: '文档内容' })).toBeNull();
});

test('manual file uses the same rich editor and keeps the saved reference for subsequent edits', async () => {
    const manual: DocumentMaterial = { ...material, sourceType: 'BROWSER_FILE', localFileRef: undefined, browserFile: { id: 'browser', name: 'manual.md', size: 5, sha256: 'old' } };
    const saved = { ...manual, contentVersion: 'new', browserFile: { ...manual.browserFile!, id: 'saved', sha256: 'new' } };
    vi.mocked(readEditableManualDocument).mockResolvedValue({ content: '# old', sha256: 'old' });
    vi.mocked(saveEditedManualDocument).mockResolvedValue(saved);
    const onSaved = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowDocumentEditor url="/step" material={manual} onClose={close} onSaved={onSaved} startInEditMode={false} /></ThemeProvider></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '编辑文档' }));
    fireEvent.change(await screen.findByRole('textbox', { name: '富文本文档' }), { target: { value: '<h1>edited</h1>' } });
    fireEvent.click(screen.getByRole('button', { name: '保存文档' }));
    await screen.findByRole('heading', { name: 'edited' });
    expect(saveEditedManualDocument).toHaveBeenCalledWith('/step', manual, '# edited', 'old');
    expect(onSaved).toHaveBeenCalledOnce();
    expect(overwriteWorkflowDocument).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '编辑文档' }));
    fireEvent.change(await screen.findByRole('textbox', { name: '富文本文档' }), { target: { value: '<p>next</p>' } });
    fireEvent.click(screen.getByRole('button', { name: '保存文档' }));
    await waitFor(() => expect(saveEditedManualDocument).toHaveBeenLastCalledWith('/step', saved, 'next', 'new'));
});
