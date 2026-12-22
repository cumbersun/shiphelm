import { DocumentPreviewSkeleton } from '@/ui/ContentSkeletons';
import { documentFormat } from '@/views/requirement-lifecycle/RequirementDocumentCover';
import { useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@gate/gate-ui';
import { getMissionArtifactContent, listMissionArtifacts, createMissionArtifactLink, deleteMissionArtifact, patchMissionArtifact, type MissionArtifact } from '@/api/taskMissionArtifactApi';
import { ArtifactPreviewModal, ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { DangerConfirmDialog, PopupMenu } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { isDocumentSectionArtifact } from '@/types/requirementArtifact';
import { DocumentViewList, DocumentViewSkeleton } from '@/views/requirement-lifecycle/DetailDocumentView';
import { DetailDocumentCardContent } from '../../requirement-lifecycle/DetailDocumentCardContent';
import { RequirementMoreActionsIcon } from '../../requirement-lifecycle/RequirementMoreActionsIcon';
import { formatWorkItemArtifactTime, resolveWorkItemArtifactFormatBadge, resolveWorkItemArtifactProducerName } from '../../requirement-lifecycle/taskManagementDocuments';
import { canEditArtifactBody, getArtifactPreviewFormat } from '../../requirement-lifecycle/execution-panel/utils';
import { openArtifactLink } from '../../requirement-lifecycle/artifactLinkUtils';
import { isArtifactPreviewSupported } from '@/utils/artifactMarkdown';
import { showErrorToast } from '@/utils/errorToast';
import { MissionLinkDialog } from './MissionLinkDialog';
import '../../requirement-lifecycle/requirementDocumentCard.css';

const artifactId = (file: MissionArtifact) => file.artifactId || file.id;
const titleOf = (file: MissionArtifact) => file.name || file.fileName || '未命名文档';
const isLink = (file: MissionArtifact) => file.artifact_kind?.toUpperCase() === 'LINK' || file.format === 'link';
const fileNameOf = (file: MissionArtifact) => file.fileName || titleOf(file);
function displayTime(file: MissionArtifact, format: 'compact' | 'full') {
    const time = file.updatedAt ?? file.createdAt;
    return time == null ? '' : formatWorkItemArtifactTime(time < 1e12 ? time * 1000 : time, format);
}

/** Reuse Work Item presentation; mission ownership and mutations stay independent. */
export function MissionDocuments({ missionId, editable, adding, onCloseLink, acceptance = false, listView = false }: { missionId: string; listView?: boolean; acceptance?: boolean; editable: boolean; adding: boolean; onCloseLink: () => void }) {
    const client = useQueryClient();
    const user = useCurrentUserStore(state => state.user);
    const queryKey = ['mission-artifacts', missionId];
    const query = useQuery({ queryKey, queryFn: () => listMissionArtifacts(missionId) });
    const [deleteTarget, setDeleteTarget] = useState<MissionArtifact | null>(null);
    const [preview, setPreview] = useState<{ file: MissionArtifact; body: string; editing: boolean; loading: boolean } | null>(null);
    const [previewError, setPreviewError] = useState('');
    const previewRequest = useRef(0);
    const canEdit = (file: MissionArtifact) => {
        const identities = [user?.userId, user?.user_key, user?.username].filter(Boolean).map(value => value!.trim().toLowerCase());
        const own = [file.producer?.id, file.producer?.userKey, file.producer?.username].some(value => value && identities.includes(value.trim().toLowerCase()));
        return editable && canEditArtifactBody({ ...file, artifactId: artifactId(file), name: titleOf(file), body: file.body ?? '', previewSource: file.previewSource ?? 'task-result' }, own);
    };
    const remove = useMutation({
        mutationFn: (file: MissionArtifact) => deleteMissionArtifact(missionId, artifactId(file)),
        onError: error => showErrorToast(error, '删除文档失败'),
        onSuccess: async () => { setDeleteTarget(null); await client.invalidateQueries({ queryKey }); },
    });
    const save = useMutation({
        mutationFn: async (body: string) => {
            if (!preview || !canEdit(preview.file)) throw new Error('当前文档暂不支持在线编辑');
            const file = preview.file;
            await patchMissionArtifact(missionId, artifactId(file), {
                title: titleOf(file), content: body,
                format: getArtifactPreviewFormat(fileNameOf(file), { ...file, previewSource: file.previewSource ?? 'task-result' }),
            });
            setPreview(current => current && artifactId(current.file) === artifactId(file) ? { ...current, body } : current);
            await client.invalidateQueries({ queryKey });
        },
    });
    const openEntry = async (file: MissionArtifact, editing = false) => {
        setPreviewError('');
        if (isLink(file)) {
            if (!openArtifactLink(file.source_url ?? '')) setPreviewError('链接地址无效');
            return;
        }
        if (editing && !canEdit(file)) return;
        const token = ++previewRequest.current;
        const supported = isArtifactPreviewSupported(fileNameOf(file), { ...file, previewSource: file.previewSource ?? 'task-result' });
        setPreview({ file, body: '', editing, loading: supported });
        if (!supported) return;
        try {
            const body = await getMissionArtifactContent(artifactId(file), acceptance ? missionId : undefined);
            if (token === previewRequest.current) setPreview({ file, body, editing, loading: false });
        } catch (error) {
            if (token === previewRequest.current) {
                setPreview(null);
                setPreviewError(error instanceof Error ? error.message : '文件内容加载失败');
            }
        }
    };
    const files = (query.data ?? []).filter(isDocumentSectionArtifact).slice().sort((a, b) => (b.updatedAt ?? b.createdAt ?? 0) - (a.updatedAt ?? a.createdAt ?? 0));
    return <>
        {query.isPending ? <DocumentViewSkeleton listView={listView} /> : query.isError ? <div role="alert" className="flex items-center gap-1 px-[11px] text-xs text-[var(--app-danger)]">文档加载失败<Button type="text" size="xs" onClick={() => void query.refetch()}>重试</Button></div> : files.length === 0 ? <EmptyState variant="compact" label="暂无文档" className="mx-[11px] h-8" /> : <DocumentViewList resetKey={missionId} listView={listView}>
            {files.map(file => <article key={artifactId(file)} className="requirement-document-card" aria-label={titleOf(file)}>
                <div role={isLink(file) ? 'link' : 'button'} tabIndex={0} className="requirement-document-card-main requirement-document-card-content" aria-label={`${isLink(file) ? '打开' : '预览'} ${titleOf(file)}`}
                    onClick={() => void openEntry(file)} onKeyDown={event => {
                        if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); void openEntry(file); }
                    }}>
                    <DetailDocumentCardContent compactMeta listRow={listView} title={titleOf(file)}
                        cover={{ body: file.body, sizeBytes: file.sizeBytes, sourceUrl: file.source_url,
                            remote: { key: [...queryKey, 'cover', artifactId(file), file.updatedAt, acceptance],
                                load: () => getMissionArtifactContent(artifactId(file), acceptance ? missionId : undefined) } }}
                        formatLabel={documentFormat(fileNameOf(file), file.format, file.mimeType, isLink(file), resolveWorkItemArtifactFormatBadge(file))} isLink={isLink(file)}
                        producerName={resolveWorkItemArtifactProducerName(file)} avatarUrl={file.producer?.avatarUrl || undefined} userKey={file.producer?.userKey || undefined}
                        displayTime={displayTime(file, 'compact')} fullTime={displayTime(file, 'full')} loading={preview?.loading && artifactId(preview.file) === artifactId(file)} />
                </div>
                <div className="requirement-document-menu"><PopupMenu><PopupMenu.Trigger><button type="button" className="requirement-document-more" aria-label={`更多操作：${titleOf(file)}`}><RequirementMoreActionsIcon size={16} /></button></PopupMenu.Trigger>
                    <PopupMenu.Content align="end" styles={{ content: { zIndex: 1600 } }} menu={[
                        { key: 'preview', label: isLink(file) ? '打开链接' : '预览', onClick: () => void openEntry(file) },
                        ...(canEdit(file) && !isLink(file) ? [{ key: 'edit', label: '编辑正文', onClick: () => void openEntry(file, true) }] : []),
                        { key: 'delete', label: '删除', disabled: !editable || remove.isPending, onClick: () => { if (editable) { remove.reset(); setDeleteTarget(file); } } },
                    ]} />
                </PopupMenu></div>
            </article>)}
        </DocumentViewList>}
        {(previewError || remove.isError) && <div role="alert" className="px-[11px] text-xs text-[var(--app-danger)]">{previewError || remove.error?.message}</div>}
        {preview && <ArtifactPreviewModal open fileName={fileNameOf(preview.file)} body={preview.body} format={preview.file.format} mimeType={preview.file.mimeType}
            loadingContent={<DocumentPreviewSkeleton />}
            previewSource={preview.file.previewSource ?? 'task-result'} loading={preview.loading} canEditContent={preview.editing && canEdit(preview.file)} startInEditMode={preview.editing}
            saving={save.isPending} onSave={body => save.mutateAsync(body)} zIndex={ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX}
            onClose={() => { ++previewRequest.current; setPreview(null); }} />}
        <DangerConfirmDialog open={Boolean(deleteTarget)} title="删除文档" description={deleteTarget ? `确认删除「${titleOf(deleteTarget)}」？` : ''} confirmText="删除" cancelText="取消" loading={remove.isPending} zIndex={1700}
            onOpenChange={open => { if (!open && !remove.isPending) setDeleteTarget(null); }} onConfirm={() => { if (deleteTarget && editable) remove.mutate(deleteTarget); }} />
        {editable && adding && <MissionLinkDialog onClose={onCloseLink} onSubmit={async (name, url) => {
            await createMissionArtifactLink(missionId, name, url);
            await client.invalidateQueries({ queryKey });
        }} />}
    </>;
}
