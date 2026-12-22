import { useEffect, useRef, useState } from 'react';
import { Node, type Editor } from '@tiptap/core';
import { uploadImage, validateImage } from './image-upload';

// Local-only nodes never serialize blob URLs into the saved Markdown document.
export const UploadPlaceholder = Node.create({
    name: 'uploadPlaceholder', group: 'block', atom: true, selectable: true,
    addAttributes: () => ({ uploadId: { default: '' }, src: { default: '' }, name: { default: '' }, status: { default: 'pending' } }),
    parseHTML: () => [],
    renderHTML: ({ node }) => ['figure', { class: 'markdown-image-placeholder', 'data-upload-id': node.attrs.uploadId },
        ['img', { src: node.attrs.src, alt: node.attrs.name }], ['figcaption', {}, node.attrs.status === 'error' ? '图片上传失败，请重试或移除' : '图片上传中…']],
    renderMarkdown: () => '',
});
interface Upload { id: string; file: File; src: string; controller: AbortController; status: 'pending' | 'error' | 'done' | 'removed'; error: string; url?: string }
export function useImageUploads(editor: Editor | null, onBlockingChange?: (blocking: boolean) => void) {
    const jobs = useRef(new Map<string, Upload>());
    const mounted = useRef(false);
    const callback = useRef(onBlockingChange); callback.current = onBlockingChange;
    const [active, setActive] = useState<Upload[]>([]);
    const [message, setMessage] = useState('');
    const refreshRef = useRef(() => {});
    useEffect(() => {
        if (!editor) return;
        mounted.current = true;
        const refresh = () => {
            if (!mounted.current || editor.isDestroyed) return;
            const present: Upload[] = []; const tr = editor.state.tr;
            const nodes: { pos: number; size: number; attrs: Record<string, unknown>; job: Upload | undefined }[] = [];
            editor.state.doc.descendants((node, pos) => {
                if (node.type.name === 'uploadPlaceholder') nodes.push({ pos, size: node.nodeSize, attrs: node.attrs, job: jobs.current.get(node.attrs.uploadId) });
            });
            for (const { pos, size, attrs, job } of nodes.reverse()) {
                if (!job || job.status === 'removed') tr.delete(pos, pos + size);
                else if (job.status === 'done') tr.replaceWith(pos, pos + size, editor.schema.nodes.image.create({ src: job.url, alt: job.file.name }));
                else {
                    present.unshift(job);
                    if (attrs.status !== job.status) tr.setNodeMarkup(pos, undefined, { ...attrs, status: job.status });
                }
            }
            if (tr.docChanged) editor.view.dispatch(tr.setMeta('addToHistory', false));
            setActive(present); callback.current?.(present.length > 0);
        };
        refreshRef.current = refresh;
        const update = () => queueMicrotask(refresh);
        editor.on('transaction', update);
        refresh();
        return () => {
            mounted.current = false; editor.off('transaction', update);
            for (const job of jobs.current.values()) { job.controller.abort(); URL.revokeObjectURL(job.src); }
            jobs.current.clear();
        };
    }, [editor]);
    const run = async (job: Upload) => {
        job.status = 'pending'; job.error = ''; job.controller = new AbortController(); refreshRef.current();
        try {
            const url = await uploadImage(job.file, job.controller.signal);
            if (!mounted.current || job.controller.signal.aborted) return;
            job.url = url; job.status = 'done';
        } catch (error) {
            if (!mounted.current || job.controller.signal.aborted) return;
            job.status = 'error'; job.error = error instanceof Error ? error.message : '图片上传失败，请重试';
        }
        refreshRef.current();
    };
    const add = (files: File[]) => {
        if (!editor?.isEditable) return;
        setMessage('');
        for (const file of files) {
            try { validateImage(file); } catch (error) { setMessage((error as Error).message); continue; }
            const id = crypto.randomUUID();
            const job: Upload = { id, file, src: URL.createObjectURL(file), controller: new AbortController(), status: 'pending', error: '' };
            jobs.current.set(id, job);
            callback.current?.(true);
            editor.chain().focus().insertContent({ type: 'uploadPlaceholder', attrs: { uploadId: id, src: job.src, name: file.name } }).createParagraphNear().run();
            void run(job);
        }
    };
    return { add, active, message, retry: (job: Upload) => void run(job), remove: (job: Upload) => {
        job.controller.abort(); job.status = 'removed'; refreshRef.current();
    } };
}
