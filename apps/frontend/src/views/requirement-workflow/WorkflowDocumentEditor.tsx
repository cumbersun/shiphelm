import { isEditableManualDocument, readEditableManualDocument, saveEditedManualDocument } from './editableDocuments';
import { readManualDocumentFile } from './manualDocuments';
import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { ArtifactPreviewModal } from '@/components/ArtifactPreviewModal';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { WorkflowResultLoading } from './WorkflowLoading';
import { overwriteWorkflowDocument, readWorkflowLocalDocument, readWorkflowFile } from './localDocuments';
import { supportsDocumentRichText } from './documentRichText';
import { WorkflowRichTextEditor, type WorkflowRichTextHandle } from './WorkflowRichTextEditor';
import type { DocumentMaterial } from './runtimeApi';

export function WorkflowDocumentEditor({ material, onClose, startInEditMode = true, projectId, portalTarget, url, onSaved }: { material: DocumentMaterial; onClose: () => void; startInEditMode?: boolean; projectId?: string | null; portalTarget?: HTMLElement; url?: string; onSaved?: (material?: DocumentMaterial) => void }) {
    const client = useQueryClient();
    const currentMaterial = useRef(material);
    const manual = Boolean(isEditableManualDocument(material));
    const [content, setContent] = useState('');
    const [hash, setHash] = useState('');
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    const [attempt, setAttempt] = useState(0);
    const richEditor = useRef<WorkflowRichTextHandle>(null);
    const fileName = material.gatewayFile?.name || material.browserFile?.name || material.manualArtifact?.fileName || material.localFileRef?.relativePath.split('/').pop() || material.title;
    const richText = supportsDocumentRichText(fileName, content);
    useEffect(() => {
        let active = true;
        setLoading(true); setError(''); setHash(''); currentMaterial.current = material;
        void (manual ? readEditableManualDocument(material) : readWorkflowLocalDocument(material)).then(file => {
            if (!active) return;
            if (!file.sha256) throw new Error('当前 Gateway 不支持文件校验，请更新 Gateway 后重试。');
            setContent(file.content); setHash(file.sha256);
        }).catch(e => { if (active) setError(e instanceof Error ? e.message : '读取文件失败'); })
            .finally(() => { if (active) setLoading(false); });
        return () => { active = false; };
    }, [material, attempt, manual]);
    const save = async (draft: string) => {
        if (!hash) throw new Error('缺少文件校验信息，请重新读取');
        if (!draft.trim()) throw new Error('文档内容不能为空');
        setSaving(true);
        try {
            if (manual) {
                if (!url) throw new Error('缺少节点信息，请重新打开文档');
                const saved = await saveEditedManualDocument(url, currentMaterial.current, draft, hash);
                currentMaterial.current = saved;
                setHash(saved.browserFile!.sha256);
            } else {
                const result = await overwriteWorkflowDocument(material, draft, hash);
                setHash(result.sha256);
            }
            setContent(draft);
            onSaved?.(manual ? currentMaterial.current : undefined);
            await client.invalidateQueries({ queryKey: ['workflow-document'] });
        } finally { setSaving(false); }
    };
    return <ArtifactPreviewModal open fileName={fileName} body={content} onClose={onClose}
        format={fileName.split('.').pop()} loading={loading} loadingContent={<WorkflowResultLoading kind="preview" />}
        error={error} onRetry={() => setAttempt(value => value + 1)} portalTarget={portalTarget}
        zIndex={APP_OVERLAY_Z_INDEX.contentPreview} canEditContent={!!hash && !error} startInEditMode={startInEditMode}
        editButtonInHeader stayOpenAfterSave saving={saving} onSave={save}
        prepareSave={async draft => {
            if (!richText) return draft;
            if (!richEditor.current) throw new Error('编辑器尚未就绪，请稍后重试');
            return richEditor.current.getDocument();
        }}
        renderEditor={props => <>
            <p className="mb-3 text-sm text-[var(--text-secondary)]">{manual ? '修改保存在当前浏览器；已上传的需求文档需另行更新，已被引用的版本会保留。' : '保存将覆盖本地原文件，不新增版本；已上传的需求文档不受影响。'}</p>
            {richText ? <WorkflowRichTextEditor ref={richEditor} {...props} projectId={projectId} /> : <>
                <p className="mb-3 text-sm text-[var(--text-secondary)]">此文件使用源码编辑，以保留原有格式。</p>
                <textarea aria-label="文档内容" value={props.value} disabled={props.disabled} onChange={event => props.onChange(event.target.value)} className="w-full min-h-[420px] font-mono" />
            </>}
        </>}
        onDownload={async () => {
            const blob = manual ? await readManualDocumentFile(currentMaterial.current) : (await readWorkflowFile(material)).blob;
            const href = URL.createObjectURL(blob);
            const link = document.createElement('a'); link.href = href; link.download = fileName; link.click();
            setTimeout(() => URL.revokeObjectURL(href), 1000);
        }}
    />;
}
