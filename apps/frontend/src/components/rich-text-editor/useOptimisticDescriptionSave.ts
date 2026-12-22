import { useEffect, useRef, useState } from 'react';
import type { RichTextEditorHandle } from './types';

/** 统一的保存失败文案：网络类英文报错转为中文，其余保留业务原因。 */
function persistErrorMessage(error: unknown): string {
    const raw = error instanceof Error ? error.message : '';
    if (!raw || /network|failed to fetch|timeout|abort/i.test(raw)) return '保存失败：网络异常，请重试';
    return raw.startsWith('保存失败') ? raw : `保存失败：${raw}`;
}

export type OptimisticSaveStatus =
    | { kind: 'idle' }
    | { kind: 'preparing' }
    | { kind: 'saving' }
    | { kind: 'saved' }
    | { kind: 'error'; message: string; phase: 'validate' | 'persist'; html?: string };

/**
 * 乐观保存：读取编辑器 HTML（等待媒体上传）并通过校验后立即提交为草稿并退出编辑，
 * 后台再持久化；失败时保留草稿并给出可重试的错误。仅新编辑器试点使用，不影响共享的 useRichTextDescriptionSave。
 */
export function useOptimisticDescriptionSave({ ownerId, editing, isUnchanged, validate, commit, persist }: {
    ownerId: string;
    editing: boolean;
    /** 与已保存内容一致时直接退出编辑，不校验、不持久化、不显示保存状态。 */
    isUnchanged?: (html: string) => boolean;
    /** 不通过时抛出带文案的 Error，编辑器保持打开。 */
    validate: (html: string) => void;
    /** 写入草稿并退出编辑。 */
    commit: (html: string) => void;
    persist: (html: string) => Promise<void>;
}) {
    const richTextRef = useRef<RichTextEditorHandle>(null);
    const operationRef = useRef<Promise<boolean> | null>(null);
    const current = useRef({ ownerId, editing, isUnchanged, validate, commit, persist });
    current.current = { ownerId, editing, isUnchanged, validate, commit, persist };
    const [status, setStatus] = useState<OptimisticSaveStatus>({ kind: 'idle' });
    const mounted = useRef(true);
    const savedTimer = useRef<number>();
    useEffect(() => {
        // StrictMode 会模拟卸载再挂载，挂载时需重新置为 true。
        mounted.current = true;
        return () => { mounted.current = false; window.clearTimeout(savedTimer.current); };
    }, []);
    // 切换需求时清空上一条需求的状态。
    useEffect(() => { setStatus({ kind: 'idle' }); }, [ownerId]);

    const runPersist = (html: string, owner: string) => {
        setStatus({ kind: 'saving' });
        void current.current.persist(html).then(() => {
            if (!mounted.current || current.current.ownerId !== owner) return;
            setStatus({ kind: 'saved' });
            window.clearTimeout(savedTimer.current);
            savedTimer.current = window.setTimeout(() => setStatus(prev => prev.kind === 'saved' ? { kind: 'idle' } : prev), 1500);
        }, (error: unknown) => {
            if (!mounted.current || current.current.ownerId !== owner) return;
            setStatus({ kind: 'error', phase: 'persist', html, message: persistErrorMessage(error) });
        });
    };

    const save = (): Promise<boolean> => {
        if (operationRef.current) return operationRef.current;
        const session = current.current;
        const editor = richTextRef.current;
        if (!session.editing) return Promise.resolve(true);
        if (!editor) return Promise.resolve(false);
        setStatus({ kind: 'preparing' });
        const operation = (async () => {
            try {
                const html = await editor.getHtmlAfterUploads();
                if (!mounted.current || current.current.ownerId !== session.ownerId || richTextRef.current !== editor) return false;
                if (session.isUnchanged?.(html)) {
                    session.commit(html);
                    setStatus({ kind: 'idle' });
                    return true;
                }
                try { session.validate(html); }
                catch (error) {
                    setStatus({ kind: 'error', phase: 'validate', message: error instanceof Error ? error.message : '内容不合法' });
                    return false;
                }
                session.commit(html);
                runPersist(html, session.ownerId);
                return true;
            } catch (error) {
                if (mounted.current) setStatus({ kind: 'error', phase: 'validate', message: error instanceof Error ? error.message : '保存失败，请重试' });
                return false;
            } finally {
                operationRef.current = null;
            }
        })();
        operationRef.current = operation;
        return operation;
    };

    const retry = () => {
        if (status.kind === 'error' && status.phase === 'persist' && status.html !== undefined) runPersist(status.html, current.current.ownerId);
    };
    const clear = () => setStatus({ kind: 'idle' });
    /** 持久化进行中或失败未保存：页面不要用服务端旧值覆盖草稿。 */
    const unsaved = status.kind === 'saving' || (status.kind === 'error' && status.phase === 'persist');
    return { richTextRef, status, save, retry, clear, unsaved };
}
