import './preservedMarkdownModule';
import { forwardRef, useImperativeHandle, useRef, useState } from 'react';
import { RichTextEditor, type RichTextEditorHandle } from '@/components/RichTextEditor';
import { RichTextEditorBoundary } from '@/components/RichTextEditorBoundary';
import { documentToEditorHtml, editorHtmlToDocument } from './documentRichText';

export interface WorkflowRichTextHandle { getDocument: () => Promise<string> }
export const WorkflowRichTextEditor = forwardRef<WorkflowRichTextHandle, { value: string; onChange: (value: string) => void; disabled: boolean; projectId?: string | null }>(function WorkflowRichTextEditor({ value, onChange, disabled, projectId }, ref) {
    const editor = useRef<RichTextEditorHandle>(null);
    const [html, setHtml] = useState(() => documentToEditorHtml(value));
    const original = useRef(value);
    const normalizedOriginal = useRef(editorHtmlToDocument(html));
    const lastDocument = useRef(normalizedOriginal.current);
    const [failed, setFailed] = useState(false);
    useImperativeHandle(ref, () => ({ getDocument: async () => {
        if (failed || !editor.current) throw new Error('编辑器尚未就绪或已异常，请保留草稿后重试');
        const document = editorHtmlToDocument(await editor.current.getHtmlAfterUploads());
        return document === normalizedOriginal.current ? original.current : document;
    } }), [failed]);
    return <RichTextEditorBoundary onError={() => setFailed(true)} fallback={<p role="alert">编辑器异常，已阻止保存。请保留编辑内容后重新打开。</p>}>
        <RichTextEditor ref={editor} value={html} projectId={projectId} disabled={disabled} minHeight={420} autoFocus onChange={next => {
            setHtml(next);
            const document = editorHtmlToDocument(next);
            if (document !== lastDocument.current) {
                lastDocument.current = document;
                onChange(document === normalizedOriginal.current ? original.current : document);
            }
        }} />
    </RichTextEditorBoundary>;
});
