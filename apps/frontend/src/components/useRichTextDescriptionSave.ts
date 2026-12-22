import { useEffect, useRef, useState } from 'react';
import type { RichTextEditorHandle } from './RichTextEditor';

/** One save operation for blur, outside clicks and collapse; uploads settle before reading HTML. */
export function useRichTextDescriptionSave({
    ownerId,
    editing,
    onSave,
    onSaved,
}: {
    ownerId: string;
    editing: boolean;
    onSave: (html: string) => Promise<void>;
    onSaved: () => void;
}) {
    const richTextRef = useRef<RichTextEditorHandle>(null);
    const operationRef = useRef<Promise<boolean> | null>(null);
    const mountedRef = useRef(true);
    const currentRef = useRef({ ownerId, editing, onSave, onSaved });
    currentRef.current = { ownerId, editing, onSave, onSaved };
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState('');
    useEffect(() => {
        mountedRef.current = true;
        return () => { mountedRef.current = false; };
    }, []);

    const save = (): Promise<boolean> => {
        if (operationRef.current) return operationRef.current;
        const session = currentRef.current;
        const editor = richTextRef.current;
        if (!session.editing) return Promise.resolve(true);
        if (!editor) return Promise.resolve(false);
        setSaving(true);
        setSaveError('');
        const isCurrent = () => mountedRef.current && currentRef.current.ownerId === session.ownerId && richTextRef.current === editor;
        const operation = (async () => {
            try {
                const html = await editor.getHtmlAfterUploads();
                if (!isCurrent()) return false;
                await session.onSave(html);
                if (!isCurrent()) return false;
                session.onSaved();
                return true;
            } catch (error) {
                if (isCurrent()) setSaveError(error instanceof Error ? error.message : '保存失败，请重试');
                return false;
            } finally {
                operationRef.current = null;
                if (mountedRef.current) setSaving(false);
            }
        })();
        operationRef.current = operation;
        return operation;
    };
    return { richTextRef, saving, saveError, save };
}
