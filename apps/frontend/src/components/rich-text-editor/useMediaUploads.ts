import { useEffect, useRef, useState } from 'react';
import type { Editor } from '@tiptap/core';
import { MAX_MEDIA_BYTES, VIDEO_TYPES, uploadEditorMedia } from './api';
import type { RichTextEditorProps } from './types';

interface Upload { file: File; src: string; kind: 'image' | 'video'; controller: AbortController; task: Promise<void> | null; error: boolean }
export function useMediaUploads(options: Pick<RichTextEditorProps, 'projectId' | 'imageUpload'>) {
    const current = useRef(options); current.current = options;
    const jobs = useRef(new Map<string, Upload>());
    const mounted = useRef(true);
    const resolvedUrls = useRef(new Map<string, string>());
    const allocatedUrls = useRef(new Set<string>());
    const [, render] = useState(0);
    const [message, setMessage] = useState('');
    const refresh = () => { if (mounted.current) render(value => value + 1); };
    useEffect(() => {
        mounted.current = true;
        const uploads = jobs.current;
        const leave = (event: BeforeUnloadEvent) => { if (uploads.size) { event.preventDefault(); event.returnValue = ''; } };
        window.addEventListener('beforeunload', leave);
        return () => {
            mounted.current = false;
            window.removeEventListener('beforeunload', leave);
            for (const job of uploads.values()) job.controller.abort();
            for (const url of allocatedUrls.current) URL.revokeObjectURL(url);
            allocatedUrls.current.clear();
            resolvedUrls.current.clear();
            uploads.clear();
        };
    }, []);
    const removeNode = (editor: Editor, src: string, url?: string) => {
        const tr = editor.state.tr;
        const matches: { pos: number; size: number; attrs: Record<string, unknown> }[] = [];
        editor.state.doc.descendants((node, pos) => {
            if (['image', 'video'].includes(node.type.name) && node.attrs.src === src) matches.push({ pos, size: node.nodeSize, attrs: node.attrs });
        });
        for (const match of matches.reverse()) {
            if (url) tr.setNodeMarkup(match.pos, undefined, { ...match.attrs, src: url });
            else tr.delete(match.pos, match.pos + match.size);
        }
        if (tr.docChanged) editor.view.dispatch(tr);
    };
    const run = (editor: Editor, job: Upload) => {
        job.error = false;
        job.controller = new AbortController();
        const { projectId, imageUpload } = current.current;
        const request = job.kind === 'image' && imageUpload ? Promise.resolve().then(() => imageUpload(job.file)) : uploadEditorMedia(job.file, projectId, job.controller.signal);
        job.task = request.then(({ url }) => {
            if (!mounted.current || editor.isDestroyed || job.controller.signal.aborted) return;
            if (!/^https?:\/\//i.test(url)) throw new Error('上传接口未返回有效的媒体地址');
            resolvedUrls.current.set(job.src, url);
            removeNode(editor, job.src, url);
            jobs.current.delete(job.src);
            // 保留到组件退出，避免撤销栈中的旧节点引用已经失效的 blob URL。
            return undefined;
        }).catch(() => { if (!job.controller.signal.aborted) job.error = true; }).finally(() => { job.task = null; refresh(); });
        refresh();
    };
    const add = (editor: Editor, files: File[]) => {
        if (!editor.isEditable) return;
        setMessage('');
        for (const file of files) {
            const kind = file.type.startsWith('image/') ? 'image' : VIDEO_TYPES.includes(file.type) ? 'video' : null;
            if (!kind) { setMessage('仅支持图片和 MP4、WebM、MOV 视频'); continue; }
            if (file.size > MAX_MEDIA_BYTES) { setMessage('单个文件不能超过 20MB'); continue; }
            const src = URL.createObjectURL(file);
            allocatedUrls.current.add(src);
            const job: Upload = { file, kind, src, controller: new AbortController(), task: null, error: false };
            jobs.current.set(src, job);
            editor.chain().focus().insertContent({ type: kind, attrs: { src, alt: file.name } }).createParagraphNear().run();
            run(editor, job);
        }
    };
    const discard = (editor: Editor, job: Upload) => {
        job.controller.abort(); removeNode(editor, job.src); jobs.current.delete(job.src); URL.revokeObjectURL(job.src); refresh();
    };
    const read = async (editor: Editor) => {
        while ([...jobs.current.values()].some(job => job.task)) await Promise.all([...jobs.current.values()].flatMap(job => job.task ? [job.task] : []));
        if (editor.isDestroyed) throw new Error('编辑器已关闭，请重新进入编辑');
        // 删除的占位不再阻止保存；失败但仍在文档中的媒体必须重试或移除。
        for (const [src, url] of resolvedUrls.current) removeNode(editor, src, url);
        const html = editor.getHTML();
        for (const job of jobs.current.values()) {
            if (html.includes(job.src) && job.error) throw new Error('媒体上传失败，请重试或移除后保存');
        }
        if (/<(?:img|video)[^>]+src=["']blob:/i.test(html)) throw new Error('媒体尚未上传完成，请重试或移除后保存');
        return html;
    };
    return { add, read, retry: run, discard, jobs: [...jobs.current.values()], message };
}
